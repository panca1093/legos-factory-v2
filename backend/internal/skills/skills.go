// Package skills reads Agent Skills folders (SKILL.md plus files) from folders, git checkouts, plugin marketplaces and a Claude Code install.
package skills

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"legos-factory/backend/internal/kb"
)

const (
	MaxFiles    = 200
	MaxFileSize = 1 << 20
	MaxName     = 64
	MaxDesc     = 1024
	gitTimeout  = 60 * time.Second
)

var nameRe = regexp.MustCompile(`^[a-z0-9-]+$`)

type Skill struct {
	Name, Description, Body, SHA string
	Rel                          string // folder relative to the root it was found under, slash separated
}

// Parse reads a SKILL.md: frontmatter name and description are required.
func Parse(data []byte) (name, description, body string, err error) {
	front, body, err := kb.ParseMarkdown(data)
	if err != nil {
		return "", "", "", fmt.Errorf("SKILL.md frontmatter: %w", err)
	}
	name, _ = front["name"].(string)
	description, _ = front["description"].(string)
	name, description = strings.TrimSpace(name), strings.TrimSpace(description)
	switch {
	case name == "" || len(name) > MaxName || !nameRe.MatchString(name):
		return "", "", "", fmt.Errorf("name must be 1 to %d characters of a-z, 0-9 and -", MaxName)
	case description == "" || len(description) > MaxDesc:
		return "", "", "", fmt.Errorf("description is required, at most %d characters", MaxDesc)
	}
	return name, description, body, nil
}

// Render writes a SKILL.md.
func Render(name, description, body string) []byte {
	front, _ := yaml.Marshal(map[string]string{"name": name, "description": description})
	return []byte("---\n" + string(front) + "---\n\n" + strings.TrimLeft(body, "\n"))
}

// Inspect validates a skill folder and returns its content hash and files. Symlinks that stay inside are ignored.
func Inspect(dir string) (sha string, files []string, err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", nil, err
	}
	defer root.Close()
	sha, files, _, err = inspect(root)
	return
}

func inspect(root *os.Root) (sha string, files []string, manifest []byte, err error) {
	h := sha256.New()
	err = fs.WalkDir(root.FS(), ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if d.Type()&fs.ModeSymlink != 0 {
			base, err := filepath.EvalSymlinks(root.Name())
			if err != nil {
				return err
			}
			target, err := filepath.EvalSymlinks(filepath.Join(base, filepath.FromSlash(rel)))
			if err != nil || !within(base, target) {
				return fmt.Errorf("symlink %s points outside the skill folder", rel)
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("file %s is not regular", rel)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Size() > MaxFileSize {
			return fmt.Errorf("file %s is over %d bytes", rel, MaxFileSize)
		}
		if len(files) >= MaxFiles {
			return fmt.Errorf("more than %d files", MaxFiles)
		}
		data, err := root.ReadFile(filepath.FromSlash(rel))
		if err != nil {
			return err
		}
		files = append(files, rel)
		if rel == "SKILL.md" {
			manifest = data
		}
		fmt.Fprintf(h, "%s\x00%d\x00", rel, len(data))
		h.Write(data)
		return nil
	})
	if err != nil {
		return "", nil, nil, err
	}
	return hex.EncodeToString(h.Sum(nil)), files, manifest, nil
}

func within(root, p string) bool {
	r, err := filepath.Rel(root, p)
	return err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator))
}

func openFolder(root, rel string) (*os.Root, error) {
	base, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer base.Close()
	return base.OpenRoot(filepath.FromSlash(rel))
}

// ReadSkill validates and parses the skill folder at root/rel.
func ReadSkill(root, rel string) (*Skill, error) {
	folder, err := openFolder(root, rel)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", rel, err)
	}
	defer folder.Close()
	sha, _, manifest, err := inspect(folder)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", rel, err)
	}
	if manifest == nil {
		return nil, fmt.Errorf("%s: no regular SKILL.md", rel)
	}
	name, desc, body, err := Parse(manifest)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", rel, err)
	}
	return &Skill{Name: name, Description: desc, Body: body, SHA: sha, Rel: path.Clean(filepath.ToSlash(rel))}, nil
}

// Find lists the skills at root/rel: the folder itself when it has a SKILL.md, else the folders under its skills/ dir, else its child folders.
// Folders that fail validation come back in skipped.
func Find(root, rel string) (found []Skill, skipped []string) {
	dir := filepath.Join(root, filepath.FromSlash(rel))
	if exists(filepath.Join(dir, "SKILL.md")) {
		return one(root, rel, nil, nil)
	}
	if isDir(filepath.Join(dir, "skills")) {
		dir, rel = filepath.Join(dir, "skills"), path.Join(rel, "skills")
	}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if e.Name() == ".git" || !isDir(filepath.Join(dir, e.Name())) {
			continue
		}
		child := path.Join(rel, e.Name())
		if exists(filepath.Join(root, filepath.FromSlash(child), "SKILL.md")) {
			found, skipped = one(root, child, found, skipped)
		}
	}
	return found, skipped
}

func one(root, rel string, found []Skill, skipped []string) ([]Skill, []string) {
	s, err := ReadSkill(root, rel)
	if err != nil {
		return found, append(skipped, err.Error())
	}
	return append(found, *s), skipped
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func isDir(p string) bool { i, err := os.Stat(p); return err == nil && i.IsDir() }

// FindClaudeCode scans a Claude Code config dir (~/.claude): skills/*/SKILL.md and plugins/**/skills/*/SKILL.md. Duplicate names keep the first.
func FindClaudeCode(claudeDir string) (found []Skill, skipped []string) {
	var dirs []string
	if isDir(filepath.Join(claudeDir, "skills")) {
		dirs = append(dirs, "skills")
	}
	_ = filepath.WalkDir(filepath.Join(claudeDir, "plugins"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if d.Name() == ".git" || d.Name() == "node_modules" {
			return filepath.SkipDir
		}
		if d.Name() == "skills" {
			rel, _ := filepath.Rel(claudeDir, p)
			dirs = append(dirs, filepath.ToSlash(rel))
			return filepath.SkipDir
		}
		return nil
	})
	seen := map[string]bool{}
	for _, d := range dirs {
		f, s := Find(claudeDir, d)
		skipped = append(skipped, s...)
		for _, sk := range f {
			if !seen[sk.Name] {
				seen[sk.Name] = true
				found = append(found, sk)
			}
		}
	}
	return found, skipped
}

func CopyDir(root, rel, dst, expectedSHA string) error {
	src, err := openFolder(root, rel)
	if err != nil {
		return err
	}
	defer src.Close()
	sha, files, _, err := inspect(src)
	if err != nil {
		return err
	}
	if sha != expectedSHA {
		return errors.New("skill files changed; sync the source and review the skill again")
	}
	tmp := dst + ".tmp"
	if err := os.RemoveAll(tmp); err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	for _, f := range files {
		if err := copyFile(src, filepath.FromSlash(f), filepath.Join(tmp, filepath.FromSlash(f))); err != nil {
			return err
		}
	}
	sha, _, err = Inspect(tmp)
	if err != nil {
		return err
	}
	if sha != expectedSHA {
		return errors.New("skill files changed; sync the source and review the skill again")
	}
	if err := os.RemoveAll(dst); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func copyFile(root *os.Root, src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := root.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// GitFunc runs one git command.
type GitFunc func(ctx context.Context, args ...string) error

// ExecGit runs the system git with a 60 s timeout and no credential prompts.
func ExecGit(ctx context.Context, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git %s: %v: %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return nil
}

var ownerRepo = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

// GitURL turns owner/repo into a GitHub URL and leaves anything else alone.
func GitURL(ref string) string {
	if ownerRepo.MatchString(ref) && !isDir(ref) {
		return "https://github.com/" + ref + ".git"
	}
	return ref
}

// Clone makes a fresh shallow clone of ref at dest.
func Clone(ctx context.Context, git GitFunc, ref, dest string) error {
	url := GitURL(strings.TrimSpace(ref))
	if url == "" || strings.HasPrefix(url, "-") || strings.HasPrefix(url, "ext::") {
		return errors.New("not a git URL")
	}
	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	return git(ctx, "clone", "--depth", "1", "--quiet", "--", url, dest)
}

// Plugin is one marketplace entry; exactly one of Path (inside the marketplace repo) or URL (another repo) is set.
type Plugin struct {
	Name, Description, Version string
	Path, URL                  string
}

// ReadMarketplace parses root/.claude-plugin/marketplace.json.
func ReadMarketplace(root string) (name string, plugins []Plugin, err error) {
	data, err := os.ReadFile(filepath.Join(root, ".claude-plugin", "marketplace.json"))
	if err != nil {
		return "", nil, errors.New("no .claude-plugin/marketplace.json")
	}
	var mp struct {
		Name    string `json:"name"`
		Plugins []struct {
			Name, Description, Version string
			Source                     json.RawMessage `json:"source"`
		} `json:"plugins"`
	}
	if err := json.Unmarshal(data, &mp); err != nil {
		return "", nil, fmt.Errorf("marketplace.json: %w", err)
	}
	for _, p := range mp.Plugins {
		pl := Plugin{Name: p.Name, Description: p.Description, Version: p.Version}
		var rel string
		var obj struct{ Source, Repo, URL string }
		switch {
		case json.Unmarshal(p.Source, &rel) == nil:
			rel = path.Clean(rel)
			if rel == ".." || strings.HasPrefix(rel, "../") || path.IsAbs(rel) {
				continue
			}
			pl.Path = rel
		case json.Unmarshal(p.Source, &obj) == nil && obj.Source == "github" && obj.Repo != "":
			pl.URL = obj.Repo
		case obj.URL != "":
			pl.URL = obj.URL
		default:
			continue
		}
		if pl.Name != "" {
			plugins = append(plugins, pl)
		}
	}
	return mp.Name, plugins, nil
}

// PluginSkills finds the skills of the plugin folder at root/rel: skills/ plus the paths in .claude-plugin/plugin.json.
// skipped holds the plugin parts that are not skills (commands, agents, hooks) and folders that failed validation.
func PluginSkills(root, rel string) (found []Skill, skipped []string) {
	dir := filepath.Join(root, filepath.FromSlash(rel))
	dirs := []string{"skills"}
	if data, err := os.ReadFile(filepath.Join(dir, ".claude-plugin", "plugin.json")); err == nil {
		var pj struct {
			Skills json.RawMessage `json:"skills"`
		}
		var one string
		var many []string
		if json.Unmarshal(data, &pj) == nil {
			if json.Unmarshal(pj.Skills, &one) == nil {
				many = []string{one}
			} else {
				_ = json.Unmarshal(pj.Skills, &many)
			}
		}
		for _, m := range many {
			if m = path.Clean(m); m != ".." && !strings.HasPrefix(m, "../") && !path.IsAbs(m) && m != "skills" {
				dirs = append(dirs, m)
			}
		}
	}
	seen := map[string]bool{}
	for _, d := range dirs {
		f, s := Find(root, path.Join(rel, d))
		skipped = append(skipped, s...)
		for _, sk := range f {
			if !seen[sk.Rel] {
				seen[sk.Rel] = true
				found = append(found, sk)
			}
		}
	}
	for _, part := range []string{"commands", "agents", "hooks"} {
		if exists(filepath.Join(dir, part)) {
			skipped = append(skipped, part+" are not imported")
		}
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].Rel < found[j].Rel })
	return found, skipped
}
