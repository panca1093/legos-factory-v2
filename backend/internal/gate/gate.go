package gate

import (
	"slices"
	"strings"
	"unicode"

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

var (
	repoWrite     = []string{"edit", "write", "multiedit", "notebookedit", "patch", "apply_patch", "delete", "move"}
	repoShell     = []string{"bash", "shell", "execute"}
	repoRead      = []string{"read", "grep", "glob", "ls", "list", "search", "think", "todowrite", "todoread"}
	repoOutside   = []string{"webfetch", "websearch", "fetch"}
	mcpReadVerbs  = []string{"get", "list", "read", "search", "fetch", "view", "describe", "show"}
	mcpWriteVerbs = []string{"create", "update", "delete", "archive", "set", "add", "remove", "write", "send", "post", "put", "patch", "run", "exec", "execute", "query", "move", "merge", "close", "assign"}
)

// Classify: an unknown tool of the agent's own is treated as a shell command, so it is never silently allowed.
func Classify(server, tool string, input map[string]any) Class {
	t := strings.ToLower(tool)
	if server != model.RepoToolServer {
		words := verbWords(tool[strings.LastIndex(tool, "__")+1:])
		if len(words) > 0 && slices.Contains(mcpReadVerbs, words[0]) && !slices.ContainsFunc(words, func(w string) bool { return slices.Contains(mcpWriteVerbs, w) }) {
			return ClassOutsideRead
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
		if ReadOnlyInput(input["command"]) {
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

// verbWords splits a tool name into lowercase words at _, - and camelCase boundaries.
func verbWords(name string) []string {
	var words []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			words = append(words, strings.ToLower(string(cur)))
			cur = nil
		}
	}
	for _, r := range name {
		switch {
		case r == '_' || r == '-' || r == ' ' || r == '.':
			flush()
		case unicode.IsUpper(r):
			flush()
			cur = append(cur, r)
		default:
			cur = append(cur, r)
		}
	}
	flush()
	return words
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
