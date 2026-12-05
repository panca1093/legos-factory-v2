package usecase

import (
	"context"
	"errors"
	"strings"
	"testing"

	"legos-factory/backend/internal/model"
	"legos-factory/backend/internal/store"
)

func personaRig(t *testing.T) (*chatRig, *Personas) {
	t.Helper()
	r := newChatRig(t, &chatPlain{reply: "hello there"})
	ps := &Personas{Store: &store.PersonaRepo{DB: r.chat.Store.(*store.ChatRepo).DB}}
	r.chat.Personas = ps
	return r, ps
}

func mkPersona(t *testing.T, ps *Personas, u *model.User, in PersonaInput) *model.Persona {
	t.Helper()
	if in.Harness == "" {
		in.Harness = "claude"
	}
	p, err := ps.Create(context.Background(), u, in)
	if err != nil {
		t.Fatalf("create %q: %v", in.Name, err)
	}
	return p
}

func TestPersonaValidationAndCRUD(t *testing.T) {
	ctx := context.Background()
	r, ps := personaRig(t)
	soul := "You are {name}."
	ok := PersonaInput{Name: " Kai ", Color: "brand", Soul: soul, Harness: "claude", Permission: "edits"}

	p, err := ps.Create(ctx, r.ana, ok)
	if err != nil || p.Name != "Kai" || p.Soul != "You are Kai." || p.Status != "ready" || p.MCPAllow == nil || p.Skills == nil {
		t.Fatalf("create: %v %+v", err, p)
	}
	for name, in := range map[string]PersonaInput{
		"empty name":      {Name: " ", Color: "brand", Soul: "s", Harness: "claude", Permission: "ask"},
		"long name":       {Name: strings.Repeat("x", 41), Color: "brand", Soul: "s", Harness: "claude", Permission: "ask"},
		"duplicate name":  ok,
		"no soul":         {Name: "A", Color: "brand", Soul: "  ", Harness: "claude", Permission: "ask"},
		"unknown harness": {Name: "A", Color: "brand", Soul: "s", Harness: "emacs", Permission: "ask"},
		"bad permission":  {Name: "A", Color: "brand", Soul: "s", Harness: "claude", Permission: "root"},
		"bad color":       {Name: "A", Color: "pink", Soul: "s", Harness: "claude", Permission: "ask"},
		"bad template":    {Name: "A", Template: "wizard", Harness: "claude"},
	} {
		if _, err := ps.Create(ctx, r.ana, in); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := ps.Create(ctx, r.bob, ok); err != nil {
		t.Fatalf("same name for another user: %v", err)
	}

	tpl := mkPersona(t, ps, r.ana, PersonaInput{Name: "Rev", Template: "inspector", Harness: "codex"})
	if tpl.Permission != "ask" || tpl.Color != "crew-inspector" || !strings.HasPrefix(tpl.Soul, "You are Rev, the owner's reviewer.") {
		t.Fatalf("template defaults: %+v", tpl)
	}

	name, perm, rank := "Kai2", "full", 3
	up, err := ps.Update(ctx, r.ana, p.ID, PersonaPatch{Name: &name, Permission: &perm, GreetingRank: &rank, Skills: &[]string{"go"}})
	if err != nil || up.Name != "Kai2" || up.Permission != "full" || up.GreetingRank != 3 || up.Harness != "claude" || len(up.Skills) != 1 {
		t.Fatalf("partial update: %v %+v", err, up)
	}
	dup := "Rev"
	if _, err := ps.Update(ctx, r.ana, p.ID, PersonaPatch{Name: &dup}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("rename onto existing: %v", err)
	}
	empty := ""
	if _, err := ps.Update(ctx, r.ana, p.ID, PersonaPatch{Soul: &empty}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty soul: %v", err)
	}
	if _, err := ps.Get(ctx, r.bob, p.ID); !errors.Is(err, model.ErrPersonaNotFound) {
		t.Fatalf("another user's agent: %v", err)
	}
	list, _ := ps.List(ctx, r.ana)
	if len(list) != 2 || list[0].Name != "Rev" || list[1].Name != "Kai2" { // rank 0 before rank 3
		t.Fatalf("list order: %+v", list)
	}
	if err := ps.Delete(ctx, r.bob, p.ID); !errors.Is(err, model.ErrPersonaNotFound) {
		t.Fatalf("delete by stranger: %v", err)
	}
	if err := ps.Delete(ctx, r.ana, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := ps.Get(ctx, r.ana, p.ID); !errors.Is(err, model.ErrPersonaNotFound) {
		t.Fatalf("after delete: %v", err)
	}
}

func TestPersonaTemplatesAreGoalDriven(t *testing.T) {
	want := map[string]string{"default": "edits", "foreman": "edits", "builder": "edits", "architect": "ask", "inspector": "ask", "cataloger": "ask", "blank": "edits"}
	got := PersonaTemplates()
	if len(got) != len(want) {
		t.Fatalf("%d templates", len(got))
	}
	for _, tp := range got {
		perm, ok := want[tp.ID]
		if !ok || tp.Permission != perm || !personaColors[tp.Color] || tp.Blurb == "" {
			t.Errorf("template %+v", tp)
		}
		for _, sec := range []string{"{name}", "Goal", "How you work", "Done means", "Ask the owner", "Never"} {
			if !strings.Contains(tp.Soul, sec) {
				t.Errorf("%s soul lacks %q", tp.ID, sec)
			}
		}
	}
	if def, _ := personaTemplate("default"); def.Name != "Kai" || def.Color != "brand" {
		t.Fatalf("default: %+v", def)
	}
	if blank, _ := personaTemplate("blank"); blank.Soul != defaultSoul {
		t.Fatal("blank must start from the default soul")
	}
}

func TestHarnessesListInstallAndLoginState(t *testing.T) {
	ctx := context.Background()
	a, ft := newAgents(t)
	ft.outputs["claude"] = `{"loggedIn":false}`
	a.LookPath = func(name string) (string, error) {
		if name == "agy" {
			return "", errors.New("not found")
		}
		return "/bin/x", nil
	}
	ps := &Personas{Store: &store.PersonaRepo{DB: a.Store.(*store.AgentAccountRepo).DB}, Agents: a}
	u := &model.User{ID: "u1"}
	mkPersona(t, ps, u, PersonaInput{Name: "Kai", Template: "default", Harness: "codex"})
	mkPersona(t, ps, u, PersonaInput{Name: "Rex", Template: "builder", Harness: "codex"})

	hs, err := ps.Harnesses(ctx, u)
	if err != nil || len(hs) != len(AgentSpecs) {
		t.Fatalf("%v %+v", err, hs)
	}
	by := map[string]HarnessInfo{}
	for _, h := range hs {
		by[h.ID] = h
	}
	if h := by["antigravity"]; h.State != "missing" || h.Installed || h.SignedIn || h.CLI != "agy" {
		t.Errorf("missing: %+v", h)
	}
	if h := by["claude"]; h.State != "signed_out" || !h.Installed || h.SignedIn || h.CLI != "claude" || len(h.UsedBy) != 0 {
		t.Errorf("signed out: %+v", h)
	}
	if h := by["codex"]; h.State != "signed_in" || !h.SignedIn || !h.ModelsKnown || strings.Join(h.UsedBy, ",") != "Kai,Rex" {
		t.Errorf("signed in: %+v", h)
	}
}

func TestChatRoutingOrder(t *testing.T) {
	ctx := context.Background()
	r, ps := personaRig(t)
	routeOf := func(chatID, explicit string) (string, string) {
		t.Helper()
		evs, err := r.send(t, r.ana, chatID, ChatSend{Content: "hi", PersonaID: explicit})
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range evs {
			if e.Kind == "route" {
				return e.PersonaID, e.Reason
			}
		}
		return "", ""
	}
	ch, _ := r.chat.Create(ctx, r.ana, "", "", "")
	if id, reason := routeOf(ch.ID, ""); id != "" || reason != "" {
		t.Fatalf("no agents must route to nobody: %q %q", id, reason)
	}

	late := mkPersona(t, ps, r.ana, PersonaInput{Name: "Late", Template: "default", GreetingRank: 5})
	ch2, _ := r.chat.Create(ctx, r.ana, "", "", "")
	if id, reason := routeOf(ch2.ID, ""); id != late.ID || reason != "only agent" {
		t.Fatalf("only agent: %q %q", id, reason)
	}
	first := mkPersona(t, ps, r.ana, PersonaInput{Name: "First", Template: "builder", GreetingRank: 1})

	ch3, _ := r.chat.Create(ctx, r.ana, "", "", "")
	if id, reason := routeOf(ch3.ID, ""); id != first.ID || reason != "greeting order" {
		t.Fatalf("lowest rank wins: %q %q", id, reason)
	}
	if id, reason := routeOf(ch3.ID, ""); id != first.ID || reason != "thread" {
		t.Fatalf("thread sticks: %q %q", id, reason)
	}
	if id, reason := routeOf(ch3.ID, late.ID); id != late.ID || reason != "picked" {
		t.Fatalf("explicit pick: %q %q", id, reason)
	}
	if got, _ := r.chat.Get(ctx, r.ana, ch3.ID); got.PersonaID != late.ID {
		t.Fatalf("pick becomes the chat's agent: %q", got.PersonaID)
	}
	if id, reason := routeOf(ch3.ID, ""); id != late.ID || reason != "thread" {
		t.Fatalf("after pick: %q %q", id, reason)
	}
	msgs, _ := r.chat.Messages(ctx, r.ana, ch3.ID)
	if last := msgs[len(msgs)-1]; last.Role != "assistant" || last.PersonaID != late.ID {
		t.Fatalf("reply carries its agent: %+v", last)
	}

	if _, err := r.send(t, r.ana, ch3.ID, ChatSend{Content: "hi", PersonaID: "persona_nope"}); !errors.Is(err, model.ErrPersonaNotFound) {
		t.Fatalf("unknown pick: %v", err)
	}
	other := mkPersona(t, ps, r.bob, PersonaInput{Name: "Bobs", Template: "default"})
	if _, err := r.send(t, r.ana, ch3.ID, ChatSend{Content: "hi", PersonaID: other.ID}); !errors.Is(err, model.ErrPersonaNotFound) {
		t.Fatalf("another user's agent: %v", err)
	}

	if err := ps.Delete(ctx, r.ana, late.ID); err != nil {
		t.Fatal(err)
	}
	if id, reason := routeOf(ch3.ID, ""); id != first.ID || reason != "only agent" {
		t.Fatalf("deleted thread agent falls back: %q %q", id, reason)
	}
}

func TestChatCreateAndSetPersona(t *testing.T) {
	ctx := context.Background()
	r, ps := personaRig(t)
	p := mkPersona(t, ps, r.ana, PersonaInput{Name: "Kai", Template: "default"})
	ch, err := r.chat.CreateFor(ctx, r.ana, "", "", "", p.ID)
	if err != nil || ch.PersonaID != p.ID {
		t.Fatalf("create for: %v %+v", err, ch)
	}
	if _, err := r.chat.CreateFor(ctx, r.ana, "", "", "", "persona_nope"); !errors.Is(err, model.ErrPersonaNotFound) {
		t.Fatalf("unknown: %v", err)
	}
	got, err := r.chat.SetPersona(ctx, r.ana, ch.ID, "")
	if err != nil || got.PersonaID != "" {
		t.Fatalf("clear: %v %+v", err, got)
	}
	if _, err := r.chat.SetPersona(ctx, r.bob, ch.ID, p.ID); !errors.Is(err, model.ErrChatNotFound) {
		t.Fatalf("stranger: %v", err)
	}
}

func TestPersonaSoulModelAndHarnessReachTheTurn(t *testing.T) {
	ctx := context.Background()
	base := &chatPlain{reply: "base"}
	r, ps := personaRig(t)
	r.chat.Harness = base
	other := &chatPlain{reply: "from codex"}
	var ranHarness string
	r.chat.PersonaRunner = func(_ context.Context, _, id, _ string) (Harness, []string, []string, error) {
		ranHarness = id
		return other, []string{"X=1"}, []string{"--acct"}, nil
	}
	p := mkPersona(t, ps, r.ana, PersonaInput{Name: "Rex", Template: "builder", Harness: "codex", Model: "anthropic/haiku"})

	ch, _ := r.chat.CreateFor(ctx, r.ana, "", "", "anthropic/opus", p.ID)
	if _, err := r.send(t, r.ana, ch.ID, ChatSend{Content: "do it"}); err != nil {
		t.Fatal(err)
	}
	if len(base.starts) != 0 || len(other.starts) != 1 || ranHarness != "codex" {
		t.Fatalf("persona harness must run the turn: base=%d other=%d runner=%q", len(base.starts), len(other.starts), ranHarness)
	}
	req := other.starts[0]
	if !strings.HasPrefix(req.Prompt, p.Soul+"\n\n"+chatPreamble) || !strings.HasSuffix(req.Prompt, "do it") {
		t.Fatalf("soul must lead the prompt, got %.200q", req.Prompt)
	}
	if req.ProviderID != "anthropic" || req.ModelID != "haiku" || req.Env[0] != "X=1" || req.Args[0] != "--acct" {
		t.Fatalf("persona model and account: %+v", req)
	}
	if got, _ := r.chat.Get(ctx, r.ana, ch.ID); got.Model != "anthropic/opus" {
		t.Fatalf("the chat's own model is not rewritten: %q", got.Model)
	}

	empty := ""
	if _, err := ps.Update(ctx, r.ana, p.ID, PersonaPatch{Model: &empty}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.send(t, r.ana, ch.ID, ChatSend{Content: "again"}); err != nil {
		t.Fatal(err)
	}
	if last := other.starts[len(other.starts)-1]; last.ModelID != "opus" || !strings.HasPrefix(last.Prompt, p.Soul) {
		t.Fatalf("without a persona model the chat's model applies and an edited agent starts a new session: %+v", last)
	}
}

func TestChatWithoutPersonasIsUnchanged(t *testing.T) {
	ctx := context.Background()
	h := &chatPlain{reply: "plain"}
	r, _ := personaRig(t)
	r.chat.Harness = h
	ch, _ := r.chat.Create(ctx, r.ana, "", "", "")
	evs, err := r.send(t, r.ana, ch.ID, ChatSend{Content: "hello"})
	if err != nil || strings.Contains(kinds(evs), "route") {
		t.Fatalf("%v %s", err, kinds(evs))
	}
	if p := h.starts[0].Prompt; !strings.HasPrefix(p, chatPreamble) {
		t.Fatalf("legacy prompt changed: %.120q", p)
	}
	msgs, _ := r.chat.Messages(ctx, r.ana, ch.ID)
	if msgs[1].PersonaID != "" {
		t.Fatalf("persona on a legacy reply: %+v", msgs[1])
	}
}
