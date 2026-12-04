package gate

import (
	"slices"
	"strings"

	"legos-factory/backend/internal/model"
)

type Level string
type Class string
type Decision string

const (
	LevelFull  Level = "full"
	LevelEdits Level = "edits"
	LevelAsk   Level = "ask"

	ClassRead          Class = "read"
	ClassShellReadonly Class = "shell_readonly"
	ClassOutsideRead   Class = "outside_read"
	ClassWrite         Class = "write"
	ClassShell         Class = "shell"
	ClassOutsideWrite  Class = "outside_write"
	ClassMemoryWrite   Class = "memory_write"

	Allow Decision = "allow"
	Hold  Decision = "hold"
)

var ReadOnlyShell = []string{"ls", "cat", "head", "tail", "wc", "grep", "rg", "find", "pwd", "echo", "which", "tree", "stat", "du", "diff", "git status", "git diff", "git log", "git show", "git branch", "go test", "go vet"}

var (
	repoWrite   = []string{"edit", "write", "multiedit", "notebookedit", "patch", "apply_patch", "delete", "move"}
	repoShell   = []string{"bash", "shell", "execute"}
	repoRead    = []string{"read", "grep", "glob", "ls", "list", "search", "think", "todowrite", "todoread"}
	repoOutside = []string{"webfetch", "websearch", "fetch"}
	mcpReadOps  = []string{"get", "list", "read", "search", "fetch", "view", "query"}
)

// Classify: an unknown tool of the agent's own is treated as a shell command, so it is never silently allowed.
func Classify(server, tool string, input map[string]any) Class {
	t := strings.ToLower(tool)
	if server != model.RepoToolServer {
		if i := strings.LastIndex(t, "__"); i >= 0 {
			t = t[i+2:]
		}
		for _, p := range mcpReadOps {
			if strings.HasPrefix(t, p) {
				return ClassOutsideRead
			}
		}
		return ClassOutsideWrite
	}
	switch {
	case slices.Contains(repoWrite, t):
		return ClassWrite
	case slices.Contains(repoRead, t):
		return ClassRead
	case slices.Contains(repoOutside, t):
		return ClassOutsideRead
	case slices.Contains(repoShell, t):
		if readOnlyCommand(commandWords(input["command"])) {
			return ClassShellReadonly
		}
	}
	return ClassShell
}

// commandWords returns nil for anything that is not one plain command: chaining, pipes, redirection or substitution.
func commandWords(v any) []string {
	switch c := v.(type) {
	case string:
		if strings.ContainsAny(c, ";&|<>$`\n\r(){}\\") {
			return nil
		}
		return strings.Fields(c)
	case []any:
		out := make([]string, len(c))
		for i, a := range c {
			s, ok := a.(string)
			if !ok {
				return nil
			}
			out[i] = s
		}
		return out
	}
	return nil
}

func readOnlyCommand(w []string) bool {
	if len(w) == 0 {
		return false
	}
	key := w[0]
	if (key == "git" || key == "go") && len(w) > 1 {
		key += " " + w[1]
	}
	if !slices.Contains(ReadOnlyShell, key) {
		return false
	}
	for _, a := range w[1:] {
		switch {
		case key == "find" && slices.Contains([]string{"-exec", "-execdir", "-ok", "-okdir", "-delete", "-fprint"}, a):
			return false
		case key == "git branch" && slices.Contains([]string{"-d", "-D", "-m", "-M", "-c", "-C", "--delete", "--move", "--copy"}, a):
			return false
		case strings.HasPrefix(key, "git ") && strings.HasPrefix(a, "--output"):
			return false
		}
	}
	return true
}

type Turn struct {
	Tainted bool
	Sources []string
}

func (t *Turn) Observe(c Class, source string) {
	if c != ClassOutsideRead {
		return
	}
	t.Tainted = true
	if source != "" && !slices.Contains(t.Sources, source) {
		t.Sources = append(t.Sources, source)
	}
}

func IsChange(c Class) bool {
	switch c {
	case ClassWrite, ClassShell, ClassOutsideWrite, ClassMemoryWrite:
		return true
	}
	return false
}

func Decide(l Level, c Class, t Turn) (Decision, string) {
	if !IsChange(c) {
		return Allow, ""
	}
	if t.Tainted {
		return Hold, "outside content"
	}
	switch l {
	case LevelFull:
		return Allow, ""
	case LevelEdits:
		if c == ClassWrite {
			return Allow, ""
		}
		return Hold, "accept edits allows file edits only"
	}
	return Hold, "ask approval"
}

// Action renders the exact action shown on an approval card.
func Action(server, tool string, input map[string]any) string {
	if server != model.RepoToolServer {
		return server + ": " + tool
	}
	switch c := Classify(server, tool, input); c {
	case ClassShell, ClassShellReadonly:
		if cmd := commandText(input["command"]); cmd != "" {
			return "Run: " + cmd
		}
		return "Run a command"
	case ClassWrite:
		verb := "Edit"
		if t := strings.ToLower(tool); t == "delete" || t == "move" {
			verb = strings.ToUpper(t[:1]) + t[1:]
		}
		for _, k := range []string{"file_path", "path", "filePath", "notebook_path"} {
			if p, _ := input[k].(string); p != "" {
				return verb + " " + p
			}
		}
		return verb
	}
	return tool
}

func commandText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return strings.Join(commandWords(v), " ")
}
