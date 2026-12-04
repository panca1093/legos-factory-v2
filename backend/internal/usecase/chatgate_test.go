package usecase

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"legos-factory/backend/internal/gate"
	"legos-factory/backend/internal/mailbox"
	"legos-factory/backend/internal/model"
	"legos-factory/backend/internal/store"
)

type scriptedCall struct {
	step *model.AgentStep
	perm *model.PermissionRequest
}

// gateScript replays a script of reported steps and permission asks, then waits for release when set.
type gateScript struct {
	mu      sync.Mutex
	calls   []scriptedCall
	release chan struct{}
	starts  int
	done    chan string
}

func (*gateScript) Name() string                         { return "script" }
func (*gateScript) Cancel(context.Context, string) error { return nil }
func (h *gateScript) Start(_ context.Context, req model.AgentRequest) (model.AgentSession, error) {
	h.mu.Lock()
	h.starts++
	h.mu.Unlock()
	h.done = make(chan string, 1)
	go func() {
		var out []string
		for _, c := range h.calls {
			if c.step != nil {
				req.OnStep(*c.step)
			}
			if c.perm != nil {
				if req.OnPermission(context.Background(), *c.perm) {
					out = append(out, "ran")
				} else {
					out = append(out, "refused")
				}
			}
		}
		if h.release != nil {
			<-h.release
		}
		h.done <- strings.Join(out, ",")
	}()
	return idSession("s1"), nil
}
func (h *gateScript) Result(ctx context.Context, _ string) (model.AgentResult, error) {
	select {
	case s := <-h.done:
		return model.AgentResult{Text: s}, nil
	case <-ctx.Done():
		return model.AgentResult{}, ctx.Err()
	}
}

func stepOf(name, target string) scriptedCall {
	return scriptedCall{step: &model.AgentStep{N: 1, Tools: []model.AgentTool{{Name: name, Target: target}}}}
}

func editCall(path string) scriptedCall {
	return scriptedCall{perm: &model.PermissionRequest{Server: model.RepoToolServer, Tool: "Edit", Input: map[string]any{"file_path": path}}}
}

func pushCall() scriptedCall {
	return scriptedCall{perm: &model.PermissionRequest{Server: model.RepoToolServer, Tool: "Bash", Input: map[string]any{"command": "git push origin fix/x"}}}
}

type gateRig struct {
	*chatRig
	ps    *Personas
	mail  *mailbox.Store
	appr  *gate.Approvals
	chatI string
}

func newGateRig(t *testing.T, h Harness, permission string) (*gateRig, *model.Persona) {
	t.Helper()
	r := newChatRig(t, h)
	db := r.chat.Store.(*store.ChatRepo).DB
	g := &gateRig{chatRig: r, mail: &mailbox.Store{DB: db}, appr: &gate.Approvals{DB: db}}
	g.ps = &Personas{Store: &store.PersonaRepo{DB: db}, Lanes: g.mail, Approvals: g.appr}
	r.chat.Personas, r.chat.Mail, r.chat.Gate = g.ps, g.mail, g.appr
	var p *model.Persona
	if permission != "" {
		p = mkPersona(t, g.ps, r.ana, PersonaInput{Name: "Kai", Color: "brand", Soul: "s", Harness: "claude", Permission: permission})
	}
	ch, err := r.chat.Create(context.Background(), r.ana, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	g.chatI = ch.ID
	old := permissionWait
	permissionWait = 2 * time.Second
	t.Cleanup(func() { permissionWait = old })
	return g, p
}

type liveTurn struct {
	mu   sync.Mutex
	evs  []ChatEvent
	next int
	done chan error
}

func (g *gateRig) start(content, idem string) *liveTurn {
	lt := &liveTurn{done: make(chan error, 1)}
	go func() {
		lt.done <- g.chat.Send(context.Background(), g.ana, g.chatI, ChatSend{Content: content, IdemKey: idem}, func(e ChatEvent) {
			lt.mu.Lock()
			lt.evs = append(lt.evs, e)
			lt.mu.Unlock()
		})
	}()
	return lt
}

func (lt *liveTurn) wait(t *testing.T, kind string) ChatEvent {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		lt.mu.Lock()
		for lt.next < len(lt.evs) {
			e := lt.evs[lt.next]
			lt.next++
			if e.Kind == kind {
				lt.mu.Unlock()
				return e
			}
		}
		lt.mu.Unlock()
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("no %s event", kind)
	return ChatEvent{}
}

func (lt *liveTurn) finish(t *testing.T) []ChatEvent {
	t.Helper()
	select {
	case err := <-lt.done:
		if err != nil {
			t.Fatalf("send: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("turn did not finish")
	}
	lt.mu.Lock()
	defer lt.mu.Unlock()
	return append([]ChatEvent(nil), lt.evs...)
}

func (g *gateRig) delivery(t *testing.T) mailbox.Delivery {
	t.Helper()
	ds, err := g.mail.Thread(context.Background(), g.chatI)
	if err != nil || len(ds) == 0 {
		t.Fatalf("deliveries: %v %v", err, ds)
	}
	return ds[len(ds)-1]
}

func hasKind(evs []ChatEvent, kind string) bool {
	for _, e := range evs {
		if e.Kind == kind {
			return true
		}
	}
	return false
}

func TestGateOutsideReadHoldsEditEvenAtFull(t *testing.T) {
	h := &gateScript{calls: []scriptedCall{stepOf("mcp__github__get_pull_request", ""), editCall("backend/x.go")}}
	g, p := newGateRig(t, h, "full")
	lt := g.start("review it", "")
	ask := lt.wait(t, "permission")
	if ask.ApprovalID == "" || ask.ApprovalID != ask.ReqID || ask.Action != "Edit backend/x.go" || ask.Reason != "outside content" ||
		len(ask.TaintSources) != 1 || ask.TaintSources[0] != "github: get_pull_request" {
		t.Fatalf("permission: %+v", ask)
	}
	aps, _ := g.appr.Thread(context.Background(), g.chatI)
	if len(aps) != 1 || aps[0].ID != ask.ReqID || aps[0].State != "pending" || aps[0].PersonaID != p.ID || aps[0].Class != gate.ClassWrite {
		t.Fatalf("approvals: %+v", aps)
	}
	if d := g.delivery(t); d.State != mailbox.StateHeld || !d.Tainted {
		t.Fatalf("delivery while held: %+v", d)
	}
	if err := g.chat.AnswerPermission(context.Background(), g.ana, g.chatI, ask.ReqID, "allow"); err != nil {
		t.Fatal(err)
	}
	evs := lt.finish(t)
	if !hasKind(evs, "done") {
		t.Fatalf("events: %s", kinds(evs))
	}
	aps, _ = g.appr.Thread(context.Background(), g.chatI)
	d := g.delivery(t)
	if aps[0].State != "approved" || d.State != mailbox.StateDone || !d.Acted {
		t.Fatalf("after allow: %+v %+v", aps[0], d)
	}
}

func TestGateStepClassesAndTaint(t *testing.T) {
	h := &gateScript{calls: []scriptedCall{stepOf("mcp__github__get_pull_request", ""), stepOf("Read File", "a.go")}}
	g, _ := newGateRig(t, h, "full")
	evs := g.start("go", "")
	got := evs.finish(t)
	var classes []string
	for _, e := range got {
		if e.Kind == "step" {
			classes = append(classes, e.Classes...)
		}
	}
	if strings.Join(classes, ",") != "outside_read,read" {
		t.Fatalf("classes: %v", classes)
	}
	if d := g.delivery(t); !d.Tainted || d.Acted || len(d.TaintSources) != 1 {
		t.Fatalf("delivery: %+v", d)
	}
}

func TestGateEditsAllowsFileEditHoldsPush(t *testing.T) {
	h := &gateScript{calls: []scriptedCall{editCall("backend/x.go"), pushCall()}}
	g, _ := newGateRig(t, h, "edits")
	lt := g.start("ship it", "")
	ask := lt.wait(t, "permission")
	if ask.Action != "Run: git push origin fix/x" || ask.Reason != "accept edits allows file edits only" {
		t.Fatalf("permission: %+v", ask)
	}
	if hasKind(lt.snapshot(), "permission_resolved") {
		t.Fatal("the file edit must not have asked")
	}
	if d := g.delivery(t); !d.Acted {
		t.Fatalf("allowed edit must mark acted: %+v", d)
	}
	if err := g.chat.AnswerPermission(context.Background(), g.ana, g.chatI, ask.ReqID, "deny"); err != nil {
		t.Fatal(err)
	}
	evs := lt.finish(t)
	if last := evs[len(evs)-1]; last.Message.Content != "ran,refused" {
		t.Fatalf("reply: %+v", last)
	}
	if aps, _ := g.appr.Thread(context.Background(), g.chatI); aps[0].State != "denied" {
		t.Fatalf("approval: %+v", aps[0])
	}
}

func (lt *liveTurn) snapshot() []ChatEvent {
	lt.mu.Lock()
	defer lt.mu.Unlock()
	return append([]ChatEvent(nil), lt.evs...)
}

func TestGateAskHoldsFileEdit(t *testing.T) {
	g, _ := newGateRig(t, &gateScript{calls: []scriptedCall{editCall("a.go")}}, "ask")
	lt := g.start("edit", "")
	ask := lt.wait(t, "permission")
	if ask.Reason != "ask approval" || ask.ApprovalID == "" {
		t.Fatalf("permission: %+v", ask)
	}
	_ = g.chat.AnswerPermission(context.Background(), g.ana, g.chatI, ask.ReqID, "allow")
	lt.finish(t)
}

func TestGateExpiredApproval(t *testing.T) {
	g, _ := newGateRig(t, &gateScript{calls: []scriptedCall{editCall("a.go")}}, "ask")
	permissionWait = 50 * time.Millisecond
	lt := g.start("edit", "")
	lt.finish(t)
	aps, _ := g.appr.Thread(context.Background(), g.chatI)
	if len(aps) != 1 || aps[0].State != "expired" || g.delivery(t).State != mailbox.StateDone {
		t.Fatalf("approvals %+v delivery %+v", aps, g.delivery(t))
	}
}

func TestGateNoPersonaKeepsAskAlways(t *testing.T) {
	g, _ := newGateRig(t, &gateScript{calls: []scriptedCall{editCall("a.go")}}, "")
	lt := g.start("edit", "")
	ask := lt.wait(t, "permission")
	if ask.ApprovalID != "" || ask.Action != "" {
		t.Fatalf("legacy permission must carry no approval: %+v", ask)
	}
	_ = g.chat.AnswerPermission(context.Background(), g.ana, g.chatI, ask.ReqID, "allow")
	lt.finish(t)
	d := g.delivery(t)
	if d.Lane != "agent:legacy" || d.State != mailbox.StateDone || !d.Acted {
		t.Fatalf("delivery: %+v", d)
	}
	if aps, _ := g.appr.Thread(context.Background(), g.chatI); len(aps) != 0 {
		t.Fatalf("no approvals expected: %+v", aps)
	}
}

func TestGateDuplicateIdemKeyRunsOnce(t *testing.T) {
	h := &gateScript{}
	g, _ := newGateRig(t, h, "full")
	g.start("once", "key-1").finish(t)
	evs := g.start("once", "key-1").finish(t)
	if len(evs) != 1 || evs[0].Kind != "duplicate" || evs[0].Outcome != "done" {
		t.Fatalf("second send: %+v", evs)
	}
	if h.starts != 1 {
		t.Fatalf("turns run: %d", h.starts)
	}
	if msgs, _ := g.chat.Messages(context.Background(), g.ana, g.chatI); len(msgs) != 2 {
		t.Fatalf("messages stored: %d", len(msgs))
	}
}

func TestGateBusyLaneIsBusyChat(t *testing.T) {
	h := &gateScript{release: make(chan struct{})}
	g, _ := newGateRig(t, h, "full")
	lt := g.start("first", "")
	lt.wait(t, "route")
	ch2, _ := g.chat.Create(context.Background(), g.ana, "", "", "")
	err := g.chat.Send(context.Background(), g.ana, ch2.ID, ChatSend{Content: "second"}, func(ChatEvent) {})
	if !errors.Is(err, ErrChatBusy) {
		t.Fatalf("second chat on a busy lane: %v", err)
	}
	if ds, _ := g.mail.Thread(context.Background(), ch2.ID); len(ds) != 1 || ds[0].State != mailbox.StateCancelled {
		t.Fatalf("refused delivery must be cancelled: %+v", ds)
	}
	close(h.release)
	lt.finish(t)
}

func TestGateReconcileAndRetry(t *testing.T) {
	ctx := context.Background()
	h := &gateScript{}
	g, p := newGateRig(t, h, "full")
	for i, acted := range []bool{false, true} {
		body := []byte(`{"text":"redo me ` + string(rune('a'+i)) + `"}`)
		ds, err := g.mail.Enqueue(ctx, mailbox.Message{ThreadID: g.chatI, Kind: mailbox.KindQuestion, FromKind: "user", FromID: "ana", Body: body},
			[]mailbox.Target{{Lane: "agent:r" + string(rune('a'+i)), ToID: p.ID, Origin: "user"}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := g.mail.Claim(ctx, ds[0].Lane); err != nil {
			t.Fatal(err)
		}
		if acted {
			_ = g.mail.MarkActed(ctx, ds[0].ID)
		}
	}
	if n, err := g.chat.Mail.Reconcile(ctx); err != nil || n != 2 {
		t.Fatalf("reconcile: %d %v", n, err)
	}
	ds, _ := g.chat.Deliveries(ctx, g.ana, g.chatI)
	if len(ds) != 2 || ds[0].State != mailbox.StateInterrupted || ds[0].Error != "interrupted before acting; safe to retry" ||
		ds[1].Error != "interrupted after acting; check before retrying" {
		t.Fatalf("deliveries: %+v", ds)
	}
	if err := g.chat.Retry(ctx, g.ana, g.chatI, ds[0].ID, func(ChatEvent) {}); err != nil {
		t.Fatal(err)
	}
	msgs, _ := g.chat.Messages(ctx, g.ana, g.chatI)
	if len(msgs) != 2 || msgs[0].Content != "redo me a" || h.starts != 1 {
		t.Fatalf("retry must send the original text once: %+v starts %d", msgs, h.starts)
	}
	all, _ := g.chat.Deliveries(ctx, g.ana, g.chatI)
	done := all[len(all)-1]
	if done.State != mailbox.StateDone {
		t.Fatalf("retried delivery: %+v", done)
	}
	if err := g.chat.Retry(ctx, g.ana, g.chatI, done.ID, func(ChatEvent) {}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("retry of a done delivery: %v", err)
	}
	if err := g.chat.Retry(ctx, g.bob, g.chatI, ds[1].ID, func(ChatEvent) {}); !errors.Is(err, model.ErrChatNotFound) {
		t.Fatalf("another user's chat: %v", err)
	}
	if err := g.chat.Retry(ctx, g.ana, g.chatI, "nope", func(ChatEvent) {}); !errors.Is(err, model.ErrChatNotFound) {
		t.Fatalf("unknown delivery: %v", err)
	}
}

func TestGatePendingApprovalsAndPersonaStatus(t *testing.T) {
	ctx := context.Background()
	h := &gateScript{calls: []scriptedCall{editCall("a.go")}}
	g, p := newGateRig(t, h, "ask")
	status := func() string {
		got, err := g.ps.Get(ctx, g.ana, p.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got.Status
	}
	if status() != "ready" {
		t.Fatalf("idle status: %s", status())
	}
	lt := g.start("edit", "")
	ask := lt.wait(t, "permission")
	sums, err := g.chat.ListSummaries(ctx, g.ana)
	if err != nil || len(sums) != 1 || sums[0].PendingApprovals != 1 {
		t.Fatalf("summaries: %v %+v", err, sums)
	}
	if status() != "waiting" {
		t.Fatalf("held status: %s", status())
	}
	if l, _ := g.ps.List(ctx, g.ana); l[0].Status != "waiting" {
		t.Fatalf("list status: %s", l[0].Status)
	}
	_ = g.chat.AnswerPermission(ctx, g.ana, g.chatI, ask.ReqID, "allow")
	lt.finish(t)
	if sums, _ = g.chat.ListSummaries(ctx, g.ana); sums[0].PendingApprovals != 0 || status() != "ready" {
		t.Fatalf("after answer: %+v %s", sums, status())
	}
}

func TestGatePersonaStatusWorking(t *testing.T) {
	ctx := context.Background()
	h := &gateScript{release: make(chan struct{})}
	g, p := newGateRig(t, h, "full")
	lt := g.start("slow", "")
	lt.wait(t, "route")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if got, _ := g.ps.Get(ctx, g.ana, p.ID); got.Status == "working" {
			close(h.release)
			lt.finish(t)
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("agent never reported working")
}

func TestGateDeliveriesAndApprovalsOwnership(t *testing.T) {
	g, _ := newGateRig(t, &gateScript{}, "full")
	if _, err := g.chat.Deliveries(context.Background(), g.bob, g.chatI); !errors.Is(err, model.ErrChatNotFound) {
		t.Fatalf("deliveries: %v", err)
	}
	if _, err := g.chat.Approvals(context.Background(), g.bob, g.chatI); !errors.Is(err, model.ErrChatNotFound) {
		t.Fatalf("approvals: %v", err)
	}
}

func TestStepCallKinds(t *testing.T) {
	cases := []struct {
		tool model.AgentTool
		want gate.Class
	}{
		{model.AgentTool{Name: "Whatever", Kind: "read"}, gate.ClassRead},
		{model.AgentTool{Name: "Whatever", Kind: "search"}, gate.ClassRead},
		{model.AgentTool{Name: "Whatever", Kind: "think"}, gate.ClassRead},
		{model.AgentTool{Name: "Read File", Kind: "edit"}, gate.ClassWrite},
		{model.AgentTool{Name: "x", Kind: "delete"}, gate.ClassWrite},
		{model.AgentTool{Name: "x", Kind: "move"}, gate.ClassWrite},
		{model.AgentTool{Name: "x", Kind: "execute", Target: "git status"}, gate.ClassShellReadonly},
		{model.AgentTool{Name: "x", Kind: "execute", Target: "git push"}, gate.ClassShell},
		{model.AgentTool{Name: "x", Kind: "execute"}, gate.ClassShell},
		{model.AgentTool{Name: "x", Kind: "fetch"}, gate.ClassOutsideRead},
		{model.AgentTool{Name: "x", Kind: "other"}, gate.ClassShell},
		{model.AgentTool{Name: "x", Kind: "brand-new"}, gate.ClassShell},
		{model.AgentTool{Name: "Read File"}, gate.ClassRead},
		{model.AgentTool{Name: "mcp__github__get_issue", Kind: "other"}, gate.ClassOutsideRead},
	}
	for _, c := range cases {
		s, n, in := stepCall(c.tool)
		if got := gate.Classify(s, n, in); got != c.want {
			t.Errorf("%+v = %s, want %s", c.tool, got, c.want)
		}
	}
	if !unknownKind(model.AgentTool{Name: "x", Kind: "other"}) || unknownKind(model.AgentTool{Name: "x", Kind: "read"}) || unknownKind(model.AgentTool{Name: "mcp__a__b", Kind: "other"}) || unknownKind(model.AgentTool{Name: "x"}) {
		t.Fatal("unknownKind")
	}
}

func TestGateUnknownKindStepTaintsAndMarksActed(t *testing.T) {
	h := &gateScript{calls: []scriptedCall{{step: &model.AgentStep{N: 1, Tools: []model.AgentTool{{Name: "Mystery", Kind: "other"}}}}}}
	g, _ := newGateRig(t, h, "full")
	g.start("go", "").finish(t)
	if d := g.delivery(t); !d.Tainted || !d.Acted {
		t.Fatalf("delivery: %+v", d)
	}
}

func TestGateAllowedOutsideReadPermissionTaints(t *testing.T) {
	h := &gateScript{calls: []scriptedCall{{perm: &model.PermissionRequest{Server: "github", Tool: "get_issue"}}}}
	g, _ := newGateRig(t, h, "ask")
	g.start("go", "").finish(t)
	if d := g.delivery(t); !d.Tainted || d.Acted || len(d.TaintSources) != 1 || d.TaintSources[0] != "github: get_issue" {
		t.Fatalf("delivery: %+v", d)
	}
}

func TestGateSelection(t *testing.T) {
	g := &turnGate{}
	sel := model.MCPSelection{Allow: []string{"mcp__gh__get_issue", "mcp__gh__create_issue", "mcp__jira__get_issue"}, Ask: []string{"mcp__gh__create_issue"}}
	out := gateSelection(g, sel, nil)
	if len(out.Ask) != 3 || !g.userAsk["mcp__gh__create_issue"] || g.userAsk["mcp__gh__get_issue"] {
		t.Fatalf("all allowed asked, user ask kept: %+v %v", out.Ask, g.userAsk)
	}
	out = gateSelection(&turnGate{}, sel, []string{"gh", "mcp__jira__get_issue"})
	if len(out.Allow) != 3 {
		t.Fatalf("server and tool names: %v", out.Allow)
	}
	out = gateSelection(&turnGate{}, sel, []string{"jira"})
	if len(out.Allow) != 1 || out.Allow[0] != "mcp__jira__get_issue" || len(out.Ask) != 1 {
		t.Fatalf("narrowed: %+v", out)
	}
}
