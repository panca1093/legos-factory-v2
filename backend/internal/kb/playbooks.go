package kb

import (
	"io/fs"
	"strings"
)

// DefaultPlaybook is one shipped playbook: Path is relative to the bundle, e.g. playbooks/inspector/security.md.
type DefaultPlaybook struct {
	Path string
	Data []byte
}

func DefaultPlaybooks() ([]DefaultPlaybook, error) {
	var out []DefaultPlaybook
	err := fs.WalkDir(defaultsFS, "defaults/playbooks", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".md") {
			return err
		}
		data, err := defaultsFS.ReadFile(p)
		out = append(out, DefaultPlaybook{Path: strings.TrimPrefix(p, "defaults/"), Data: data})
		return err
	})
	return out, err
}

// ParseMarkdown splits YAML frontmatter from the body.
func ParseMarkdown(data []byte) (map[string]any, string, error) { return parseMarkdown(data) }
