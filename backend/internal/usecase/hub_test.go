package usecase

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"legos-factory/backend/internal/gate"
	"legos-factory/backend/internal/hub"
	"legos-factory/backend/internal/mailbox"
	"legos-factory/backend/internal/model"
	"legos-factory/backend/internal/store"
)

// hubScript is a harness that takes HTTP MCP servers and, like Claude would, calls the hub it was given.
type hubScript struct {
	mu      sync.Mutex
	hub     *hub.Hub
	sess    hub.Session
	calls   []map[string]any // tools/call params, run in order
	req     model.AgentRequest
	results []string
	done    chan struct{}
}

func (*hubScript) Name() string                         { return "hubscript" }
func (*hubScript) Cancel(context.Context, string) error { return nil }
func (*hubScript) SupportsHTTPMCP(context.Context) bool { return true }
func (h *hubScript) Start(_ context.Context, req model.AgentRequest) (model.AgentSession, error) {
	h.req = req
	h.done = make(chan struct{})
	go func() {
		defer close(h.done)
		for _, p := range h.calls {
			b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": p})
			out, _ := h.hub.Handle(context.Background(), h.sess, b)
			var m struct {
				Result struct {
					Content []struct{ Text string }
					IsError bool
				}
				Error *struct{ Message string }
			}
			_ = json.Unmarshal(out, &m)
			switch {
			case m.Error != nil:
				h.add("error:" + m.Error.Message)
			case m.Result.IsError:
				h.add("isError:" + m.Result.Content[0].Text)
			default:
				h.add("ok:" + m.Result.Content[0].Text)
			}
		}
	}()
	return idSession("s1"), nil
}
func (h *hubScript) add(s string) {
	h.mu.Lock()
	h.results = append(h.results, s)
	h.mu.Unlock()
}
func (h *hubScript) Result(ctx context.Context, _ string) (model.AgentResult, error) {
	select {
	case <-h.done:
		h.mu.Lock()
		defer h.mu.Unlock()
		return model.AgentResult{Text: strings.Join(h.results, "|")}, nil
	case <-ctx.Done():
		return model.AgentResult{}, ctx.Err()
	}
}

type hubRig struct {
	*gateRig
	h        *hubScript
	hub      *hub.Hub
	sessions *hub.Sessions
	ran      []string
}

func newHubRig(t *testing.T, permission string, allow []string, calls ...map[string]any) *hubRig {
	t.Helper()
	h := &hubScript{calls: calls}
	g, p := newGateRig(t, h, permission)
	db := g.chat.Store.(*store.ChatRepo).DB
	if allow != nil {
		if _, err := g.ps.Update(context.Background(), g.ana, p.ID, PersonaPatch{MCPAllow: &allow}); err != nil {
			t.Fatal(err)
		}
	}
	repo := &store.MCPRepo{DB: db}
	for _, rec := range []model.MCPServerRec{
		{Name: "github", Transport: model.MCPHTTP, Auth: model.MCPAuthNone, URL: "https://x.test/mcp", Roles: []string{"chat"}, Status: model.MCPActive, Tools: []model.MCPTool{
			{Name: "get_pr", ReadOnly: true, Enabled: true, InputSchema: json.RawMessage(`{"type":"object"}`)},
			{Name: "create_thing", ReadOnly: true, Enabled: true},
			{Name: "create_issue", Enabled: true},
			{Name: "hidden", ReadOnly: true},
		}},
		{Name: "docs", Transport: model.MCPHTTP, Auth: model.MCPAuthNone, URL: "https://y.test/mcp", Roles: []string{"chat"}, Status: model.MCPActive, Tools: []model.MCPTool{{Name: "read_page", ReadOnly: true, Enabled: true}}},
	} {
		rec := rec
		if err := repo.Create(context.Background(), &rec, nil); err != nil {
			t.Fatal(err)
		}
	}
	mcp := &MCPServers{Store: repo}
	g.chat.MCP = mcp
	r := &hubRig{gateRig: g, h: h, sessions: &hub.Sessions{DB: db}}
	r.hub = &hub.Hub{Sessions: r.sessions, Guard: HubGuard{Chat: g.chat}, Up: &HubUpstreams{MCP: mcp, Personas: &store.PersonaRepo{DB: db},
		CallTool: func(_ context.Context, s model.MCPServer, name string, _ any) (string, error) {
			r.ran = append(r.ran, s.Name+"/"+name)
			return "result of " + name, nil
		}}}
	g.chat.HubSessions, g.chat.HubURL = r.sessions, "http://127.0.0.1:8080/api/v1/hub/mcp"
	h.hub, h.sess = r.hub, hub.Session{UserID: g.ana.ID, PersonaID: p.ID, ChatID: g.chatI}
	return r
}

func call(name string) map[string]any {
	return map[string]any{"name": name, "arguments": map[string]any{}}
}

func TestHubTurnGetsOnlyTheHubServerAndTokenEndsWithTheTurn(t *testing.T) {
	r := newHubRig(t, "full", nil)
	r.start("hi", "").finish(t)
	req := r.h.req
	if len(req.MCP) != 1 || req.MCP[0].Name != "legos" || req.MCP[0].Transport != model.MCPHTTP || req.MCP[0].URL != "http://127.0.0.1:8080/api/v1/hub/mcp" {
		t.Fatalf("servers: %+v", req.MCP)
	}
	auth := req.MCP[0].Secret["Authorization"]
	if !strings.HasPrefix(auth, "Bearer ") || len(req.MCPAllow) != 1 || req.MCPAllow[0] != "mcp__legos" || len(req.MCPAsk) != 0 {
		t.Fatalf("auth %q allow %v ask %v", auth, req.MCPAllow, req.MCPAsk)
	}
	if _, err := r.sessions.Resolve(context.Background(), strings.TrimPrefix(auth, "Bearer ")); err == nil {
		t.Fatal("a harness that keeps no session must lose its token when the turn ends")
	}
}

func TestHubListNarrowedByPersonaAllow(t *testing.T) {
	r := newHubRig(t, "full", []string{"github"})
	list := func(allow string) string {
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
		out, err := r.hub.Handle(context.Background(), r.h.sess, b)
		if err != nil {
			t.Fatal(err)
		}
		var m struct {
			Result struct{ Tools []struct{ Name string } }
		}
		_ = json.Unmarshal(out, &m)
		var names []string
		for _, x := range m.Result.Tools {
			names = append(names, x.Name)
		}
		return strings.Join(names, ",")
	}
	if got := list(""); got != "github__get_pr,github__create_thing,github__create_issue" {
		t.Fatalf("server-name allow: %s", got)
	}
	allow := []string{"mcp__docs__read_page", "mcp__github__get_pr"}
	if _, err := r.ps.Update(context.Background(), r.ana, r.h.sess.PersonaID, PersonaPatch{MCPAllow: &allow}); err != nil {
		t.Fatal(err)
	}
	if got := list(""); got != "docs__read_page,github__get_pr" {
		t.Fatalf("tool-name allow: %s", got)
	}
}

func TestHubReadRunsThenWriteHoldsOnTaintAndDenyReachesAgent(t *testing.T) {
	r := newHubRig(t, "full", nil, call("github__get_pr"), call("github__create_issue"))
	lt := r.start("go", "")
	ask := lt.wait(t, "permission")
	if ask.Server != "github" || ask.Tool != "create_issue" || ask.Reason != "outside content" || ask.ApprovalID == "" ||
		len(ask.TaintSources) != 1 || ask.TaintSources[0] != "github: get_pr" {
		t.Fatalf("permission: %+v", ask)
	}
	_ = r.chat.AnswerPermission(context.Background(), r.ana, r.chatI, ask.ReqID, "deny")
	evs := lt.finish(t)
	if got := evs[len(evs)-1].Message.Content; got != "ok:result of get_pr|isError:The owner denied this call." {
		t.Fatalf("agent saw %q", got)
	}
	if len(r.ran) != 1 || r.ran[0] != "github/get_pr" {
		t.Fatalf("upstream calls: %v", r.ran)
	}
	if d := r.delivery(t); !d.Tainted {
		t.Fatalf("an allowed outside read must taint the delivery: %+v", d)
	}
}

func TestHubWriteApprovedRunsAndExpiredNeverRuns(t *testing.T) {
	r := newHubRig(t, "ask", nil, call("github__create_issue"))
	lt := r.start("go", "")
	ask := lt.wait(t, "permission")
	_ = r.chat.AnswerPermission(context.Background(), r.ana, r.chatI, ask.ReqID, "allow")
	evs := lt.finish(t)
	if got := evs[len(evs)-1].Message.Content; got != "ok:result of create_issue" || len(r.ran) != 1 {
		t.Fatalf("agent saw %q ran %v", got, r.ran)
	}

	r = newHubRig(t, "ask", nil, call("github__create_issue"))
	permissionWait = 50 * time.Millisecond
	evs = r.start("go", "").finish(t)
	if got := evs[len(evs)-1].Message.Content; got != "isError:No answer from the owner; not run." || len(r.ran) != 0 {
		t.Fatalf("agent saw %q ran %v", got, r.ran)
	}
}

func TestHubReadOnlyAnnotationBeatsNameRules(t *testing.T) {
	r := newHubRig(t, "ask", nil, call("github__create_thing"), call("docs__read_page"))
	evs := r.start("go", "").finish(t)
	if got := evs[len(evs)-1].Message.Content; got != "ok:result of create_thing|ok:result of read_page" || hasKind(evs, "permission") {
		t.Fatalf("a read_only tool must run without asking even named create_*: %q", got)
	}
}

func TestHubCallWithoutActiveTurnIsRefused(t *testing.T) {
	r := newHubRig(t, "full", nil)
	ok, reason, err := HubGuard{Chat: r.chat}.Check(context.Background(), r.h.sess, "github", "get_pr", true, nil)
	if ok || reason != "No active turn" || err != nil {
		t.Fatalf("%v %q %v", ok, reason, err)
	}
}

func TestHubRevokesKeptSessionTokenWhenSessionEnds(t *testing.T) {
	r := newHubRig(t, "full", nil)
	r.chat.ses = map[string]chatSession{r.chatI: {id: "s1", hubToken: "tok"}}
	tok, err := r.sessions.Issue(context.Background(), r.h.sess, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	r.chat.ses[r.chatI] = chatSession{id: "s1", hubToken: tok}
	r.chat.forget(r.chatI)
	if _, err := r.sessions.Resolve(context.Background(), tok); err == nil {
		t.Fatal("forgetting the session must revoke its token")
	}
}

func TestHubWriteDecidedByPersonaLevelAndTaint(t *testing.T) {
	r := newHubRig(t, "full", nil, call("github__create_issue"))
	evs := r.start("go", "").finish(t)
	if got := evs[len(evs)-1].Message.Content; got != "ok:result of create_issue" || hasKind(evs, "permission") || len(r.ran) != 1 {
		t.Fatalf("full + clean turn must run an MCP write without asking: %q ran %v", got, r.ran)
	}
	for _, c := range []struct{ level, reason string }{
		{"edits", "accept edits allows file edits only"},
		{"ask", "ask approval"},
	} {
		r = newHubRig(t, c.level, nil, call("github__create_issue"))
		ask := r.start("go", "").wait(t, "permission")
		if ask.Tool != "create_issue" || ask.Reason != c.reason {
			t.Fatalf("%s: %+v", c.level, ask)
		}
	}
}

func TestHubStepsClassedByDiscoveredReadOnly(t *testing.T) {
	g := &turnGate{hubRO: map[string]bool{"github__create_thing": true, "github__get_comment": false}}
	for name, want := range map[string]gate.Class{"create_thing": gate.ClassOutsideRead, "get_comment": gate.ClassOutsideWrite, "get_other": gate.ClassOutsideRead} {
		tool := model.AgentTool{Name: "mcp__legos__github__" + name}
		server, n, in := stepCall(tool)
		if got := g.stepClass(tool, server, n, in); got != want {
			t.Fatalf("%s: %s want %s", name, got, want)
		}
	}
}

func TestHubSkillStepsKeepTheTurnClean(t *testing.T) {
	r := newHubRig(t, "full", nil)
	g := &turnGate{hubRO: map[string]bool{}, delivery: &mailbox.Delivery{}}
	steps := []model.AgentTool{
		{Name: "mcp__legos__skills__list"},
		{Name: "mcp__legos__skills__read"},
		{Name: "mcp__legos__skills__read_file"},
	}
	for _, class := range r.chat.observeStep(context.Background(), g, steps) {
		if class != string(gate.ClassRead) {
			t.Errorf("skill step class = %q", class)
		}
	}
	if g.snapshot().Tainted {
		t.Fatal("local catalog steps tainted the turn")
	}
}
