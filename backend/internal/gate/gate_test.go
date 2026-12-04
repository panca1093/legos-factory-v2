package gate_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"legos-factory/backend/internal/gate"
	"legos-factory/backend/internal/model"
	"legos-factory/backend/internal/store"
)

func cmd(s string) map[string]any { return map[string]any{"command": s} }

func TestClassify(t *testing.T) {
	repo := model.RepoToolServer
	tests := []struct {
		name         string
		server, tool string
		input        map[string]any
		want         gate.Class
	}{
		{"claude Edit", repo, "Edit", map[string]any{"file_path": "a.go"}, gate.ClassWrite},
		{"claude Write", repo, "Write", nil, gate.ClassWrite},
		{"claude MultiEdit", repo, "MultiEdit", nil, gate.ClassWrite},
		{"acp edit", repo, "edit", nil, gate.ClassWrite},
		{"acp delete", repo, "delete", nil, gate.ClassWrite},
		{"acp move", repo, "move", nil, gate.ClassWrite},
		{"claude Read", repo, "Read", nil, gate.ClassRead},
		{"claude Grep", repo, "Grep", nil, gate.ClassRead},
		{"acp read", repo, "read", nil, gate.ClassRead},
		{"acp search", repo, "search", nil, gate.ClassRead},
		{"git status", repo, "Bash", cmd("git status"), gate.ClassShellReadonly},
		{"git diff flags", repo, "Bash", cmd("git diff --stat HEAD~1"), gate.ClassShellReadonly},
		{"go test", repo, "Bash", cmd("go test ./..."), gate.ClassShellReadonly},
		{"go vet", repo, "execute", cmd("go vet ./..."), gate.ClassShellReadonly},
		{"ls", repo, "Bash", cmd("ls -la"), gate.ClassShellReadonly},
		{"argv form", repo, "execute", map[string]any{"command": []any{"git", "log", "-3"}}, gate.ClassShellReadonly},
		{"git push", repo, "Bash", cmd("git push origin fix/x"), gate.ClassShell},
		{"git commit", repo, "Bash", cmd("git commit -m x"), gate.ClassShell},
		{"go build", repo, "Bash", cmd("go build ./..."), gate.ClassShell},
		{"rm -rf", repo, "Bash", cmd("rm -rf /tmp/x"), gate.ClassShell},
		{"chained", repo, "Bash", cmd("ls && rm x"), gate.ClassShell},
		{"redirect", repo, "Bash", cmd("echo hi > f"), gate.ClassShell},
		{"substitution", repo, "Bash", cmd("cat $(ls)"), gate.ClassShell},
		{"find exec", repo, "Bash", cmd("find . -exec rm {} +"), gate.ClassShell},
		{"git branch delete", repo, "Bash", cmd("git branch -D x"), gate.ClassShell},
		{"git branch list", repo, "Bash", cmd("git branch -a"), gate.ClassShellReadonly},
		{"no command", repo, "Bash", nil, gate.ClassShell},
		{"webfetch", repo, "WebFetch", nil, gate.ClassOutsideRead},
		{"websearch", repo, "WebSearch", nil, gate.ClassOutsideRead},
		{"acp fetch", repo, "fetch", nil, gate.ClassOutsideRead},
		{"unknown own tool", repo, "Mystery", nil, gate.ClassShell},
		{"mcp get_", "github", "get_pull_request", nil, gate.ClassOutsideRead},
		{"mcp list_", "github", "list_issues", nil, gate.ClassOutsideRead},
		{"mcp search", "jira", "searchJiraIssues", nil, gate.ClassOutsideRead},
		{"mcp getJira", "jira", "getJiraIssue", nil, gate.ClassOutsideRead},
		{"mcp prefixed name", "github", "mcp__github__get_file", nil, gate.ClassOutsideRead},
		{"mcp create_", "github", "create_pull_request", nil, gate.ClassOutsideWrite},
		{"mcp delete_", "slack", "delete_message", nil, gate.ClassOutsideWrite},
		{"mcp send", "slack", "slack_send_message", nil, gate.ClassOutsideWrite},
		{"mcp get_or_create", "x", "get_or_create_issue", nil, gate.ClassOutsideWrite},
		{"mcp list_and_archive", "x", "list_and_archive", nil, gate.ClassOutsideWrite},
		{"mcp query", "x", "query", nil, gate.ClassOutsideWrite},
		{"mcp query_logs", "grafana", "query_loki_logs", nil, gate.ClassOutsideWrite},
		{"mcp search_issues", "x", "search_issues", nil, gate.ClassOutsideRead},
		{"mcp createPullRequest", "x", "createPullRequest", nil, gate.ClassOutsideWrite},
		{"mcp getting is not get", "x", "getaway", nil, gate.ClassOutsideWrite},
		{"mcp describe", "x", "describe-table", nil, gate.ClassOutsideRead},
		{"mcp unknown verb", "x", "frobnicate", nil, gate.ClassOutsideWrite},
		{"go test -exec", repo, "Bash", cmd("go test -exec ./x ./..."), gate.ClassShell},
		{"go test -toolexec", repo, "Bash", cmd("go test -toolexec ./x ./..."), gate.ClassShell},
		{"go vet -vettool", repo, "Bash", cmd("go vet -vettool=./x ./..."), gate.ClassShell},
		{"rg --pre", repo, "Bash", cmd("rg --pre ./x foo"), gate.ClassShell},
		{"tree -o", repo, "Bash", cmd("tree -o out"), gate.ClassShell},
		{"find -fprintf", repo, "Bash", cmd("find . -fprintf out x"), gate.ClassShell},
		{"find -fls", repo, "Bash", cmd("find . -fls out"), gate.ClassShell},
		{"find -fprint0", repo, "Bash", cmd("find . -fprint0 out"), gate.ClassShell},
		{"git branch new", repo, "Bash", cmd("git branch newbranch"), gate.ClassShell},
		{"git diff ext-diff", repo, "Bash", cmd("git diff --ext-diff"), gate.ClassShell},
		{"cat .env", repo, "Bash", cmd("cat .env"), gate.ClassShell},
		{"cat ssh", repo, "Bash", cmd("cat ~/.ssh/id_rsa"), gate.ClassShell},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := gate.Classify(tc.server, tc.tool, tc.input); got != tc.want {
				t.Fatalf("got %s want %s", got, tc.want)
			}
		})
	}
}

func TestDecide(t *testing.T) {
	changes := []gate.Class{gate.ClassWrite, gate.ClassShell, gate.ClassOutsideWrite, gate.ClassMemoryWrite}
	nonChanges := []gate.Class{gate.ClassRead, gate.ClassShellReadonly, gate.ClassOutsideRead}
	clean, tainted := gate.Turn{}, gate.Turn{Tainted: true}

	for _, l := range []gate.Level{gate.LevelFull, gate.LevelEdits, gate.LevelAsk} {
		for _, c := range nonChanges {
			for _, tr := range []gate.Turn{clean, tainted} {
				if d, r := gate.Decide(l, c, tr); d != gate.Allow || r != "" {
					t.Errorf("%s %s tainted=%v: %s %q", l, c, tr.Tainted, d, r)
				}
			}
		}
		for _, c := range changes {
			if d, r := gate.Decide(l, c, tainted); d != gate.Hold || r != "outside content" {
				t.Errorf("tainted %s %s: %s %q", l, c, d, r)
			}
		}
	}
	tests := []struct {
		l      gate.Level
		c      gate.Class
		want   gate.Decision
		reason string
	}{
		{gate.LevelFull, gate.ClassWrite, gate.Allow, ""},
		{gate.LevelFull, gate.ClassShell, gate.Allow, ""},
		{gate.LevelFull, gate.ClassOutsideWrite, gate.Allow, ""},
		{gate.LevelFull, gate.ClassMemoryWrite, gate.Allow, ""},
		{gate.LevelEdits, gate.ClassWrite, gate.Allow, ""},
		{gate.LevelEdits, gate.ClassShell, gate.Hold, "accept edits allows file edits only"},
		{gate.LevelEdits, gate.ClassOutsideWrite, gate.Hold, "accept edits allows file edits only"},
		{gate.LevelEdits, gate.ClassMemoryWrite, gate.Hold, "accept edits allows file edits only"},
		{gate.LevelAsk, gate.ClassWrite, gate.Hold, "ask approval"},
		{gate.LevelAsk, gate.ClassShell, gate.Hold, "ask approval"},
		{gate.LevelAsk, gate.ClassOutsideWrite, gate.Hold, "ask approval"},
		{gate.LevelAsk, gate.ClassMemoryWrite, gate.Hold, "ask approval"},
	}
	for _, tc := range tests {
		t.Run(fmt.Sprintf("%s/%s", tc.l, tc.c), func(t *testing.T) {
			if d, r := gate.Decide(tc.l, tc.c, clean); d != tc.want || r != tc.reason {
				t.Fatalf("%s %q", d, r)
			}
		})
	}
}

func TestTurnObserve(t *testing.T) {
	var turn gate.Turn
	for _, c := range []gate.Class{gate.ClassRead, gate.ClassWrite, gate.ClassShellReadonly, gate.ClassOutsideWrite} {
		turn.Observe(c, "x")
	}
	if turn.Tainted || len(turn.Sources) != 0 {
		t.Fatal("only outside_read taints")
	}
	turn.Observe(gate.ClassOutsideRead, "github: get_pull_request #121")
	turn.Observe(gate.ClassOutsideRead, "github: get_pull_request #121")
	turn.Observe(gate.ClassRead, "")
	turn.Observe(gate.ClassWrite, "")
	if !turn.Tainted || !slices.Equal(turn.Sources, []string{"github: get_pull_request #121"}) {
		t.Fatalf("%+v", turn)
	}
}

func TestAction(t *testing.T) {
	repo := model.RepoToolServer
	tests := []struct {
		name         string
		server, tool string
		input        map[string]any
		want         string
	}{
		{"edit", repo, "Edit", map[string]any{"file_path": "backend/x.go"}, "Edit backend/x.go"},
		{"write path key", repo, "write", map[string]any{"path": "a.md"}, "Edit a.md"},
		{"edit no path", repo, "Edit", nil, "Edit"},
		{"delete", repo, "delete", map[string]any{"path": "a.md"}, "Delete a.md"},
		{"shell", repo, "Bash", cmd("git push origin fix/x"), "Run: git push origin fix/x"},
		{"argv", repo, "execute", map[string]any{"command": []any{"git", "push"}}, "Run: git push"},
		{"shell no command", repo, "Bash", nil, "Run a command"},
		{"mcp", "github", "create_pull_request", nil, "github: create_pull_request"},
		{"read", repo, "Read", nil, "Read"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := gate.Action(tc.server, tc.tool, tc.input); got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}

func newApprovals(t *testing.T) *gate.Approvals {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	var n, tick atomic.Int64
	return &gate.Approvals{
		DB:    db,
		NewID: func() string { return fmt.Sprintf("ap%03d", n.Add(1)) },
		Now:   func() time.Time { return time.Unix(2_000_000+tick.Add(1), 0) },
	}
}

func mkApproval(thread string) *gate.Approval {
	return &gate.Approval{DeliveryID: "d1", ThreadID: thread, PersonaID: "p1", Action: "Run: git push", Server: "repo", Tool: "Bash",
		Input: `{"command":"git push"}`, Class: gate.ClassShell, Reason: "outside content", TaintSources: []string{"github: get_pr #1"}}
}

func TestApprovalsLifecycle(t *testing.T) {
	a, ctx := newApprovals(t), context.Background()
	ap := mkApproval("t1")
	if err := a.Create(ctx, ap); err != nil {
		t.Fatal(err)
	}
	if ap.ID == "" || ap.State != "pending" {
		t.Fatalf("%+v", ap)
	}
	got, err := a.Thread(ctx, "t1")
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
	g := got[0]
	if g.Action != ap.Action || g.Class != gate.ClassShell || !slices.Equal(g.TaintSources, ap.TaintSources) || g.DecidedAt != nil || g.State != "pending" {
		t.Fatalf("%+v", g)
	}

	if err := a.Decide(ctx, ap.ID, true); err != nil {
		t.Fatal(err)
	}
	got, _ = a.Thread(ctx, "t1")
	if got[0].State != "approved" || got[0].DecidedAt == nil {
		t.Fatalf("%+v", got[0])
	}
	if err := a.Decide(ctx, ap.ID, false); !errors.Is(err, gate.ErrNotPending) {
		t.Fatalf("second decide: %v", err)
	}
	if err := a.Expire(ctx, ap.ID); !errors.Is(err, gate.ErrNotPending) {
		t.Fatalf("expire decided: %v", err)
	}
	if err := a.Decide(ctx, "nope", true); !errors.Is(err, gate.ErrNotPending) {
		t.Fatalf("unknown: %v", err)
	}

	denied, expired := mkApproval("t1"), mkApproval("t1")
	_ = a.Create(ctx, denied)
	_ = a.Create(ctx, expired)
	if err := a.Decide(ctx, denied.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := a.Expire(ctx, expired.ID); err != nil {
		t.Fatal(err)
	}
	got, _ = a.Thread(ctx, "t1")
	if len(got) != 3 || got[0].ID != expired.ID || got[0].State != "expired" || got[1].State != "denied" || got[2].State != "approved" {
		t.Fatalf("newest first: %+v", got)
	}
}

func TestPendingByThread(t *testing.T) {
	a, ctx := newApprovals(t), context.Background()
	for _, th := range []string{"t1", "t1", "t2", "t3"} {
		_ = a.Create(ctx, mkApproval(th))
	}
	all, _ := a.Thread(ctx, "t3")
	_ = a.Decide(ctx, all[0].ID, true)

	got, err := a.PendingByThread(ctx, []string{"t1", "t2", "t3", "t4"})
	if err != nil || len(got) != 2 || got["t1"] != 2 || got["t2"] != 1 {
		t.Fatalf("%v %v", got, err)
	}
	if got, err := a.PendingByThread(ctx, nil); err != nil || len(got) != 0 {
		t.Fatalf("%v %v", got, err)
	}
}
