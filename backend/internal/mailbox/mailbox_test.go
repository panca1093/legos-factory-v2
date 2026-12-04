package mailbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"legos-factory/backend/internal/mailbox"
	"legos-factory/backend/internal/store"
)

func newStore(t *testing.T) *mailbox.Store {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	var n, tick atomic.Int64
	return &mailbox.Store{
		DB:    db,
		NewID: func() string { return fmt.Sprintf("id%03d", n.Add(1)) },
		Now:   func() time.Time { return time.Unix(1_000_000+tick.Add(1), 0) },
	}
}

func body(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func question(thread, idem string) mailbox.Message {
	return mailbox.Message{ThreadID: thread, Kind: mailbox.KindQuestion, FromKind: "user", Body: body(mailbox.Question{Text: "hi"}), IdemKey: idem}
}

func userTo(lane string) []mailbox.Target {
	return []mailbox.Target{{Lane: lane, ToID: "p1", Origin: "user"}}
}

func count(t *testing.T, s *mailbox.Store, table string) int {
	t.Helper()
	var n int
	if err := s.DB.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestEnqueueWritesMessageAndDeliveries(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	ds, err := s.Enqueue(ctx, question("t1", ""), []mailbox.Target{{Lane: "agent:a", ToID: "a", Origin: "user"}, {Lane: "agent:b", ToID: "b", Origin: "user"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(ds) != 2 || count(t, s, "mailbox_messages") != 1 || count(t, s, "mailbox_deliveries") != 2 {
		t.Fatalf("deliveries=%d", len(ds))
	}
	d := ds[0]
	if d.Hop != 1 || d.State != mailbox.StateQueued || d.Trust != mailbox.TrustTrusted || d.Kind != mailbox.KindQuestion || d.Attempt != 1 {
		t.Fatalf("unexpected %+v", d)
	}
}

func TestEnqueueRollsBackOnFailure(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	s.NewID = func() string { return "same" } // second delivery collides on the primary key
	_, err := s.Enqueue(ctx, mailbox.Message{ID: "m", ThreadID: "t", Kind: mailbox.KindQuestion, FromKind: "user", Body: body(mailbox.Question{Text: "x"})},
		[]mailbox.Target{{Lane: "a", Origin: "user"}, {Lane: "b", Origin: "user"}}, nil)
	if err == nil {
		t.Fatal("expected error")
	}
	if count(t, s, "mailbox_messages") != 0 || count(t, s, "mailbox_deliveries") != 0 {
		t.Fatal("partial write survived")
	}
}

func TestEnqueueIdemKeyWritesOnce(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	a, err := s.Enqueue(ctx, question("t1", "k1"), userTo("agent:a"), nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Enqueue(ctx, question("t1", "k1"), userTo("agent:a"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != 1 || len(b) != 1 || a[0].ID != b[0].ID || count(t, s, "mailbox_messages") != 1 || count(t, s, "mailbox_deliveries") != 1 {
		t.Fatalf("a=%v b=%v", a, b)
	}
}

func TestEnqueueRejectsInvalid(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	tests := []struct {
		name string
		kind mailbox.Kind
		body any
	}{
		{"question no text", mailbox.KindQuestion, mailbox.Question{}},
		{"handoff no acceptance", mailbox.KindHandoff, mailbox.Handoff{Task: "t"}},
		{"handoff no task", mailbox.KindHandoff, mailbox.Handoff{Acceptance: "a"}},
		{"finding no severity", mailbox.KindFinding, mailbox.Finding{Summary: "s"}},
		{"approval no tool", mailbox.KindApproval, mailbox.Approval{Action: "a"}},
		{"result blank", mailbox.KindResult, mailbox.Result{Summary: "  "}},
		{"unknown kind", "gossip", mailbox.Question{Text: "x"}},
		{"not an object", mailbox.KindQuestion, "text"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.Enqueue(ctx, mailbox.Message{ThreadID: "t", Kind: tc.kind, FromKind: "user", Body: body(tc.body)}, userTo("l"), nil)
			if !errors.Is(err, mailbox.ErrInvalidMessage) {
				t.Fatalf("err=%v", err)
			}
		})
	}
	if _, err := s.Enqueue(ctx, question("t", ""), nil, nil); !errors.Is(err, mailbox.ErrInvalidMessage) {
		t.Fatalf("no targets: %v", err)
	}
	valid := []mailbox.Message{
		{ThreadID: "t", Kind: mailbox.KindHandoff, FromKind: "user", Body: body(mailbox.Handoff{Task: "t", Acceptance: "a"})},
		{ThreadID: "t", Kind: mailbox.KindFinding, FromKind: "user", Body: body(mailbox.Finding{Summary: "s", Severity: "high"})},
		{ThreadID: "t", Kind: mailbox.KindApproval, FromKind: "user", Body: body(mailbox.Approval{Action: "a", Tool: "t"})},
		{ThreadID: "t", Kind: mailbox.KindResult, FromKind: "user", Body: body(mailbox.Result{Summary: "s"})},
	}
	for _, m := range valid {
		if _, err := s.Enqueue(ctx, m, userTo("l"), nil); err != nil {
			t.Fatalf("%s: %v", m.Kind, err)
		}
	}
}

func TestHopLimit(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	ds, _ := s.Enqueue(ctx, question("t", ""), userTo("l"), nil)
	cause := &ds[0]
	for hop := 2; hop <= mailbox.MaxHops+1; hop++ {
		next, err := s.Enqueue(ctx, mailbox.Message{ThreadID: "t", Kind: mailbox.KindResult, FromKind: "agent", FromID: "x", Body: body(mailbox.Result{Summary: "s"})}, []mailbox.Target{{Lane: "l", Origin: "agent"}}, cause)
		if hop > mailbox.MaxHops {
			if !errors.Is(err, mailbox.ErrHopLimit) {
				t.Fatalf("hop %d err=%v", hop, err)
			}
			return
		}
		if err != nil || next[0].Hop != hop || next[0].ParentID != cause.ID {
			t.Fatalf("hop %d: %v %+v", hop, err, next)
		}
		cause = &next[0]
	}
}

func TestBackToSenderRefused(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	m := mailbox.Message{ThreadID: "t", Kind: mailbox.KindQuestion, FromKind: "agent", FromID: "alice", Body: body(mailbox.Question{Text: "q"})}
	ds, _ := s.Enqueue(ctx, m, []mailbox.Target{{Lane: "agent:bob", ToID: "bob", Origin: "agent"}}, nil)
	tests := []struct {
		name string
		kind mailbox.Kind
		body any
		to   string
		err  error
	}{
		{"question back", mailbox.KindQuestion, mailbox.Question{Text: "q"}, "alice", mailbox.ErrBackToSender},
		{"handoff back", mailbox.KindHandoff, mailbox.Handoff{Task: "t", Acceptance: "a"}, "alice", mailbox.ErrBackToSender},
		{"result back is fine", mailbox.KindResult, mailbox.Result{Summary: "s"}, "alice", nil},
		{"question to another", mailbox.KindQuestion, mailbox.Question{Text: "q"}, "carol", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.Enqueue(ctx, mailbox.Message{ThreadID: "t", Kind: tc.kind, FromKind: "agent", FromID: "bob", Body: body(tc.body)},
				[]mailbox.Target{{Lane: "agent:" + tc.to, ToID: tc.to, Origin: "agent"}}, &ds[0])
			if !errors.Is(err, tc.err) {
				t.Fatalf("err=%v want %v", err, tc.err)
			}
		})
	}
}

func TestTrustInheritsLowest(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	untrusted, _ := s.Enqueue(ctx, question("t", ""), []mailbox.Target{{Lane: "l", Origin: "external"}}, nil)
	trusted, _ := s.Enqueue(ctx, question("t", ""), userTo("l"), nil)
	if untrusted[0].Trust != mailbox.TrustUntrusted || trusted[0].Trust != mailbox.TrustTrusted {
		t.Fatal("root trust wrong")
	}
	res := mailbox.Message{ThreadID: "t", Kind: mailbox.KindResult, FromKind: "agent", FromID: "x", Body: body(mailbox.Result{Summary: "s"})}
	tests := []struct {
		name   string
		cause  mailbox.Delivery
		origin string
		want   mailbox.Trust
	}{
		{"untrusted cause, user target", untrusted[0], "user", mailbox.TrustUntrusted},
		{"trusted cause, agent target", trusted[0], "agent", mailbox.TrustUntrusted},
		{"trusted cause, user target", trusted[0], "user", mailbox.TrustTrusted},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ds, err := s.Enqueue(ctx, res, []mailbox.Target{{Lane: "l2", Origin: tc.origin}}, &tc.cause)
			if err != nil || ds[0].Trust != tc.want {
				t.Fatalf("err=%v %+v", err, ds)
			}
		})
	}
}

func TestTrustOf(t *testing.T) {
	for origin, want := range map[string]mailbox.Trust{"user": mailbox.TrustTrusted, "agent": mailbox.TrustUntrusted, "schedule": mailbox.TrustUntrusted, "external": mailbox.TrustUntrusted, "gateway:x": mailbox.TrustUntrusted} {
		if mailbox.TrustOf(origin) != want {
			t.Errorf("%s", origin)
		}
	}
	if mailbox.AgentLane("p1") != "agent:p1" {
		t.Error("lane")
	}
}

func TestClaim(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	if d, err := s.Claim(ctx, "agent:a"); d != nil || err != nil {
		t.Fatalf("empty lane: %v %v", d, err)
	}
	first, _ := s.Enqueue(ctx, question("t", ""), userTo("agent:a"), nil)
	second, _ := s.Enqueue(ctx, question("t", ""), userTo("agent:a"), nil)
	other, _ := s.Enqueue(ctx, question("t", ""), userTo("agent:b"), nil)

	d, err := s.Claim(ctx, "agent:a")
	if err != nil || d == nil || d.ID != first[0].ID || d.State != mailbox.StateRunning {
		t.Fatalf("claim: %v %+v", err, d)
	}
	if d2, err := s.Claim(ctx, "agent:a"); d2 != nil || err != nil {
		t.Fatalf("busy lane: %v %v", d2, err)
	}
	if d3, _ := s.Claim(ctx, "agent:b"); d3 == nil || d3.ID != other[0].ID {
		t.Fatal("other lane must be independent")
	}
	if err := s.Hold(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if d2, _ := s.Claim(ctx, "agent:a"); d2 != nil {
		t.Fatal("held delivery still owns the lane")
	}
	if err := s.Complete(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if d2, _ := s.Claim(ctx, "agent:a"); d2 == nil || d2.ID != second[0].ID {
		t.Fatal("next queued after done")
	}
}

func TestClaimConcurrent(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	for i := 0; i < 6; i++ {
		if _, err := s.Enqueue(ctx, question("t", ""), userTo("agent:a"), nil); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	var won atomic.Int32
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if d, err := s.Claim(ctx, "agent:a"); err == nil && d != nil {
				won.Add(1)
			}
		}()
	}
	wg.Wait()
	var running int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM mailbox_deliveries WHERE lane = 'agent:a' AND state = 'running'`).Scan(&running); err != nil {
		t.Fatal(err)
	}
	if won.Load() != 1 || running != 1 {
		t.Fatalf("won=%d running=%d", won.Load(), running)
	}
}

func TestStateTransitions(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	fresh := func() string {
		ds, _ := s.Enqueue(ctx, question("t", ""), userTo(fmt.Sprintf("lane%d", time.Now().UnixNano())), nil)
		return ds[0].ID
	}
	claimed := func() string {
		ds, _ := s.Enqueue(ctx, question("t", ""), userTo(fmt.Sprintf("lane%d", time.Now().UnixNano())), nil)
		d, _ := s.Claim(ctx, ds[0].Lane)
		return d.ID
	}
	tests := []struct {
		name  string
		setup func() string
		op    func(string) error
		err   error
		want  mailbox.State
	}{
		{"hold running", claimed, func(id string) error { return s.Hold(ctx, id) }, nil, mailbox.StateHeld},
		{"hold queued", fresh, func(id string) error { return s.Hold(ctx, id) }, mailbox.ErrBadState, mailbox.StateQueued},
		{"resume running", claimed, func(id string) error { return s.Resume(ctx, id) }, mailbox.ErrBadState, mailbox.StateRunning},
		{"resume held", func() string { id := claimed(); _ = s.Hold(ctx, id); return id }, func(id string) error { return s.Resume(ctx, id) }, nil, mailbox.StateRunning},
		{"complete running", claimed, func(id string) error { return s.Complete(ctx, id) }, nil, mailbox.StateDone},
		{"complete queued", fresh, func(id string) error { return s.Complete(ctx, id) }, mailbox.ErrBadState, mailbox.StateQueued},
		{"complete held", func() string { id := claimed(); _ = s.Hold(ctx, id); return id }, func(id string) error { return s.Complete(ctx, id) }, nil, mailbox.StateDone},
		{"fail running", claimed, func(id string) error { return s.Fail(ctx, id, "boom") }, nil, mailbox.StateFailed},
		{"fail done", func() string { id := claimed(); _ = s.Complete(ctx, id); return id }, func(id string) error { return s.Fail(ctx, id, "x") }, mailbox.ErrBadState, mailbox.StateDone},
		{"unknown id", func() string { return "nope" }, func(id string) error { return s.Complete(ctx, id) }, mailbox.ErrNotFound, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			id := tc.setup()
			if err := tc.op(id); !errors.Is(err, tc.err) {
				t.Fatalf("err=%v want %v", err, tc.err)
			}
			if tc.want == "" {
				return
			}
			if d, _ := s.Get(ctx, id); d.State != tc.want {
				t.Fatalf("state=%s want %s", d.State, tc.want)
			}
		})
	}
	id := claimed()
	_ = s.Fail(ctx, id, "boom")
	if d, _ := s.Get(ctx, id); d.Error != "boom" {
		t.Fatalf("error=%q", d.Error)
	}
	if err := s.MarkActed(ctx, "nope"); !errors.Is(err, mailbox.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestTaintAppendsSourceOnce(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	ds, _ := s.Enqueue(ctx, question("t", ""), userTo("l"), nil)
	if ds[0].Tainted {
		t.Fatal("starts clean")
	}
	for _, src := range []string{"gh: get_pr #1", "gh: get_pr #1", "web: fetch"} {
		if err := s.Taint(ctx, ds[0].ID, src); err != nil {
			t.Fatal(err)
		}
	}
	d, _ := s.Get(ctx, ds[0].ID)
	if !d.Tainted || !slices.Equal(d.TaintSources, []string{"gh: get_pr #1", "web: fetch"}) {
		t.Fatalf("%+v", d)
	}
	if err := s.Taint(ctx, "nope", "x"); !errors.Is(err, mailbox.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestReconcile(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	mk := func(lane string) string {
		_, _ = s.Enqueue(ctx, question("t", ""), userTo(lane), nil)
		d, _ := s.Claim(ctx, lane)
		return d.ID
	}
	notActed, acted, held, queued := mk("l1"), mk("l2"), mk("l3"), func() string {
		ds, _ := s.Enqueue(ctx, question("t", ""), userTo("l4"), nil)
		return ds[0].ID
	}()
	done := mk("l5")
	_ = s.MarkActed(ctx, acted)
	_ = s.Hold(ctx, held)
	_ = s.Complete(ctx, done)

	n, err := s.Reconcile(ctx)
	if err != nil || n != 3 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	for id, want := range map[string]string{
		notActed: "interrupted before acting; safe to retry",
		acted:    "interrupted after acting; check before retrying",
		held:     "interrupted before acting; safe to retry",
	} {
		d, _ := s.Get(ctx, id)
		if d.State != mailbox.StateInterrupted || d.Error != want {
			t.Errorf("%s: %s %q", id, d.State, d.Error)
		}
	}
	if d, _ := s.Get(ctx, queued); d.State != mailbox.StateQueued {
		t.Error("queued untouched")
	}
	if d, _ := s.Get(ctx, done); d.State != mailbox.StateDone {
		t.Error("done untouched")
	}
}

func TestThreadOldestFirst(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	a, _ := s.Enqueue(ctx, question("t1", ""), userTo("l"), nil)
	_, _ = s.Enqueue(ctx, question("t2", ""), userTo("l"), nil)
	b, _ := s.Enqueue(ctx, question("t1", ""), userTo("l"), nil)
	ds, err := s.Thread(ctx, "t1")
	if err != nil || len(ds) != 2 || ds[0].ID != a[0].ID || ds[1].ID != b[0].ID || ds[0].Kind != mailbox.KindQuestion {
		t.Fatalf("%v %+v", err, ds)
	}
}

func TestEnqueueRunningConcurrentOneWins(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	var wg sync.WaitGroup
	var won, busy atomic.Int32
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d, _, err := s.EnqueueRunning(ctx, question("t", fmt.Sprintf("k%d", i)), mailbox.Target{Lane: "chat:t", Origin: "user"})
			switch {
			case err == nil && d != nil && d.State == mailbox.StateRunning:
				won.Add(1)
			case errors.Is(err, mailbox.ErrLaneBusy):
				busy.Add(1)
			default:
				t.Errorf("unexpected: %v %v", d, err)
			}
		}()
	}
	wg.Wait()
	if won.Load() != 1 || busy.Load() != 15 || count(t, s, "mailbox_messages") != 1 || count(t, s, "mailbox_deliveries") != 1 {
		t.Fatalf("won=%d busy=%d msgs=%d deliveries=%d", won.Load(), busy.Load(), count(t, s, "mailbox_messages"), count(t, s, "mailbox_deliveries"))
	}
}

func TestEnqueueRunningHeldLaneIsBusyAndDuplicateWins(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	d, _, err := s.EnqueueRunning(ctx, question("t", "k1"), mailbox.Target{Lane: "l", Origin: "user"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Hold(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.EnqueueRunning(ctx, question("t", "k2"), mailbox.Target{Lane: "l", Origin: "user"}); !errors.Is(err, mailbox.ErrLaneBusy) {
		t.Fatalf("held lane: %v", err)
	}
	if _, dup, err := s.EnqueueRunning(ctx, question("t", "k1"), mailbox.Target{Lane: "l", Origin: "user"}); err != nil || dup == nil || dup.ID != d.ID {
		t.Fatalf("duplicate before busy: %v %v", dup, err)
	}
	if got, err := s.ByIdem(ctx, "t", "k1"); err != nil || got == nil || got.ID != d.ID {
		t.Fatalf("ByIdem: %v %v", got, err)
	}
	if got, _ := s.ByIdem(ctx, "other", "k1"); got != nil {
		t.Fatalf("idem key is per thread: %v", got)
	}
	if count(t, s, "mailbox_messages") != 1 {
		t.Fatalf("a refused send left rows: %d", count(t, s, "mailbox_messages"))
	}
}

func TestIdemKeyIsPerThread(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	for _, th := range []string{"t1", "t2"} {
		if _, err := s.Enqueue(ctx, question(th, "same"), userTo("agent:a"), nil); err != nil {
			t.Fatal(err)
		}
	}
	if count(t, s, "mailbox_messages") != 2 {
		t.Fatalf("messages: %d", count(t, s, "mailbox_messages"))
	}
}

func TestRunningTo(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	if _, _, err := s.EnqueueRunning(ctx, question("t", "k"), mailbox.Target{Lane: "agent:p1:t", ToID: "p1", Origin: "user"}); err != nil {
		t.Fatal(err)
	}
	got, err := s.RunningTo(ctx, []string{"p1", "p2"})
	if err != nil || !got["p1"] || got["p2"] {
		t.Fatalf("%v %v", got, err)
	}
}
