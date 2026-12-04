package usecase

import (
	"legos-factory/backend/internal/gate"
	"legos-factory/backend/internal/model"
)

// repoShellReadOnly reports whether a repo chat's shell request is on the read-only allowlist.
func repoShellReadOnly(p model.PermissionRequest) bool {
	switch p.Tool {
	case "Bash", "execute":
		return gate.ReadOnlyInput(p.Input["command"])
	}
	return false
}
