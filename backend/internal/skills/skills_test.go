package skills

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func md(name, desc string) string {
	return "---\nname: " + name + "\ndescription: " + desc + "\n---\n\nDo " + name + ".\n"
}

func TestParseRules(t *testing.T) {
	if n, d, b, err := Parse([]byte(md("code-review", "Reviews code"))); err != nil || n != "code-review" || d != "Reviews code" || !strings.Contains(b, "Do code-review") {
		t.Fatalf("valid: %q %q %q %v", n, d, b, err)
	}
	long := strings.Repeat("a", 65)
	for name, in := range map[string]string{
		"no frontmatter": "just text",
		"no name":        "---\ndescription: x\n---\nb",
		"upper case":     md("Bad", "x"),
		"underscore":     md("a_b", "x"),
		"long name":      md(long, "x"),
		"no description": "---\nname: ok\n---\nb",
		"long desc":      md("ok", strings.Repeat("d", 1025)),
	} {
		if _, _, _, err := Parse([]byte(in)); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}

func TestInspectRefusals(t *testing.T) {
	dir := t.TempDir()
	skill := filepath.Join(dir, "s")
	write(t, filepath.Join(skill, "SKILL.md"), md("s", "d"))
	if _, files, err := Inspect(skill); err != nil || len(files) != 1 {
		t.Fatalf("ok: %v %v", files, err)
	}

	outside := filepath.Join(dir, "secret.txt")
	write(t, outside, "x")
	if err := os.Symlink(outside, filepath.Join(skill, "link")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Inspect(skill); err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("symlink out: %v", err)
	}
	os.Remove(filepath.Join(skill, "link"))

	if err := os.Symlink(filepath.Join(skill, "SKILL.md"), filepath.Join(skill, "inside")); err != nil {
		t.Fatal(err)
	}
	if _, files, err := Inspect(skill); err != nil || len(files) != 1 {
		t.Fatalf("inside symlink is ignored: %v %v", files, err)
	}
	os.Remove(filepath.Join(skill, "inside"))

	write(t, filepath.Join(skill, "big.bin"), strings.Repeat("x", MaxFileSize+1))
	if _, _, err := Inspect(skill); err == nil {
		t.Fatal("big file accepted")
	}
	os.Remove(filepath.Join(skill, "big.bin"))

	for i := 0; i <= MaxFiles; i++ {
		write(t, filepath.Join(skill, "f", string(rune('a'+i%26)), strings.Repeat("n", i/26+1)), "x")
	}
	if _, _, err := Inspect(skill); err == nil || !strings.Contains(err.Error(), "files") {
		t.Fatalf("too many files: %v", err)
	}
}

func TestReadSkillRequiresAFolderInsideTheSource(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "source")
	write(t, filepath.Join(root, "valid", "SKILL.md"), md("valid", "d"))
	write(t, filepath.Join(dir, "outside", "SKILL.md"), md("outside", "d"))
	if _, err := ReadSkill(root, "valid"); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSkill(root, "../outside"); err == nil {
		t.Fatal("skill discovery accepted a folder outside the source")
	}
}

func TestFindShapes(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "one", "SKILL.md"), md("one", "d"))
	if f, _ := Find(root, "one"); len(f) != 1 || f[0].Name != "one" || f[0].Rel != "one" {
		t.Fatalf("single: %+v", f)
	}
	write(t, filepath.Join(root, "multi", "skills", "a", "SKILL.md"), md("a", "d"))
	write(t, filepath.Join(root, "multi", "skills", "b", "SKILL.md"), md("b", "d"))
	write(t, filepath.Join(root, "multi", "skills", "bad", "SKILL.md"), "nope")
	f, skipped := Find(root, "multi")
	if len(f) != 2 || len(skipped) != 1 || f[0].Rel != "multi/skills/a" {
		t.Fatalf("skills dir: %+v %v", f, skipped)
	}
}

func TestCopyDirReplacesAndSkipsGit(t *testing.T) {
	src, dst := t.TempDir(), filepath.Join(t.TempDir(), "out")
	write(t, filepath.Join(src, "SKILL.md"), md("s", "d"))
	write(t, filepath.Join(src, "ref", "a.md"), "A")
	write(t, filepath.Join(src, ".git", "HEAD"), "x")
	write(t, filepath.Join(dst, "stale"), "old")
	sha, _, err := Inspect(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := CopyDir(src, ".", dst, sha); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dst, "stale")); err == nil {
		t.Fatal("stale file kept")
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "ref", "a.md")); string(b) != "A" {
		t.Fatal("nested file missing")
	}
	if _, err := os.Stat(filepath.Join(dst, ".git")); err == nil {
		t.Fatal(".git copied")
	}
}

func TestMarketplaceAndPlugins(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ".claude-plugin", "marketplace.json"), `{"name":"acme","owner":{"name":"o"},"plugins":[
		{"name":"alpha","source":"./plugins/alpha","description":"A","version":"1.0.0"},
		{"name":"beta","source":{"source":"github","repo":"o/beta"}},
		{"name":"gamma","source":{"source":"url","url":"https://example.com/g.git"}},
		{"name":"evil","source":"../outside"}]}`)
	name, plugins, err := ReadMarketplace(root)
	if err != nil || name != "acme" || len(plugins) != 3 {
		t.Fatalf("marketplace: %q %+v %v", name, plugins, err)
	}
	if plugins[0].Path != "plugins/alpha" || plugins[0].Version != "1.0.0" || plugins[1].URL != "o/beta" || plugins[2].URL != "https://example.com/g.git" {
		t.Fatalf("sources: %+v", plugins)
	}

	write(t, filepath.Join(root, "plugins", "alpha", "skills", "x", "SKILL.md"), md("x", "d"))
	write(t, filepath.Join(root, "plugins", "alpha", "extra", "y", "SKILL.md"), md("y", "d"))
	write(t, filepath.Join(root, "plugins", "alpha", ".claude-plugin", "plugin.json"), `{"skills":["./extra"]}`)
	write(t, filepath.Join(root, "plugins", "alpha", "commands", "c.md"), "cmd")
	found, skipped := PluginSkills(root, "plugins/alpha")
	if len(found) != 2 || found[0].Name != "y" && found[1].Name != "y" || len(skipped) != 1 || !strings.HasPrefix(skipped[0], "commands") {
		t.Fatalf("plugin skills: %+v %v", found, skipped)
	}

	if _, _, err := ReadMarketplace(t.TempDir()); err == nil {
		t.Fatal("missing marketplace.json accepted")
	}
}

func TestFindClaudeCodeFakeHome(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".claude")
	write(t, filepath.Join(dir, "skills", "mine", "SKILL.md"), md("mine", "d"))
	write(t, filepath.Join(dir, "plugins", "cache", "p", "1.0", "skills", "theirs", "SKILL.md"), md("theirs", "d"))
	write(t, filepath.Join(dir, "plugins", "cache", "p", "0.9", "skills", "theirs", "SKILL.md"), md("theirs", "older"))
	found, _ := FindClaudeCode(dir)
	names := map[string]int{}
	for _, f := range found {
		names[f.Name]++
	}
	if names["mine"] != 1 || names["theirs"] != 1 || len(found) != 2 {
		t.Fatalf("found: %+v", found)
	}
}

func TestCloneLocalRepoAndGuards(t *testing.T) {
	repo := t.TempDir()
	write(t, filepath.Join(repo, "SKILL.md"), md("g", "d"))
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "init"}} {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	dest := filepath.Join(t.TempDir(), "cache", "src")
	if err := Clone(context.Background(), ExecGit, repo, dest); err != nil {
		t.Fatal(err)
	}
	if f, _ := Find(dest, "."); len(f) != 1 || f[0].Name != "g" {
		t.Fatalf("clone content: %+v", f)
	}
	for _, bad := range []string{"", "--upload-pack=x", "ext::sh -c x"} {
		if err := Clone(context.Background(), func(context.Context, ...string) error { t.Fatal("git ran"); return nil }, bad, dest); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if GitURL("owner/repo") != "https://github.com/owner/repo.git" || GitURL("/tmp/x") != "/tmp/x" {
		t.Fatal("GitURL")
	}
}
