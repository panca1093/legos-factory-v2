package agent

import (
	"errors"
	"strings"
	"testing"

	"legos-factory/backend/internal/model"
)

func agyHarness(t *testing.T, scenario string, env ...string) *ACPHarness {
	h := fakeHarness(t, scenario, env...)
	h.Provider = "antigravity"
	return h
}

func TestAgentProviderAntigravity(t *testing.T) {
	for _, c := range []struct {
		cmd  []string
		want string
	}{
		{[]string{"agy", "acp"}, "antigravity"},
		{[]string{"/home/u/.local/bin/agy", "acp", "--add-dir", "/x/claude-notes"}, "antigravity"},
		{[]string{"npx", "@agentclientprotocol/claude-agent-acp"}, "claude"},
	} {
		if got := agentProvider(c.cmd); got != c.want {
			t.Fatalf("%v: %q, want %q", c.cmd, got, c.want)
		}
	}
}

func TestACPAntigravityPermissions(t *testing.T) {
	ws := t.TempDir()
	for _, c := range []struct {
		role                    model.AgentRole
		kind, path, input, name string
		want                    string
	}{
		{model.AgentForeman, "read", ws + "/a.go", "", "", "no"},
		{model.AgentArchitect, "read", ws + "/a.go", "", "", "no"},
		{model.AgentChat, "read", ws + "/a.go", "", "", "no"},
		{model.AgentBuilder, "read", ws + "/a.go", "", "", "yes"},
		{model.AgentBuilder, "edit", ws + "/a.go", "", "", "yes"},
		{model.AgentBuilder, "execute", "", `{"CommandLine":"go test ./..."}`, "", "yes"},
		{model.AgentInspector, "execute", "", `{"CommandLine":"go test ./..."}`, "", "yes"},
		{model.AgentBuilder, "read", "/etc/passwd", "", "", "no"},
		{model.AgentBuilder, "edit", "", `{"path":"/etc/passwd"}`, "", "no"},
		{model.AgentBuilder, "other", ws + "/a.go", "", "", "no"},
		{model.AgentBuilder, "fetch", "", "", "", "no"},
		{model.AgentBuilder, "execute", "", "", "mcp__workbench__run", "no"},
	} {
		env := []string{"ACP_FAKE_KIND=" + c.kind, "ACP_FAKE_PATH=" + c.path, "ACP_FAKE_INPUT=" + c.input, "ACP_FAKE_NAME=" + c.name}
		res, err := runFake(t, agyHarness(t, "permission", env...), model.AgentRequest{Role: c.role, WorkspaceDir: ws, Prompt: "go"})
		if err != nil || res.Text != c.want {
			t.Fatalf("%s %s %q %q %q: %q %v, want %q", c.role, c.kind, c.path, c.input, c.name, res.Text, err, c.want)
		}
	}
}

func TestACPAntigravityPlanMode(t *testing.T) {
	for _, c := range []struct {
		role model.AgentRole
		want string
	}{{model.AgentArchitect, "mode=plan"}, {model.AgentBuilder, ""}} {
		res, err := runFake(t, agyHarness(t, "setcalls"), model.AgentRequest{Role: c.role, Prompt: "go"})
		if err != nil || res.Text != c.want {
			t.Fatalf("%s: %q %v, want %q", c.role, res.Text, err, c.want)
		}
	}
	_, err := runFake(t, agyHarness(t, "setcalls", "ACP_FAKE_CODEX=1"), model.AgentRequest{Role: model.AgentArchitect, Prompt: "go"})
	if err == nil || !errors.Is(err, model.ErrPermanent) || !strings.Contains(err.Error(), `"plan"`) {
		t.Fatalf("missing plan mode err = %v", err)
	}
}

func TestACPAntigravityRefusedThenCancelled(t *testing.T) {
	ws := t.TempDir()
	_, err := runFake(t, agyHarness(t, "permission-cancel", "ACP_FAKE_KIND=read", "ACP_FAKE_PATH="+ws+"/a.go"), model.AgentRequest{Role: model.AgentArchitect, WorkspaceDir: ws, Prompt: "go"})
	if err == nil || !errors.Is(err, model.ErrPermanent) || !strings.Contains(err.Error(), "antigravity ended the turn") {
		t.Fatalf("err = %v", err)
	}
}

func TestACPAntigravityAuth(t *testing.T) {
	_, err := runFake(t, agyHarness(t, "auth-new"), model.AgentRequest{Role: model.AgentBuilder, Prompt: "go"})
	if err == nil || !errors.Is(err, model.ErrPermanent) || !strings.Contains(err.Error(), "Antigravity account is not signed in") {
		t.Fatalf("auth err = %v", err)
	}
}
