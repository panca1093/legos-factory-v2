package usecase

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"legos-factory/backend/internal/model"
)

type viaHubStub struct{}

func (viaHubStub) SkillsPrompt(_ context.Context, _ model.Persona, withHub bool) string {
	if withHub {
		return "SKILLS-VIA-HUB"
	}
	return "SKILLS-INLINE"
}

func TestSkillsPromptViaHubOnlyWhenTurnGetsHub(t *testing.T) {
	r := newHubRig(t, "full", nil)
	r.chat.Skills = viaHubStub{}
	r.start("hi", "").finish(t)
	if p := r.h.req.Prompt; !strings.Contains(p, "SKILLS-VIA-HUB") || strings.Contains(p, "SKILLS-INLINE") {
		t.Fatalf("hub turn prompt: %q", p)
	}
	r = newHubRig(t, "full", nil)
	r.chat.Skills = viaHubStub{}
	r.chat.HubURL = ""
	r.start("hi", "").finish(t)
	if p := r.h.req.Prompt; !strings.Contains(p, "SKILLS-INLINE") || strings.Contains(p, "SKILLS-VIA-HUB") {
		t.Fatalf("non-hub turn prompt: %q", p)
	}
}

func TestUninstallAndSourceDeleteDropNamesFromAgents(t *testing.T) {
	ctx := context.Background()
	r := newSkillRig(t)
	dir := t.TempDir()
	putFile(t, filepath.Join(dir, "skills", "a", "SKILL.md"), skillMD("a", "does a", "Alpha."))
	putFile(t, filepath.Join(dir, "skills", "b", "SKILL.md"), skillMD("b", "does b", "Beta."))
	res := r.add(t, model.SkillFolder, dir)
	for _, v := range res.Skills {
		r.install(t, v.ID)
	}
	p := skilledPersona(t, r, "a", "b")
	hs := HubSkills{S: r.sk}
	if list, err := hs.ForPersona(ctx, p.ID); err != nil || len(list) != 2 {
		t.Fatalf("hub list: %v %v", list, err)
	}
	if err := r.sk.Uninstall(ctx, findSkill(res, "a").ID); err != nil {
		t.Fatal(err)
	}
	got, _ := r.ps.Get(ctx, r.u, p.ID)
	if len(got.Skills) != 1 || got.Skills[0] != "b" {
		t.Fatalf("after uninstall: %v", got.Skills)
	}
	if _, err := hs.Read(ctx, p.ID, "a"); err == nil {
		t.Fatal("uninstalled skill still readable")
	}
	if err := r.sk.DeleteSource(ctx, res.Source.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ = r.ps.Get(ctx, r.u, p.ID); len(got.Skills) != 0 {
		t.Fatalf("after source delete: %v", got.Skills)
	}
}
