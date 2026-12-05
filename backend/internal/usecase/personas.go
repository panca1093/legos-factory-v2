package usecase

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"legos-factory/backend/internal/model"
)

const (
	maxPersonaName       = 40
	harnessStatusTimeout = 3 * time.Second
	personaReady         = "ready"
)

var personaColors = map[string]bool{"brand": true, "crew-foreman": true, "crew-architect": true, "crew-builder": true, "crew-inspector": true, "crew-cataloger": true}

var personaPermissions = map[string]bool{"full": true, "edits": true, "ask": true}

type PersonaStore interface {
	Create(ctx context.Context, p *model.Persona) error
	Get(ctx context.Context, userID, id string) (*model.Persona, error)
	List(ctx context.Context, userID string) ([]model.Persona, error)
	Update(ctx context.Context, p *model.Persona) error
	Delete(ctx context.Context, userID, id string) error
}

// Personas manages the user's agents. Agents is only needed for the harness list.
type Personas struct {
	Store  PersonaStore
	Agents *Agents
	Now    func() time.Time
	// Lanes and Approvals, when set, turn an agent's status into working or waiting.
	Lanes     PersonaLanes
	Approvals PersonaApprovals
	// SkillNames, when set, rejects skill names that are not installed.
	SkillNames interface {
		Unknown(ctx context.Context, names []string) ([]string, error)
	}
}

// checkAccount rejects an account that is not one of the agent harness's accounts.
func (s *Personas) checkAccount(ctx context.Context, p *model.Persona) error {
	if p.Account == "" || p.Account == SystemAccountID || s.Agents == nil {
		return nil
	}
	if _, err := s.Agents.Store.Get(ctx, p.UserID, p.Harness, p.Account); err != nil {
		if errors.Is(err, model.ErrAgentAccountNotFound) {
			return invalidf("account %q is not a %s account", p.Account, p.Harness)
		}
		return err
	}
	return nil
}

func (s *Personas) checkSkills(ctx context.Context, names []string) error {
	if s.SkillNames == nil || len(names) == 0 {
		return nil
	}
	bad, err := s.SkillNames.Unknown(ctx, names)
	if err != nil {
		return err
	}
	if len(bad) > 0 {
		return invalidf("unknown skills: %s", strings.Join(bad, ", "))
	}
	return nil
}

// markActivity sets working for an agent with a running delivery and waiting for one with a pending approval.
func (s *Personas) markActivity(ctx context.Context, ps []*model.Persona) {
	if len(ps) == 0 {
		return
	}
	ids := make([]string, len(ps))
	for i, p := range ps {
		ids[i] = p.ID
	}
	var running map[string]bool
	var pending map[string]int
	if s.Lanes != nil {
		running, _ = s.Lanes.RunningTo(ctx, ids)
	}
	if s.Approvals != nil {
		pending, _ = s.Approvals.PendingByPersona(ctx, ids)
	}
	for _, p := range ps {
		switch {
		case pending[p.ID] > 0:
			p.Status = "waiting"
		case running[p.ID]:
			p.Status = "working"
		}
	}
}

// PersonaInput creates an agent. A Template fills whatever Color, Soul and Permission leave empty.
type PersonaInput struct {
	Name         string   `json:"name"`
	Color        string   `json:"color"`
	Soul         string   `json:"soul"`
	Template     string   `json:"template"`
	Harness      string   `json:"harness"`
	Model        string   `json:"model"`
	Account      string   `json:"account"`
	Permission   string   `json:"permission"`
	MCPAllow     []string `json:"mcp_allow"`
	Skills       []string `json:"skills"`
	GreetingRank int      `json:"greeting_rank"`
}

// PersonaPatch changes the fields that are set.
type PersonaPatch struct {
	Name         *string   `json:"name"`
	Color        *string   `json:"color"`
	Soul         *string   `json:"soul"`
	Harness      *string   `json:"harness"`
	Model        *string   `json:"model"`
	Account      *string   `json:"account"`
	Permission   *string   `json:"permission"`
	MCPAllow     *[]string `json:"mcp_allow"`
	Skills       *[]string `json:"skills"`
	GreetingRank *int      `json:"greeting_rank"`
}

func (s *Personas) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func invalidf(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, a...)...)
}

func (s *Personas) Create(ctx context.Context, u *model.User, in PersonaInput) (*model.Persona, error) {
	if in.Template != "" {
		t, ok := personaTemplate(in.Template)
		if !ok {
			return nil, invalidf("unknown template %q", in.Template)
		}
		in.Color, in.Soul, in.Permission = firstSet(in.Color, t.Color), firstSet(in.Soul, t.Soul), firstSet(in.Permission, t.Permission)
	}
	idb := make([]byte, 8)
	if _, err := rand.Read(idb); err != nil {
		return nil, err
	}
	now := s.now()
	p := &model.Persona{ID: "persona_" + hex.EncodeToString(idb), UserID: u.ID, Name: strings.TrimSpace(in.Name), Color: in.Color, Soul: in.Soul,
		Template: in.Template, Harness: in.Harness, Model: strings.TrimSpace(in.Model), Account: in.Account, Permission: in.Permission,
		MCPAllow: in.MCPAllow, Skills: in.Skills, GreetingRank: in.GreetingRank, CreatedAt: now, UpdatedAt: now}
	if err := validatePersona(p); err != nil {
		return nil, err
	}
	if err := s.checkSkills(ctx, p.Skills); err != nil {
		return nil, err
	}
	if err := s.checkAccount(ctx, p); err != nil {
		return nil, err
	}
	if p.MCPAllow == nil {
		p.MCPAllow = []string{}
	}
	if p.Skills == nil {
		p.Skills = []string{}
	}
	if err := s.Store.Create(ctx, p); err != nil {
		return nil, personaStoreErr(err)
	}
	return withStatus(p), nil
}

func (s *Personas) List(ctx context.Context, u *model.User) ([]model.Persona, error) {
	ps, err := s.Store.List(ctx, u.ID)
	ptrs := make([]*model.Persona, len(ps))
	for i := range ps {
		ptrs[i] = withStatus(&ps[i])
	}
	s.markActivity(ctx, ptrs)
	return ps, err
}

func (s *Personas) Get(ctx context.Context, u *model.User, id string) (*model.Persona, error) {
	p, err := s.Store.Get(ctx, u.ID, id)
	if err != nil {
		return nil, err
	}
	s.markActivity(ctx, []*model.Persona{withStatus(p)})
	return p, nil
}

func (s *Personas) Update(ctx context.Context, u *model.User, id string, in PersonaPatch) (*model.Persona, error) {
	p, err := s.Store.Get(ctx, u.ID, id)
	if err != nil {
		return nil, err
	}
	if in.Name != nil {
		p.Name = strings.TrimSpace(*in.Name)
	}
	if in.Color != nil {
		p.Color = *in.Color
	}
	if in.Soul != nil {
		p.Soul = *in.Soul
	}
	if in.Harness != nil && *in.Harness != p.Harness {
		p.Harness, p.Account = *in.Harness, ""
	}
	if in.Account != nil {
		p.Account = *in.Account
		if err := s.checkAccount(ctx, p); err != nil {
			return nil, err
		}
	}
	if in.Model != nil {
		p.Model = strings.TrimSpace(*in.Model)
	}
	if in.Permission != nil {
		p.Permission = *in.Permission
	}
	if in.MCPAllow != nil {
		p.MCPAllow = *in.MCPAllow
	}
	if in.Skills != nil {
		if err := s.checkSkills(ctx, *in.Skills); err != nil {
			return nil, err
		}
		p.Skills = *in.Skills
	}
	if in.GreetingRank != nil {
		p.GreetingRank = *in.GreetingRank
	}
	if err := validatePersona(p); err != nil {
		return nil, err
	}
	p.UpdatedAt = s.now()
	if err := s.Store.Update(ctx, p); err != nil {
		return nil, personaStoreErr(err)
	}
	s.markActivity(ctx, []*model.Persona{withStatus(p)})
	return p, nil
}

func (s *Personas) Delete(ctx context.Context, u *model.User, id string) error {
	return s.Store.Delete(ctx, u.ID, id)
}

func validatePersona(p *model.Persona) error {
	if n := utf8.RuneCountInString(p.Name); n < 1 || n > maxPersonaName {
		return invalidf("name must be 1 to %d characters", maxPersonaName)
	}
	p.Soul = strings.ReplaceAll(p.Soul, "{name}", p.Name)
	if strings.TrimSpace(p.Soul) == "" {
		return invalidf("soul is required")
	}
	if _, ok := AgentByID(p.Harness); !ok {
		return invalidf("unknown harness %q", p.Harness)
	}
	if !personaPermissions[p.Permission] {
		return invalidf("permission must be full, edits or ask")
	}
	if !personaColors[p.Color] {
		return invalidf("unknown color %q", p.Color)
	}
	return nil
}

func personaStoreErr(err error) error {
	if errors.Is(err, model.ErrPersonaExists) {
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return err
}

func withStatus(p *model.Persona) *model.Persona {
	p.Status = personaReady
	return p
}

func firstSet(v, fallback string) string {
	if v != "" {
		return v
	}
	return fallback
}

// HarnessInfo is a harness as the onboarding and agent forms show it.
type HarnessInfo struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	CLI         string   `json:"cli"`
	Installed   bool     `json:"installed"`
	SignedIn    bool     `json:"signed_in"`
	State       string   `json:"state"` // signed_in | signed_out | missing
	ModelsKnown bool     `json:"models_known"`
	LoginCmd    string   `json:"login_cmd,omitempty"`
	UsedBy      []string `json:"used_by"`
	// Accounts are the harness's API-key accounts; an agent can pin one to run there instead of the CLI login.
	Accounts []HarnessAccount `json:"accounts"`
}

type HarnessAccount struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Host  string `json:"host"`
}

// Harnesses lists every known harness with its install and login state and the user's agents that run on it.
func (s *Personas) Harnesses(ctx context.Context, u *model.User) ([]HarnessInfo, error) {
	ps, err := s.Store.List(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	out := make([]HarnessInfo, len(AgentSpecs))
	var wg sync.WaitGroup
	for i, spec := range AgentSpecs {
		out[i] = HarnessInfo{ID: spec.ID, Name: spec.Name, CLI: spec.statusCmd[0], LoginCmd: strings.Join(spec.loginCmd, " "), State: "missing", UsedBy: []string{}}
		for _, p := range ps {
			if p.Harness == spec.ID {
				out[i].UsedBy = append(out[i].UsedBy, p.Name)
			}
		}
		out[i].Accounts = []HarnessAccount{}
		accs, err := s.Agents.Store.List(ctx, u.ID, spec.ID)
		if err != nil {
			return nil, err
		}
		for _, a := range accs {
			if a.APIBaseURL != "" {
				out[i].Accounts = append(out[i].Accounts, HarnessAccount{ID: a.ID, Label: a.Label, Host: hostOf(a.APIBaseURL)})
			}
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			installed, signedIn := s.Agents.harnessState(ctx, u.ID, spec)
			h := &out[i]
			h.Installed, h.SignedIn, h.ModelsKnown = installed, signedIn, signedIn
			switch {
			case signedIn:
				h.State = "signed_in"
			case installed:
				h.State = "signed_out"
			}
		}()
	}
	wg.Wait()
	return out, nil
}

// harnessState asks the user's accounts first (API-key accounts and cached statuses), then the CLI's own status command, within harnessStatusTimeout.
func (a *Agents) harnessState(ctx context.Context, userID string, spec AgentSpec) (installed, signedIn bool) {
	if !a.installed(spec) {
		return false, false
	}
	accs := []model.AgentAccount{{ID: SystemAccountID, UserID: userID, Agent: spec.ID}}
	if stored, err := a.Store.List(ctx, userID, spec.ID); err == nil {
		accs = append(accs, stored...)
	}
	ctx, cancel := context.WithTimeout(ctx, harnessStatusTimeout)
	defer cancel()
	for _, acc := range accs {
		if a.accountStatus(ctx, spec, acc, false).Status == "signed_in" {
			return true, true
		}
	}
	return true, false
}
