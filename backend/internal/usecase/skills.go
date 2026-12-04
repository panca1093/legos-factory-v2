package usecase

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"legos-factory/backend/internal/hub"
	"legos-factory/backend/internal/kb"
	"legos-factory/backend/internal/model"
	"legos-factory/backend/internal/skills"
)

const (
	builtinSourceID = "builtin"
	skillBodyCap    = 8 << 10
	skillsTotalCap  = 32 << 10
	skillsHubIntro  = "Skills you can use (read the full instructions with the skills__read tool before using one):"
)

type SkillStore interface {
	SaveSource(ctx context.Context, s *model.SkillSource) error
	GetSource(ctx context.Context, id string) (*model.SkillSource, error)
	ListSources(ctx context.Context) ([]model.SkillSource, error)
	DeleteSource(ctx context.Context, id string) error
	SaveSkill(ctx context.Context, s *model.Skill) error
	GetSkill(ctx context.Context, id string) (*model.Skill, error)
	ListSkills(ctx context.Context, sourceID string) ([]model.Skill, error)
	DeleteSkill(ctx context.Context, id string) error
}

type SkillPersonas interface {
	List(ctx context.Context, userID string) ([]model.Persona, error)
	GetByID(ctx context.Context, id string) (*model.Persona, error)
	ListAll(ctx context.Context) ([]model.Persona, error)
	Update(ctx context.Context, p *model.Persona) error
}

// SkillInfo is a skill as an agent sees it in its list.
type SkillInfo struct{ Name, Description string }

// Skills is the skills catalog: sources, installed copies under DataDir/skills, and what an agent may read.
type Skills struct {
	Store    SkillStore
	Personas SkillPersonas
	DataDir  string
	// CacheDir holds git and marketplace checkouts; empty means <user cache dir>/Legos/sources.
	CacheDir string
	// Home is where ~/.claude lives; empty means the user's home directory.
	Home string
	Git  skills.GitFunc
	Now  func() time.Time

	mu sync.Mutex
}

type SkillView struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	SourceID    string   `json:"source_id"`
	SourceKind  string   `json:"source_kind"`
	Plugin      string   `json:"plugin"`
	Version     string   `json:"version"`
	Revision    string   `json:"revision"`
	Installed   bool     `json:"installed"`
	Orphaned    bool     `json:"orphaned"`
	UsedBy      []string `json:"used_by"`
}

type SourceView struct {
	ID             string     `json:"id"`
	Kind           string     `json:"kind"`
	Ref            string     `json:"ref"`
	Name           string     `json:"name"`
	LastSyncedAt   *time.Time `json:"last_synced_at"`
	LastError      string     `json:"last_error"`
	SkillCount     int        `json:"skill_count"`
	InstalledCount int        `json:"installed_count"`
}

type PluginView struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Version     string   `json:"version"`
	Skills      []string `json:"skills"`
	Installed   bool     `json:"installed"`
	Skipped     []string `json:"skipped"`
}

// SourceResult is what adding, syncing or installing from a source returns.
type SourceResult struct {
	Source  SourceView   `json:"source"`
	Skills  []SkillView  `json:"skills"`
	Plugins []PluginView `json:"plugins,omitempty"`
	Skipped []string     `json:"skipped"`
}

func (s *Skills) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Skills) git() skills.GitFunc {
	if s.Git != nil {
		return s.Git
	}
	return skills.ExecGit
}

func (s *Skills) installedDir(id string) string { return filepath.Join(s.DataDir, "skills", id) }

func (s *Skills) cacheRoot(srcID string) string {
	dir := s.CacheDir
	if dir == "" {
		c, err := os.UserCacheDir()
		if err != nil {
			c = os.TempDir()
		}
		dir = filepath.Join(c, "Legos", "sources")
	}
	return filepath.Join(dir, srcID)
}

func (s *Skills) claudeDir() string {
	home := s.Home
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	return filepath.Join(home, ".claude")
}

func newSkillID(prefix string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

// root returns the folder a source's skill paths are relative to, cloning when asked or when the cache is gone.
func (s *Skills) root(ctx context.Context, src *model.SkillSource, refresh bool) (string, error) {
	switch src.Kind {
	case model.SkillFolder:
		if !isDirPath(src.Ref) {
			return "", fmt.Errorf("%w: %s is not a folder", ErrInvalid, src.Ref)
		}
		return src.Ref, nil
	case model.SkillClaudeCode:
		return s.claudeDir(), nil
	case model.SkillGit, model.SkillMarketplace:
		dir := s.cacheRoot(src.ID)
		if refresh || !isDirPath(dir) {
			if err := skills.Clone(ctx, s.git(), src.Ref, dir); err != nil {
				return "", fmt.Errorf("%w: %v", ErrInvalid, err)
			}
		}
		return dir, nil
	}
	return "", fmt.Errorf("%w: unknown source kind %q", ErrInvalid, src.Kind)
}

func isDirPath(p string) bool { i, err := os.Stat(p); return err == nil && i.IsDir() }

type discovered struct {
	skills.Skill
	Plugin, Version string
}

type pluginMeta struct {
	skills.Plugin
	Skills  []string
	Skipped []string
}

var unsafeName = regexp.MustCompile(`[^a-zA-Z0-9._-]`)

func (s *Skills) discover(ctx context.Context, src *model.SkillSource, refresh bool) (name string, out []discovered, plugins []pluginMeta, skipped []string, err error) {
	root, err := s.root(ctx, src, refresh)
	if err != nil {
		return "", nil, nil, nil, err
	}
	add := func(found []skills.Skill, plugin, version string) {
		for _, f := range found {
			out = append(out, discovered{Skill: f, Plugin: plugin, Version: version})
		}
	}
	switch src.Kind {
	case model.SkillFolder:
		var f []skills.Skill
		f, skipped = skills.Find(root, ".")
		add(f, "", "")
		name = filepath.Base(root)
	case model.SkillGit:
		var f []skills.Skill
		f, skipped = skills.Find(root, ".")
		add(f, "", "")
		name = strings.TrimSuffix(path.Base(filepath.ToSlash(strings.TrimSuffix(src.Ref, "/"))), ".git")
	case model.SkillClaudeCode:
		var f []skills.Skill
		f, skipped = skills.FindClaudeCode(root)
		add(f, "", "")
		name = "Claude Code"
	case model.SkillMarketplace:
		mname, plist, err := skills.ReadMarketplace(root)
		if err != nil {
			return "", nil, nil, nil, fmt.Errorf("%w: %v", ErrInvalid, err)
		}
		name = mname
		if name == "" {
			name = path.Base(filepath.ToSlash(src.Ref))
		}
		for _, p := range plist {
			base := p.Path
			if p.URL != "" {
				base = path.Join(".plugins", unsafeName.ReplaceAllString(p.Name, "_"))
				if err := skills.Clone(ctx, s.git(), p.URL, filepath.Join(root, filepath.FromSlash(base))); err != nil {
					skipped = append(skipped, fmt.Sprintf("plugin %s: %v", p.Name, err))
					continue
				}
			}
			f, sk := skills.PluginSkills(root, base)
			add(f, p.Name, p.Version)
			pm := pluginMeta{Plugin: p, Skipped: sk}
			for _, x := range f {
				pm.Skills = append(pm.Skills, x.Name)
			}
			plugins = append(plugins, pm)
		}
	}
	return name, out, plugins, skipped, nil
}

// AddSource creates a source and syncs it; a source that cannot be read is not kept.
func (s *Skills) AddSource(ctx context.Context, u *model.User, kind, ref string) (*SourceResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ref = strings.TrimSpace(ref)
	switch kind {
	case model.SkillFolder:
		abs, err := filepath.Abs(ref)
		if err != nil || ref == "" {
			return nil, invalidf("a folder path is required")
		}
		ref = abs
	case model.SkillGit, model.SkillMarketplace:
		if ref == "" {
			return nil, invalidf("a git URL or owner/repo is required")
		}
	case model.SkillClaudeCode:
		ref = "~/.claude"
	default:
		return nil, invalidf("kind must be folder, git, marketplace or claude_code")
	}
	existing, err := s.Store.ListSources(ctx)
	if err != nil {
		return nil, err
	}
	for _, e := range existing {
		if e.Kind == kind && e.Ref == ref {
			return nil, invalidf("this source is already added")
		}
	}
	src := &model.SkillSource{ID: newSkillID("src_"), Kind: kind, Ref: ref, CreatedAt: s.now()}
	res, err := s.sync(ctx, u, src, true)
	if err != nil {
		_ = s.Store.DeleteSource(ctx, src.ID)
		_ = os.RemoveAll(s.cacheRoot(src.ID))
		return nil, err
	}
	return res, nil
}

// Sync re-fetches a source and updates what changed.
func (s *Skills) Sync(ctx context.Context, u *model.User, id string) (*SourceResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	src, err := s.Store.GetSource(ctx, id)
	if err != nil {
		return nil, err
	}
	if src.Kind == model.SkillBuiltin {
		return s.result(ctx, u, src, nil, nil)
	}
	res, err := s.sync(ctx, u, src, false)
	if err != nil {
		src.LastError = err.Error()
		_ = s.Store.SaveSource(ctx, src)
	}
	return res, err
}

func (s *Skills) sync(ctx context.Context, u *model.User, src *model.SkillSource, isNew bool) (*SourceResult, error) {
	name, found, plugins, skipped, err := s.discover(ctx, src, true)
	if err != nil {
		return nil, err
	}
	if isNew && len(found) == 0 {
		msg := "no skills found"
		if len(skipped) > 0 {
			msg += ": " + skipped[0]
		}
		return nil, invalidf("%s", msg)
	}
	existing, err := s.Store.ListSkills(ctx, src.ID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	src.Name, src.LastSyncedAt, src.LastError = name, &now, ""
	if err := s.Store.SaveSource(ctx, src); err != nil {
		return nil, err
	}
	byPath := map[string]*model.Skill{}
	for i := range existing {
		byPath[existing[i].Path] = &existing[i]
	}
	root, _ := s.root(ctx, src, false)
	for _, d := range found {
		sk := byPath[d.Rel]
		delete(byPath, d.Rel)
		switch {
		case sk == nil:
			sk = &model.Skill{ID: newSkillID("skill_"), SourceID: src.ID, CreatedAt: now}
		case sk.SHA == d.SHA && sk.Description == d.Description && sk.Plugin == d.Plugin && sk.Version == d.Version && !sk.Orphaned:
			continue
		}
		sk.Description, sk.Plugin, sk.Version, sk.Path, sk.SHA, sk.Orphaned, sk.UpdatedAt = d.Description, d.Plugin, d.Version, d.Rel, d.SHA, false, now
		if !sk.Installed {
			sk.Name = d.Name
		} else if err := skills.CopyDir(root, d.Rel, s.installedDir(sk.ID), d.SHA); err != nil {
			return nil, err
		}
		if err := s.Store.SaveSkill(ctx, sk); err != nil {
			return nil, err
		}
	}
	for _, gone := range byPath {
		if gone.Installed {
			gone.Orphaned, gone.UpdatedAt = true, now
			err = s.Store.SaveSkill(ctx, gone)
		} else {
			err = s.Store.DeleteSkill(ctx, gone.ID)
		}
		if err != nil {
			return nil, err
		}
	}
	return s.result(ctx, u, src, plugins, skipped)
}

func (s *Skills) result(ctx context.Context, u *model.User, src *model.SkillSource, plugins []pluginMeta, skipped []string) (*SourceResult, error) {
	list, err := s.Store.ListSkills(ctx, src.ID)
	if err != nil {
		return nil, err
	}
	used := s.usedBy(ctx, u)
	res := &SourceResult{Skills: []SkillView{}, Skipped: nonNilStrings(skipped)}
	installed := map[string]bool{}
	for _, sk := range list {
		res.Skills = append(res.Skills, skillView(sk, src.Kind, used))
		installed[sk.Plugin+"\x00"+sk.Name] = sk.Installed
	}
	res.Source = sourceView(*src, list)
	for _, p := range plugins {
		pv := PluginView{Name: p.Name, Description: p.Description, Version: p.Version, Skills: nonNilStrings(p.Skills), Skipped: nonNilStrings(p.Skipped), Installed: len(p.Skills) > 0}
		for _, n := range p.Skills {
			pv.Installed = pv.Installed && installed[p.Name+"\x00"+n]
		}
		res.Plugins = append(res.Plugins, pv)
	}
	return res, nil
}

func nonNilStrings(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func skillView(sk model.Skill, kind string, used map[string][]string) SkillView {
	return SkillView{ID: sk.ID, Name: sk.Name, Description: sk.Description, SourceID: sk.SourceID, SourceKind: kind, Plugin: sk.Plugin,
		Version: sk.Version, Revision: sk.SHA, Installed: sk.Installed, Orphaned: sk.Orphaned, UsedBy: nonNilStrings(used[sk.Name])}
}

func sourceView(src model.SkillSource, list []model.Skill) SourceView {
	v := SourceView{ID: src.ID, Kind: src.Kind, Ref: src.Ref, Name: src.Name, LastSyncedAt: src.LastSyncedAt, LastError: src.LastError, SkillCount: len(list)}
	for _, sk := range list {
		if sk.Installed {
			v.InstalledCount++
		}
	}
	return v
}

func (s *Skills) usedBy(ctx context.Context, u *model.User) map[string][]string {
	used := map[string][]string{}
	if s.Personas == nil || u == nil {
		return used
	}
	ps, _ := s.Personas.List(ctx, u.ID)
	for _, p := range ps {
		for _, n := range p.Skills {
			used[n] = append(used[n], p.Name)
		}
	}
	return used
}

func (s *Skills) kinds(ctx context.Context) (map[string]string, error) {
	srcs, err := s.Store.ListSources(ctx)
	if err != nil {
		return nil, err
	}
	m := map[string]string{}
	for _, x := range srcs {
		m[x.ID] = x.Kind
	}
	return m, nil
}

func (s *Skills) List(ctx context.Context, u *model.User) ([]SkillView, error) {
	list, err := s.Store.ListSkills(ctx, "")
	if err != nil {
		return nil, err
	}
	kinds, err := s.kinds(ctx)
	if err != nil {
		return nil, err
	}
	used := s.usedBy(ctx, u)
	out := make([]SkillView, 0, len(list))
	for _, sk := range list {
		out = append(out, skillView(sk, kinds[sk.SourceID], used))
	}
	return out, nil
}

func (s *Skills) Get(ctx context.Context, u *model.User, id string) (*SkillView, error) {
	sk, err := s.Store.GetSkill(ctx, id)
	if err != nil {
		return nil, err
	}
	src, err := s.Store.GetSource(ctx, sk.SourceID)
	if err != nil {
		return nil, err
	}
	v := skillView(*sk, src.Kind, s.usedBy(ctx, u))
	return &v, nil
}

func (s *Skills) Sources(ctx context.Context) ([]SourceView, error) {
	srcs, err := s.Store.ListSources(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]SourceView, 0, len(srcs))
	for _, src := range srcs {
		list, err := s.Store.ListSkills(ctx, src.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, sourceView(src, list))
	}
	return out, nil
}

func (s *Skills) Install(ctx context.Context, id, revision string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sk, err := s.Store.GetSkill(ctx, id)
	if err != nil {
		return err
	}
	if revision != "" && sk.SHA != revision {
		return invalidf("skill changed; review its current version before installing")
	}
	return s.install(ctx, sk)
}

func (s *Skills) install(ctx context.Context, sk *model.Skill) error {
	if sk.Installed {
		return nil
	}
	src, err := s.Store.GetSource(ctx, sk.SourceID)
	if err != nil {
		return err
	}
	if src.Kind == model.SkillBuiltin {
		if err := s.writeBuiltin(sk); err != nil {
			return err
		}
	} else {
		root, err := s.root(ctx, src, false)
		if err != nil {
			return err
		}
		if err := skills.CopyDir(root, sk.Path, s.installedDir(sk.ID), sk.SHA); err != nil {
			return fmt.Errorf("%w: %v", ErrInvalid, err)
		}
	}
	all, err := s.Store.ListSkills(ctx, "")
	if err != nil {
		return err
	}
	taken := map[string]bool{}
	for _, o := range all {
		if o.Installed {
			taken[o.Name] = true
		}
	}
	base, name := sk.Name, sk.Name
	for n := 2; taken[name]; n++ {
		name = fmt.Sprintf("%s-%d", base, n)
	}
	sk.Name, sk.Installed, sk.UpdatedAt = name, true, s.now()
	return s.Store.SaveSkill(ctx, sk)
}

func (s *Skills) Uninstall(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sk, err := s.Store.GetSkill(ctx, id)
	if err != nil {
		return err
	}
	_ = os.RemoveAll(s.installedDir(sk.ID))
	if sk.Installed {
		if err := s.dropFromPersonas(ctx, sk.Name); err != nil {
			return err
		}
	}
	if sk.Orphaned {
		return s.Store.DeleteSkill(ctx, sk.ID)
	}
	sk.Installed, sk.UpdatedAt = false, s.now()
	return s.Store.SaveSkill(ctx, sk)
}

// InstallPlugin installs every skill of one marketplace plugin.
func (s *Skills) InstallPlugin(ctx context.Context, u *model.User, sourceID, plugin string, revisions map[string]string) (*SourceResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	src, err := s.Store.GetSource(ctx, sourceID)
	if err != nil {
		return nil, err
	}
	if src.Kind != model.SkillMarketplace {
		return nil, invalidf("only a marketplace has plugins")
	}
	list, err := s.Store.ListSkills(ctx, sourceID)
	if err != nil {
		return nil, err
	}
	var selected []*model.Skill
	for i := range list {
		if list[i].Plugin == plugin {
			sk := &list[i]
			if revisions != nil && !sk.Installed && sk.SHA != revisions[sk.ID] {
				return nil, invalidf("plugin changed; review its current skills before installing")
			}
			selected = append(selected, sk)
		}
	}
	if len(selected) == 0 {
		return nil, fmt.Errorf("%w: plugin %q has no skills", model.ErrSkillNotFound, plugin)
	}
	for _, sk := range selected {
		if err := s.install(ctx, sk); err != nil {
			return nil, err
		}
	}
	_, _, plugins, skipped, err := s.discover(ctx, src, false)
	if err != nil {
		plugins, skipped = nil, nil
	}
	return s.result(ctx, u, src, plugins, skipped)
}

func (s *Skills) DeleteSource(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	src, err := s.Store.GetSource(ctx, id)
	if err != nil {
		return err
	}
	if src.Kind == model.SkillBuiltin {
		return invalidf("the built-in source cannot be removed")
	}
	list, err := s.Store.ListSkills(ctx, id)
	if err != nil {
		return err
	}
	for _, sk := range list {
		_ = os.RemoveAll(s.installedDir(sk.ID))
		if sk.Installed {
			if err := s.dropFromPersonas(ctx, sk.Name); err != nil {
				return err
			}
		}
	}
	if src.Kind == model.SkillGit || src.Kind == model.SkillMarketplace {
		_ = os.RemoveAll(s.cacheRoot(id))
	}
	return s.Store.DeleteSource(ctx, id)
}

// HubSkills serves the catalog to the hub; the catalog already limits every call to the agent's installed skills.
type HubSkills struct{ S *Skills }

func (h HubSkills) ForPersona(ctx context.Context, personaID string) ([]hub.SkillInfo, error) {
	list, err := h.S.ForPersona(ctx, personaID)
	out := make([]hub.SkillInfo, len(list))
	for i, sk := range list {
		out[i] = hub.SkillInfo{Name: sk.Name, Description: sk.Description}
	}
	return out, err
}

func (h HubSkills) Read(ctx context.Context, personaID, name string) (string, error) {
	return h.S.Read(ctx, personaID, name)
}

func (h HubSkills) ReadFile(ctx context.Context, personaID, name, p string) (string, error) {
	return h.S.ReadFile(ctx, personaID, name, p)
}

// dropFromPersonas removes an uninstalled skill's name from every agent so none keeps a stale name.
func (s *Skills) dropFromPersonas(ctx context.Context, name string) error {
	all, err := s.Personas.ListAll(ctx)
	if err != nil {
		return err
	}
	for _, p := range all {
		if !slices.Contains(p.Skills, name) {
			continue
		}
		p.Skills = slices.DeleteFunc(slices.Clone(p.Skills), func(n string) bool { return n == name })
		p.UpdatedAt = s.now()
		if err := s.Personas.Update(ctx, &p); err != nil {
			return err
		}
	}
	return nil
}

var builtinName = regexp.MustCompile(`[^a-z0-9-]+`)

type builtinSkill struct{ name, description, body string }

func builtinSkills() (map[string]builtinSkill, error) {
	files, err := kb.DefaultPlaybooks()
	if err != nil {
		return nil, err
	}
	out := map[string]builtinSkill{}
	for _, f := range files {
		parts := strings.Split(strings.TrimPrefix(f.Path, "playbooks/"), "/")
		if len(parts) != 2 {
			continue
		}
		front, body, err := kb.ParseMarkdown(f.Data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Path, err)
		}
		desc, _ := front["description"].(string)
		if desc == "" {
			desc, _ = front["title"].(string)
		}
		name := builtinName.ReplaceAllString(strings.ToLower(parts[0]+"-"+strings.TrimSuffix(parts[1], ".md")), "-")
		out[f.Path] = builtinSkill{name: name, description: truncate(desc, skills.MaxDesc), body: body}
	}
	return out, nil
}

func (s *Skills) writeBuiltin(sk *model.Skill) error {
	all, err := builtinSkills()
	if err != nil {
		return err
	}
	b, ok := all[sk.Path]
	if !ok {
		return fmt.Errorf("%w: built-in skill %s is gone", ErrInvalid, sk.Name)
	}
	dir := s.installedDir(sk.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "SKILL.md"), skills.Render(b.name, b.description, b.body), 0o644)
}

// SeedBuiltin adds each shipped playbook as an installed skill the first time it is seen.
func (s *Skills) SeedBuiltin(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := builtinSkills()
	if err != nil {
		return err
	}
	now := s.now()
	if _, err := s.Store.GetSource(ctx, builtinSourceID); errors.Is(err, model.ErrSkillNotFound) {
		err = s.Store.SaveSource(ctx, &model.SkillSource{ID: builtinSourceID, Kind: model.SkillBuiltin, Ref: "playbooks", Name: "Built-in", LastSyncedAt: &now, CreatedAt: now})
		if err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	have, err := s.Store.ListSkills(ctx, builtinSourceID)
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, h := range have {
		known[h.Path] = true
	}
	for p, b := range all {
		if known[p] {
			continue
		}
		sk := &model.Skill{ID: newSkillID("skill_"), SourceID: builtinSourceID, Name: b.name, Description: b.description, Path: p,
			SHA: "builtin", Installed: false, CreatedAt: now, UpdatedAt: now}
		if err := s.install(ctx, sk); err != nil {
			return err
		}
	}
	return nil
}

// Unknown returns the names that are not installed skills.
func (s *Skills) Unknown(ctx context.Context, names []string) ([]string, error) {
	list, err := s.Store.ListSkills(ctx, "")
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, sk := range list {
		if sk.Installed {
			have[sk.Name] = true
		}
	}
	var bad []string
	for _, n := range names {
		if !have[n] {
			bad = append(bad, n)
		}
	}
	return bad, nil
}

// forPersona returns the installed skills a persona has, in the persona's order.
func (s *Skills) forPersona(ctx context.Context, p model.Persona) ([]model.Skill, error) {
	list, err := s.Store.ListSkills(ctx, "")
	if err != nil {
		return nil, err
	}
	by := map[string]model.Skill{}
	for _, sk := range list {
		if sk.Installed {
			by[sk.Name] = sk
		}
	}
	var out []model.Skill
	seen := map[string]bool{}
	for _, n := range p.Skills {
		if sk, ok := by[n]; ok && !seen[n] {
			seen[n] = true
			out = append(out, sk)
		}
	}
	return out, nil
}

func (s *Skills) personaSkill(ctx context.Context, personaID, name string) (*model.Skill, error) {
	p, err := s.Personas.GetByID(ctx, personaID)
	if err != nil {
		return nil, err
	}
	list, err := s.forPersona(ctx, *p)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].Name == name {
			return &list[i], nil
		}
	}
	return nil, fmt.Errorf("%w: agent has no skill %q", model.ErrSkillNotFound, name)
}

func (s *Skills) ForPersona(ctx context.Context, personaID string) ([]SkillInfo, error) {
	p, err := s.Personas.GetByID(ctx, personaID)
	if err != nil {
		return nil, err
	}
	list, err := s.forPersona(ctx, *p)
	if err != nil {
		return nil, err
	}
	out := make([]SkillInfo, len(list))
	for i, sk := range list {
		out[i] = SkillInfo{Name: sk.Name, Description: sk.Description}
	}
	return out, nil
}

func (s *Skills) body(sk model.Skill) (string, error) {
	data, err := os.ReadFile(filepath.Join(s.installedDir(sk.ID), "SKILL.md"))
	if err != nil {
		return "", err
	}
	_, body, err := kb.ParseMarkdown(data)
	return body, err
}

// Read returns a skill's SKILL.md body.
func (s *Skills) Read(ctx context.Context, personaID, name string) (string, error) {
	sk, err := s.personaSkill(ctx, personaID, name)
	if err != nil {
		return "", err
	}
	return s.body(*sk)
}

// ReadFile returns a file inside the skill folder; paths that leave it are refused.
func (s *Skills) ReadFile(ctx context.Context, personaID, name, p string) (string, error) {
	sk, err := s.personaSkill(ctx, personaID, name)
	if err != nil {
		return "", err
	}
	rel := path.Clean(filepath.ToSlash(p))
	if rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || path.IsAbs(rel) {
		return "", invalidf("path %q is outside the skill folder", p)
	}
	data, err := os.ReadFile(filepath.Join(s.installedDir(sk.ID), filepath.FromSlash(rel)))
	if err != nil {
		return "", invalidf("no file %q in skill %s", p, name)
	}
	return string(data), nil
}

// SkillsPrompt is the block listed after an agent's soul. Without the hub the skill bodies are inlined, capped per skill and in total.
func (s *Skills) SkillsPrompt(ctx context.Context, persona model.Persona, withHub bool) string {
	list, err := s.forPersona(ctx, persona)
	if err != nil || len(list) == 0 {
		return ""
	}
	var b strings.Builder
	if withHub {
		b.WriteString(skillsHubIntro)
		for _, sk := range list {
			fmt.Fprintf(&b, "\n- %s: %s", sk.Name, sk.Description)
		}
		return b.String()
	}
	b.WriteString("Skills you can use:")
	total := 0
	for _, sk := range list {
		body, err := s.body(sk)
		if err != nil {
			continue
		}
		body, cut := capText(strings.TrimSpace(body), skillBodyCap)
		if total+len(body) > skillsTotalCap {
			fmt.Fprintf(&b, "\n\n[Skill %s left out: the skills text reached %d KB.]", sk.Name, skillsTotalCap>>10)
			continue
		}
		total += len(body)
		fmt.Fprintf(&b, "\n\n## %s\n%s\n\n%s", sk.Name, sk.Description, body)
		if cut {
			fmt.Fprintf(&b, "\n\n[Skill %s was cut at %d KB.]", sk.Name, skillBodyCap>>10)
		}
	}
	return b.String()
}

func capText(s string, n int) (string, bool) {
	if len(s) <= n {
		return s, false
	}
	for n > 0 && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n], true
}
