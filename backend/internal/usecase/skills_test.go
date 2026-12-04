package usecase

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"legos-factory/backend/internal/kb"
	"legos-factory/backend/internal/model"
	"legos-factory/backend/internal/store"
)

func skillMD(name, desc, body string) string {
	return "---\nname: " + name + "\ndescription: " + desc + "\n---\n\n" + body + "\n"
}

func putFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func gitCommit(t *testing.T, repo string) {
	t.Helper()
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "c"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
}

type skillRig struct {
	sk   *Skills
	ps   *Personas
	u    *model.User
	home string
}

func newSkillRig(t *testing.T) *skillRig {
	t.Helper()
	r, ps := personaRig(t)
	db := r.chat.Store.(*store.ChatRepo).DB
	home := t.TempDir()
	sk := &Skills{Store: &store.SkillRepo{DB: db}, Personas: &store.PersonaRepo{DB: db}, DataDir: t.TempDir(), CacheDir: t.TempDir(), Home: home}
	ps.SkillNames = sk
	return &skillRig{sk: sk, ps: ps, u: r.ana, home: home}
}

func (r *skillRig) add(t *testing.T, kind, ref string) *SourceResult {
	t.Helper()
	res, err := r.sk.AddSource(context.Background(), r.u, kind, ref)
	if err != nil {
		t.Fatalf("add %s %s: %v", kind, ref, err)
	}
	return res
}

func (r *skillRig) install(t *testing.T, id string) {
	t.Helper()
	if err := r.sk.Install(context.Background(), id, ""); err != nil {
		t.Fatal(err)
	}
}

func findSkill(res *SourceResult, name string) SkillView {
	for _, s := range res.Skills {
		if s.Name == name {
			return s
		}
	}
	return SkillView{}
}

func TestSkillsFolderImportInstallUninstall(t *testing.T) {
	ctx := context.Background()
	r := newSkillRig(t)
	dir := t.TempDir()
	putFile(t, filepath.Join(dir, "skills", "review", "SKILL.md"), skillMD("review", "Reviews code", "Be strict."))
	putFile(t, filepath.Join(dir, "skills", "review", "ref", "a.md"), "A")
	putFile(t, filepath.Join(dir, "skills", "bad", "SKILL.md"), "no frontmatter")

	res := r.add(t, model.SkillFolder, dir)
	v := findSkill(res, "review")
	if len(res.Skills) != 1 || v.Installed || res.Source.Kind != "folder" || len(res.Skipped) != 1 {
		t.Fatalf("import lists but does not install: %+v", res)
	}
	if _, err := r.sk.AddSource(ctx, r.u, model.SkillFolder, dir); !errors.Is(err, ErrInvalid) {
		t.Fatalf("duplicate source: %v", err)
	}
	r.install(t, v.ID)
	if b, err := os.ReadFile(filepath.Join(r.sk.DataDir, "skills", v.ID, "ref", "a.md")); err != nil || string(b) != "A" {
		t.Fatalf("copy: %v", err)
	}
	if bad, _ := r.sk.Unknown(ctx, []string{"review", "nope"}); len(bad) != 1 || bad[0] != "nope" {
		t.Fatalf("unknown: %v", bad)
	}
	if err := r.sk.Uninstall(ctx, v.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(r.sk.DataDir, "skills", v.ID)); err == nil {
		t.Fatal("copy kept after uninstall")
	}
	if got, _ := r.sk.Get(ctx, r.u, v.ID); got.Installed {
		t.Fatal("still installed")
	}
	if _, err := AddSourceErr(r, model.SkillFolder, t.TempDir()); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty folder: %v", err)
	}
	if err := r.sk.DeleteSource(ctx, res.Source.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := r.sk.List(ctx, r.u); len(list) != 0 {
		t.Fatalf("source delete keeps skills: %+v", list)
	}
}

func AddSourceErr(r *skillRig, kind, ref string) (*SourceResult, error) {
	return r.sk.AddSource(context.Background(), r.u, kind, ref)
}

func TestSkillsNameDedupe(t *testing.T) {
	r := newSkillRig(t)
	a, b := t.TempDir(), t.TempDir()
	putFile(t, filepath.Join(a, "SKILL.md"), skillMD("same", "first", "A"))
	putFile(t, filepath.Join(b, "SKILL.md"), skillMD("same", "second", "B"))
	va, vb := findSkill(r.add(t, model.SkillFolder, a), "same"), findSkill(r.add(t, model.SkillFolder, b), "same")
	r.install(t, va.ID)
	r.install(t, vb.ID)
	list, _ := r.sk.List(context.Background(), r.u)
	names := map[string]string{}
	for _, s := range list {
		names[s.ID] = s.Name
	}
	if names[va.ID] != "same" || names[vb.ID] != "same-2" {
		t.Fatalf("names: %v", names)
	}
}

func TestSkillsSyncUpdatesAndOrphans(t *testing.T) {
	ctx := context.Background()
	r := newSkillRig(t)
	dir := t.TempDir()
	putFile(t, filepath.Join(dir, "skills", "keep", "SKILL.md"), skillMD("keep", "v1", "one"))
	putFile(t, filepath.Join(dir, "skills", "gone", "SKILL.md"), skillMD("gone", "d", "x"))
	putFile(t, filepath.Join(dir, "skills", "unused", "SKILL.md"), skillMD("unused", "d", "x"))
	res := r.add(t, model.SkillFolder, dir)
	keep, gone := findSkill(res, "keep"), findSkill(res, "gone")
	r.install(t, keep.ID)
	r.install(t, gone.ID)

	putFile(t, filepath.Join(dir, "skills", "keep", "SKILL.md"), skillMD("keep", "v2", "two"))
	putFile(t, filepath.Join(dir, "skills", "fresh", "SKILL.md"), skillMD("fresh", "d", "x"))
	os.RemoveAll(filepath.Join(dir, "skills", "gone"))
	os.RemoveAll(filepath.Join(dir, "skills", "unused"))
	res, err := r.sk.Sync(ctx, r.u, res.Source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if v := findSkill(res, "keep"); v.Description != "v2" || !v.Installed {
		t.Fatalf("changed skill: %+v", v)
	}
	if b, _ := os.ReadFile(filepath.Join(r.sk.DataDir, "skills", keep.ID, "SKILL.md")); !strings.Contains(string(b), "two") {
		t.Fatal("installed copy not refreshed")
	}
	if v := findSkill(res, "gone"); !v.Orphaned || !v.Installed {
		t.Fatalf("dropped but installed must stay, orphaned: %+v", v)
	}
	if findSkill(res, "unused").ID != "" || findSkill(res, "fresh").ID == "" || findSkill(res, "fresh").Installed {
		t.Fatalf("dropped uninstalled goes, new arrives uninstalled: %+v", res.Skills)
	}
	if err := r.sk.Uninstall(ctx, gone.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.sk.Get(ctx, r.u, gone.ID); !errors.Is(err, model.ErrSkillNotFound) {
		t.Fatalf("orphan uninstall removes the row: %v", err)
	}
}

func TestSkillsGitImportAndSyncError(t *testing.T) {
	ctx := context.Background()
	r := newSkillRig(t)
	repo := t.TempDir()
	putFile(t, filepath.Join(repo, "skills", "g", "SKILL.md"), skillMD("g", "from git", "x"))
	gitCommit(t, repo)
	res := r.add(t, model.SkillGit, repo)
	v := findSkill(res, "g")
	if v.ID == "" || res.Source.Kind != "git" {
		t.Fatalf("git import: %+v", res)
	}
	r.install(t, v.ID)
	if err := os.RemoveAll(repo); err != nil {
		t.Fatal(err)
	}
	if _, err := r.sk.Sync(ctx, r.u, res.Source.ID); err == nil {
		t.Fatal("sync of a vanished repo should fail")
	}
	srcs, _ := r.sk.Sources(ctx)
	if srcs[0].LastError == "" || srcs[0].InstalledCount != 1 {
		t.Fatalf("error is recorded, skills stay: %+v", srcs[0])
	}
	if _, err := r.sk.AddSource(ctx, r.u, model.SkillGit, "--upload-pack=x"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("option-like url: %v", err)
	}
	if list, _ := r.sk.Sources(ctx); len(list) != 1 {
		t.Fatalf("failed add leaves no source: %+v", list)
	}
}

func TestSkillsInstallRequiresReviewedRevision(t *testing.T) {
	ctx := context.Background()
	r := newSkillRig(t)
	dir := filepath.Join(r.home, ".claude", "skills", "review")
	file := filepath.Join(dir, "SKILL.md")
	putFile(t, file, skillMD("review", "Catalog version", "Original wording"))
	res := r.add(t, model.SkillClaudeCode, "")
	preview := findSkill(res, "review")

	putFile(t, file, skillMD("review", "New version", "Updated wording"))
	if err := r.sk.Install(ctx, preview.ID, preview.Revision); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unreviewed source change should block installation: %v", err)
	}
	updated, err := r.sk.Sync(ctx, r.u, res.Source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.sk.Install(ctx, preview.ID, preview.Revision); !errors.Is(err, ErrInvalid) {
		t.Fatalf("stale preview should block installation after sync: %v", err)
	}
	if err := r.sk.Install(ctx, preview.ID, findSkill(updated, "review").Revision); err != nil {
		t.Fatal(err)
	}
}

func TestSkillsMarketplaceImportInstallPlugin(t *testing.T) {
	ctx := context.Background()
	r := newSkillRig(t)
	extra := t.TempDir()
	putFile(t, filepath.Join(extra, "skills", "remote", "SKILL.md"), skillMD("remote", "from another repo", "x"))
	gitCommit(t, extra)

	mp := t.TempDir()
	putFile(t, filepath.Join(mp, ".claude-plugin", "marketplace.json"), `{"name":"acme","owner":{"name":"o"},"plugins":[
		{"name":"alpha","source":"./plugins/alpha","description":"Alpha tools","version":"1.2.0"},
		{"name":"beta","source":{"source":"url","url":"`+extra+`"},"description":"Beta"}]}`)
	putFile(t, filepath.Join(mp, "plugins", "alpha", "skills", "one", "SKILL.md"), skillMD("one", "first", "x"))
	putFile(t, filepath.Join(mp, "plugins", "alpha", "skills", "two", "SKILL.md"), skillMD("two", "second", "x"))
	putFile(t, filepath.Join(mp, "plugins", "alpha", "commands", "c.md"), "cmd")
	gitCommit(t, mp)

	res := r.add(t, model.SkillMarketplace, mp)
	if res.Source.Name != "acme" || len(res.Plugins) != 2 || len(res.Skills) != 3 {
		t.Fatalf("marketplace: %+v", res)
	}
	alpha := res.Plugins[0]
	if alpha.Name != "alpha" || alpha.Version != "1.2.0" || len(alpha.Skills) != 2 || alpha.Installed || len(alpha.Skipped) != 1 {
		t.Fatalf("alpha: %+v", alpha)
	}
	for _, s := range res.Skills {
		if s.Installed {
			t.Fatal("import must not install")
		}
	}
	one, two := findSkill(res, "one"), findSkill(res, "two")
	if _, err := r.sk.InstallPlugin(ctx, r.u, res.Source.ID, "alpha", map[string]string{one.ID: one.Revision}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("incomplete plugin preview should block installation: %v", err)
	}
	checked, err := r.sk.Get(ctx, r.u, one.ID)
	if err != nil || checked.Installed {
		t.Fatalf("plugin precondition should be checked before installing any skill: %v %v", checked, err)
	}
	res, err = r.sk.InstallPlugin(ctx, r.u, res.Source.ID, "alpha", map[string]string{one.ID: one.Revision, two.ID: two.Revision})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Plugins[0].Installed || res.Plugins[1].Installed || !findSkill(res, "one").Installed || findSkill(res, "remote").Installed || findSkill(res, "one").Plugin != "alpha" {
		t.Fatalf("install plugin: %+v", res)
	}
	if _, err := r.sk.InstallPlugin(ctx, r.u, res.Source.ID, "nope", nil); !errors.Is(err, model.ErrSkillNotFound) {
		t.Fatalf("unknown plugin: %v", err)
	}
	if _, err := r.sk.InstallPlugin(ctx, r.u, res.Source.ID, "beta", nil); err != nil {
		t.Fatalf("external-source plugin: %v", err)
	}
}

func TestSkillsClaudeCodeScanFakeHome(t *testing.T) {
	r := newSkillRig(t)
	putFile(t, filepath.Join(r.home, ".claude", "skills", "mine", "SKILL.md"), skillMD("mine", "own", "x"))
	putFile(t, filepath.Join(r.home, ".claude", "plugins", "cache", "p", "skills", "theirs", "SKILL.md"), skillMD("theirs", "plugin", "x"))
	res := r.add(t, model.SkillClaudeCode, "")
	if len(res.Skills) != 2 || res.Source.Name != "Claude Code" || findSkill(res, "mine").Installed {
		t.Fatalf("scan: %+v", res)
	}
	r.install(t, findSkill(res, "theirs").ID)
}

func TestSkillsBuiltinSeededOnce(t *testing.T) {
	ctx := context.Background()
	r := newSkillRig(t)
	if err := r.sk.SeedBuiltin(ctx); err != nil {
		t.Fatal(err)
	}
	list, _ := r.sk.List(ctx, r.u)
	files, _ := kb.DefaultPlaybooks()
	if len(list) != len(files) || len(list) == 0 {
		t.Fatalf("one skill per playbook: %d vs %d", len(list), len(files))
	}
	names := map[string]SkillView{}
	for _, s := range list {
		if !s.Installed || s.SourceKind != "builtin" {
			t.Fatalf("builtin must be installed: %+v", s)
		}
		names[s.Name] = s
	}
	if _, ok := names["inspector-security"]; !ok {
		t.Fatalf("names: %v", names)
	}
	if _, ok := names["all-how-we-work"]; !ok {
		t.Fatalf("names: %v", names)
	}
	if err := r.sk.Uninstall(ctx, names["inspector-security"].ID); err != nil {
		t.Fatal(err)
	}
	if err := r.sk.SeedBuiltin(ctx); err != nil {
		t.Fatal(err)
	}
	if again, _ := r.sk.List(ctx, r.u); len(again) != len(list) || again[0].ID != list[0].ID {
		t.Fatal("seeding twice must not duplicate")
	}
	if got, _ := r.sk.Get(ctx, r.u, names["inspector-security"].ID); got.Installed {
		t.Fatal("a user's uninstall must survive a restart")
	}
	if err := r.sk.DeleteSource(ctx, "builtin"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("builtin source delete: %v", err)
	}
	r.install(t, names["inspector-security"].ID)
	if b, err := os.ReadFile(filepath.Join(r.sk.DataDir, "skills", names["inspector-security"].ID, "SKILL.md")); err != nil || !strings.HasPrefix(string(b), "---\n") {
		t.Fatalf("reinstall writes SKILL.md: %v", err)
	}
}

func TestPersonaSkillNamesValidated(t *testing.T) {
	ctx := context.Background()
	r := newSkillRig(t)
	dir := t.TempDir()
	putFile(t, filepath.Join(dir, "SKILL.md"), skillMD("known", "d", "x"))
	r.install(t, findSkill(r.add(t, model.SkillFolder, dir), "known").ID)

	in := PersonaInput{Name: "Kai", Color: "brand", Soul: "s", Harness: "claude", Permission: "ask", Skills: []string{"nope"}}
	if _, err := r.ps.Create(ctx, r.u, in); !errors.Is(err, ErrInvalid) {
		t.Fatalf("create with unknown: %v", err)
	}
	in.Skills = []string{"known"}
	p, err := r.ps.Create(ctx, r.u, in)
	if err != nil {
		t.Fatal(err)
	}
	bad := []string{"known", "ghost"}
	if _, err := r.ps.Update(ctx, r.u, p.ID, PersonaPatch{Skills: &bad}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("update with unknown: %v", err)
	}
	if v, _ := r.sk.List(ctx, r.u); len(v[0].UsedBy) != 1 || v[0].UsedBy[0] != "Kai" {
		t.Fatalf("used_by: %+v", v)
	}
}

func skilledPersona(t *testing.T, r *skillRig, skillNames ...string) *model.Persona {
	t.Helper()
	return mkPersona(t, r.ps, r.u, PersonaInput{Name: "Kai", Color: "brand", Soul: "s", Permission: "ask", Skills: skillNames})
}

func TestSkillsReadAndPathEscape(t *testing.T) {
	ctx := context.Background()
	r := newSkillRig(t)
	dir := t.TempDir()
	putFile(t, filepath.Join(dir, "SKILL.md"), skillMD("doc", "d", "Body text."))
	putFile(t, filepath.Join(dir, "ref", "a.md"), "reference A")
	r.install(t, findSkill(r.add(t, model.SkillFolder, dir), "doc").ID)
	putFile(t, filepath.Join(r.sk.DataDir, "skills", "secret.txt"), "top secret")
	p := skilledPersona(t, r, "doc")

	infos, err := r.sk.ForPersona(ctx, p.ID)
	if err != nil || len(infos) != 1 || infos[0] != (SkillInfo{Name: "doc", Description: "d"}) {
		t.Fatalf("for persona: %+v %v", infos, err)
	}
	if body, err := r.sk.Read(ctx, p.ID, "doc"); err != nil || strings.TrimSpace(body) != "Body text." {
		t.Fatalf("read: %q %v", body, err)
	}
	if got, err := r.sk.ReadFile(ctx, p.ID, "doc", "ref/a.md"); err != nil || got != "reference A" {
		t.Fatalf("read file: %q %v", got, err)
	}
	for _, escape := range []string{"../secret.txt", "ref/../../secret.txt", "/etc/passwd", "..", "."} {
		if got, err := r.sk.ReadFile(ctx, p.ID, "doc", escape); err == nil || strings.Contains(got, "secret") {
			t.Errorf("%q: escape allowed: %q %v", escape, got, err)
		}
	}
	if _, err := r.sk.Read(ctx, p.ID, "other"); !errors.Is(err, model.ErrSkillNotFound) {
		t.Fatalf("skill the agent lacks: %v", err)
	}
}

func TestSkillsPromptHubAndInline(t *testing.T) {
	ctx := context.Background()
	r := newSkillRig(t)
	dir := t.TempDir()
	putFile(t, filepath.Join(dir, "skills", "a", "SKILL.md"), skillMD("a", "does a", "Alpha body."))
	putFile(t, filepath.Join(dir, "skills", "b", "SKILL.md"), skillMD("b", "does b", "Beta body."))
	for _, v := range r.add(t, model.SkillFolder, dir).Skills {
		r.install(t, v.ID)
	}
	p := skilledPersona(t, r, "b", "a")

	hub := r.sk.SkillsPrompt(ctx, *p, true)
	want := "Skills you can use (read the full instructions with the skills__read tool before using one):\n- b: does b\n- a: does a"
	if hub != want {
		t.Fatalf("hub prompt:\n%s", hub)
	}
	inline := r.sk.SkillsPrompt(ctx, *p, false)
	if !strings.Contains(inline, "## b\ndoes b\n\nBeta body.") || !strings.Contains(inline, "Alpha body.") || strings.Contains(inline, "skills__read") {
		t.Fatalf("inline prompt:\n%s", inline)
	}
	if r.sk.SkillsPrompt(ctx, model.Persona{Skills: []string{"ghost"}}, true) != "" || r.sk.SkillsPrompt(ctx, model.Persona{}, false) != "" {
		t.Fatal("no installed skills means no block")
	}
}

func TestSkillsPromptTruncation(t *testing.T) {
	ctx := context.Background()
	r := newSkillRig(t)
	dir := t.TempDir()
	big := strings.Repeat("x", skillBodyCap+500)
	names := []string{"s1", "s2", "s3", "s4", "s5"}
	for _, n := range names {
		putFile(t, filepath.Join(dir, "skills", n, "SKILL.md"), skillMD(n, "d", big))
	}
	for _, v := range r.add(t, model.SkillFolder, dir).Skills {
		r.install(t, v.ID)
	}
	p := skilledPersona(t, r, names...)
	out := r.sk.SkillsPrompt(ctx, *p, false)
	if !strings.Contains(out, "[Skill s1 was cut at 8 KB.]") || strings.Contains(out, big) {
		t.Fatal("per-skill cap missing")
	}
	if !strings.Contains(out, "[Skill s5 left out") {
		t.Fatalf("total cap note missing (len %d)", len(out))
	}
	if len(out) > skillsTotalCap+2048 {
		t.Fatalf("prompt is %d bytes", len(out))
	}
}
