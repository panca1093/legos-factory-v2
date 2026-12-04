package usecase

import (
	"testing"

	"legos-factory/backend/internal/model"
)

func TestRepoShellReadOnlyReadsStringAndArgv(t *testing.T) {
	req := func(tool string, command any) model.PermissionRequest {
		return model.PermissionRequest{Server: model.RepoToolServer, Tool: tool, Input: map[string]any{"command": command}}
	}
	cases := []struct {
		p    model.PermissionRequest
		want bool
	}{
		{req("Bash", "git status"), true},
		{req("Bash", "git status; rm x"), false},
		{req("execute", []any{"git", "status"}), true},
		{req("execute", []any{"bash", "-lc", "git status"}), false},
		{req("execute", []any{"git", 1}), false},
		{req("Edit", "git status"), false},
		{model.PermissionRequest{Server: model.RepoToolServer, Tool: "Bash"}, false},
	}
	for _, c := range cases {
		if got := repoShellReadOnly(c.p); got != c.want {
			t.Errorf("%+v = %v, want %v", c.p, got, c.want)
		}
	}
}
