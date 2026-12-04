package usecase

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"legos-factory/backend/internal/gate"
	"legos-factory/backend/internal/hub"
	"legos-factory/backend/internal/model"
)

const (
	defaultChatTitle = "New chat"
	chatTitleRunes   = 60
	maxChatMessage   = 32 << 10
	maxChatQuote     = 8 << 10
	maxChatDoc       = 60 << 10
	historyMessages  = 20
	historyRunes     = 24000
	modelListTTL     = 5 * time.Minute
	maxChatTurns     = 4
	chatTurnEstimate = 50_000  // micros reserved per turn, as for a factory agent run
	repoTurnEstimate = 250_000 // a turn that reads the repository: the spike measured $0.08–0.13
)

// ErrDraftFailed means the model did not return a usable work order draft.
var ErrDraftFailed = errors.New("could not draft a work order from this chat")

// permissionWait is how long a writing MCP tool call waits for the user before it is rejected.
var permissionWait = 5 * time.Minute

var chatTurnTimeout = 10 * time.Minute

const maxPermissionInput = 4 << 10

// ErrPermissionNotFound means the request was answered, expired, or never belonged to this chat.
var ErrPermissionNotFound = fmt.Errorf("%w: permission request not found or already answered", model.ErrChatNotFound)

// titleWait is how long a finished reply waits for its generated title.
var titleWait = 5 * time.Second

// ErrChatBusy means the conversation is already answering a message.
var ErrChatBusy = errors.New("this chat is already answering a message")

var (
	// ErrChatSaturated means too many chats are answering at once; retry shortly.
	ErrChatSaturated = errors.New("too many chats are answering right now; try again shortly")
	// ErrChatBudget is a policy refusal: the workspace spending cap does not cover another turn.
	ErrChatBudget = errors.New("budget exhausted; the workspace spending cap does not cover another agent run")
	// ErrChatUnavailable means no harness can run chats read-only.
	ErrChatUnavailable = errors.New("chat is unavailable: no agent runtime can run it read-only; use the ACP harness")
	// ErrChatStopped means the user stopped the active turn.
	ErrChatStopped = errors.New("stopped by user")
)

// Chat runs general conversations with a read-only agent, outside the
// work-order flow. A conversation keeps one harness session while the harness
// can; otherwise (or once the session is gone) each turn replays recent history.
type Chat struct {
	Store ChatStore
	Docs  interface {
		Detail(ctx context.Context, u *model.User, id string) (*KBDetail, error)
	}
	Projects interface {
		Authorize(ctx context.Context, u *model.User, projectID string) error
		Get(ctx context.Context, u *model.User, id string) (*model.Project, error)
	}
	// Runs, MCPServers and DataDir feed the session rail; each may be nil/empty.
	Runs interface {
		RunningByProject(ctx context.Context, projectID string) ([]model.RunningRun, error)
	}
	MCPServers interface {
		List(ctx context.Context) ([]model.MCPServerRec, error)
	}
	DataDir  string
	Settings SettingsReader
	Usage    Budget
	MCP      MCPSelector // nil: chats get no MCP servers
	// Harness is nil when no harness can run chats read-only.
	Harness Harness
	// Runner, when set, picks the harness and account environment for a user's turn (the chat role's agent); Harness is then the fallback for background calls.
	Runner func(ctx context.Context, userID string) (h Harness, env, args []string, err error)
	// Models lists what the harness can run; Default is the "provider/model" auto resolves to.
	Models  func(ctx context.Context) ([]model.ModelInfo, error)
	Default func(ctx context.Context) string
	// ModelKey scopes the model-list cache beyond the user: it changes when the chat account or its model map does.
	ModelKey func(ctx context.Context) string
	// Served names the provider model and host behind a model ref of the chat account; empty for a login account.
	Served func(ctx context.Context, userID, modelRef string) (served, host string)
	// Account names the account serving a user's chat role, for usage records. nil records no account.
	Account func(ctx context.Context, userID string) RunAccount
	// Mail and Gate, when set, run every turn through the mailbox and hold changes that need the user; nil keeps the plain chat.
	Mail MailStore
	Gate ApprovalStore
	// Personas, when set, lets a chat be answered by one of the user's agents.
	Personas interface {
		List(ctx context.Context, u *model.User) ([]model.Persona, error)
		Get(ctx context.Context, u *model.User, id string) (*model.Persona, error)
	}
	// PersonaRunner picks the harness and account environment for an agent; nil keeps the chat role's harness.
	PersonaRunner func(ctx context.Context, userID, harness, account string) (h Harness, env, args []string, err error)
	// PersonaAccount names the account serving an agent, for usage records.
	PersonaAccount func(ctx context.Context, userID, harness, account string) RunAccount
	// HubSessions and HubURL, when both are set, give an agent on a harness that takes HTTP MCP servers one server, the hub, in place of the MCP servers themselves.
	HubSessions interface {
		Issue(ctx context.Context, s hub.Session, ttl time.Duration) (string, error)
		Revoke(ctx context.Context, token string) error
	}
	HubURL string
	// HubTools lists the tools the hub offers an agent, so steps are classed by their discovered read_only.
	HubTools func(ctx context.Context, s hub.Session) ([]hub.Tool, error)
	// Skills, when set, lists an agent's installed skills after its soul.
	Skills interface {
		SkillsPrompt(ctx context.Context, persona model.Persona, withHub bool) string
	}
	// Dir is the empty directory chat agents run in.
	Dir string
	// Repo returns the project's checkout and its HEAD, refreshed first when asked; nil means chats never read code.
	Repo func(ctx context.Context, projectID string, refresh bool) (dir, sha string, err error)
	// RepoFacts is what a new repo session starts from: repository facts and the project's Code Map.
	RepoFacts func(ctx context.Context, projectID, dir string) string
	// RepoDefault is the "provider/model" auto resolves to in a chat that reads its project's code.
	RepoDefault func(ctx context.Context) string
	// Related finds knowledge documents for the related-knowledge panel; nil means none.
	Related interface {
		Related(ctx context.Context, projectID, text string, limit int) ([]model.KBDoc, error)
	}
	// Gen runs one cheap, tool-less model call; nil uses Harness.
	Gen func(ctx context.Context, modelRef, prompt string) (model.AgentResult, error)

	mu       sync.Mutex // busy, turns, ses, perms, allowAll, hubTurns and active
	busy     map[string]bool
	turns    int
	ses      map[string]chatSession
	perms    map[string]chatPerm            // pending permission requests by id
	allowAll map[string]map[string]struct{} // chat id → mcp__server__tool the user allowed for the rest of the chat
	hubTurns map[string]*hubTurn            // the turn running for a (chat, agent), which a hub call is gated by
	active   map[string]*activeTurn         // active turn per chat, for user-initiated stop

	lmu    sync.Mutex              // the model-list cache, never held while fetching
	listed map[string]listedModels // by chat owner: each user's account offers its own models
}

// chatPerm is a writing tool call waiting for the user; answer has room for the one decision.
type chatPerm struct {
	chatID string
	answer chan string
}

type activeTurn struct {
	cancel  context.CancelFunc
	stopped bool
	h       Harness
	sesID   string
}

// chatSession is a kept harness session; sha is set when it reads the project checkout at that commit; mcp fingerprints the MCP selection it started with.
type chatSession struct {
	id, projectID, sha, mcp string
	persona                 string  // the agent's soul and model the session started with
	h                       Harness // the harness holding the session
	hubToken                string  // the hub token the harness holds for this session; revoked when the session ends
	hubExp                  time.Time
}

type ChatModel struct {
	ID         string `json:"id"` // "provider/model"; empty is auto
	Name       string `json:"name"`
	ProviderID string `json:"provider_id"`
	ModelID    string `json:"model_id"`
	Harness    string `json:"harness"`
}

type ChatModels struct {
	Default string      `json:"default"`
	Models  []ChatModel `json:"models"`
}

type ChatKBRef struct {
	ID    string `json:"id"`
	Quote string `json:"quote,omitempty"`
}

type ChatSend struct {
	Content   string     `json:"content"`
	FileIDs   []string   `json:"file_ids"`
	KB        *ChatKBRef `json:"kb"`
	PersonaID string     `json:"persona_id"` // the composer's pick for this message
	IdemKey   string     `json:"idem_key"`
}

// ChatEvent is one step of a streamed turn: "user_message", "repo" when the turn reads
// the project's code, "delta" and "step" as the reply streams, "permission" and "permission_resolved"
// around a writing tool call that needs the user's approval, then exactly one of "done" or "error".
type ChatEvent struct {
	Kind         string
	Text         string
	Message      *model.ChatMessage
	Error        string
	ProjectID    string            // repo
	SHA          string            // repo
	Tools        []model.AgentTool // step
	ReqID        string            // permission, permission_resolved
	Server       string            // permission
	Tool         string            // permission
	Input        string            // permission: the call's input as JSON, cut to maxPermissionInput bytes
	Outcome      string            // permission_resolved: allowed, denied or expired
	PersonaID    string            // route
	Reason       string            // route: picked, thread, greeting order or only agent; permission: why the gate held the call
	Classes      []string          // step: the gate's class of each tool, parallel to Tools
	ApprovalID   string            // permission: set when the call is held as an approval
	Action       string            // permission: the exact action, for the approval card
	TaintSources []string          // permission: outside content the turn has read
}

func (c *Chat) Create(ctx context.Context, u *model.User, title, projectID, modelRef string) (*model.Chat, error) {
	return c.CreateFor(ctx, u, title, projectID, modelRef, "")
}

// CreateFor is Create for a chat that starts with an agent (personaID) answering it.
func (c *Chat) CreateFor(ctx context.Context, u *model.User, title, projectID, modelRef, personaID string) (*model.Chat, error) {
	ctx = WithChatUser(ctx, u.ID)
	if projectID != "" {
		if err := c.Projects.Authorize(ctx, u, projectID); err != nil {
			return nil, err
		}
	}
	if personaID != "" {
		if _, err := c.persona(ctx, u, personaID); err != nil {
			return nil, err
		}
	}
	if err := c.checkModel(ctx, modelRef); err != nil {
		return nil, err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = defaultChatTitle
	}
	idb := make([]byte, 8)
	if _, err := rand.Read(idb); err != nil {
		return nil, err
	}
	now := time.Now()
	ch := &model.Chat{ID: "chat_" + hex.EncodeToString(idb), UserID: u.ID, ProjectID: projectID, Title: truncateRunes(title, 200), Model: modelRef, PersonaID: personaID, CreatedAt: now, UpdatedAt: now}
	if err := c.Store.Create(ctx, ch); err != nil {
		return nil, err
	}
	return ch, nil
}

func (c *Chat) List(ctx context.Context, u *model.User) ([]model.Chat, error) {
	return c.Store.List(ctx, u.ID)
}

// own loads a chat, answering not-found for another user's chat.
func (c *Chat) own(ctx context.Context, u *model.User, id string) (*model.Chat, error) {
	ch, err := c.Store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if ch.UserID != u.ID {
		return nil, model.ErrChatNotFound
	}
	return ch, nil
}

func (c *Chat) Get(ctx context.Context, u *model.User, id string) (*model.Chat, error) {
	return c.own(ctx, u, id)
}

// Update renames a chat, changes its model and/or its project ("" clears it); nil leaves a field alone.
func (c *Chat) Update(ctx context.Context, u *model.User, id string, title, modelRef, projectID *string) (*model.Chat, error) {
	ctx = WithChatUser(ctx, u.ID)
	if _, err := c.own(ctx, u, id); err != nil {
		return nil, err
	}
	if !c.lock(id) {
		return nil, ErrChatBusy
	}
	defer c.unlock(id)
	ch, err := c.own(ctx, u, id)
	if err != nil {
		return nil, err
	}
	if projectID != nil && *projectID != "" && *projectID != ch.ProjectID {
		if err := c.Projects.Authorize(ctx, u, *projectID); err != nil {
			return nil, err
		}
	}
	if title != nil {
		t := strings.TrimSpace(*title)
		if t == "" {
			return nil, fmt.Errorf("%w: title is required", ErrInvalid)
		}
		ch.Title = truncateRunes(t, 200)
	}
	if modelRef != nil && *modelRef != ch.Model {
		if err := c.checkModel(ctx, *modelRef); err != nil {
			return nil, err
		}
		ch.Model = *modelRef
		c.forget(id) // the harness keeps its model for a session's lifetime
	}
	if err := c.Store.Update(ctx, id, ch.Title, ch.Model); err != nil {
		return nil, err
	}
	if projectID != nil && *projectID != ch.ProjectID {
		if err := c.Store.SetProject(ctx, id, *projectID); err != nil {
			return nil, err
		}
		c.forget(id) // the session reads the old project's checkout, or none
	}
	return c.Store.Get(ctx, id)
}

// SetPersona makes personaID ("" clears it) the agent that answers the chat.
func (c *Chat) SetPersona(ctx context.Context, u *model.User, id, personaID string) (*model.Chat, error) {
	if _, err := c.own(ctx, u, id); err != nil {
		return nil, err
	}
	if personaID != "" {
		if _, err := c.persona(ctx, u, personaID); err != nil {
			return nil, err
		}
	}
	if !c.lock(id) {
		return nil, ErrChatBusy
	}
	defer c.unlock(id)
	if err := c.Store.SetPersona(ctx, id, personaID); err != nil {
		return nil, err
	}
	c.forget(id) // the session started with the old agent's soul
	return c.Store.Get(ctx, id)
}

func (c *Chat) persona(ctx context.Context, u *model.User, id string) (*model.Persona, error) {
	if c.Personas == nil {
		return nil, fmt.Errorf("%w: agents are not available", ErrInvalid)
	}
	return c.Personas.Get(ctx, u, id)
}

// route picks the agent that answers: the explicit pick, the chat's own agent, else the lowest greeting rank. nil means no agent, the legacy chat.
func (c *Chat) route(ctx context.Context, u *model.User, ch *model.Chat, explicit string) (*model.Persona, string, error) {
	if c.Personas == nil {
		return nil, "", nil
	}
	if explicit != "" {
		p, err := c.Personas.Get(ctx, u, explicit)
		return p, "picked", err
	}
	if ch.PersonaID != "" {
		p, err := c.Personas.Get(ctx, u, ch.PersonaID)
		if err == nil {
			return p, "thread", nil
		}
		if !errors.Is(err, model.ErrPersonaNotFound) {
			return nil, "", err
		}
	}
	ps, err := c.Personas.List(ctx, u)
	if err != nil || len(ps) == 0 {
		return nil, "", err
	}
	if len(ps) == 1 {
		return &ps[0], "only agent", nil
	}
	return &ps[0], "greeting order", nil
}

func (c *Chat) Delete(ctx context.Context, u *model.User, id string) error {
	if _, err := c.own(ctx, u, id); err != nil {
		return err
	}
	if !c.lock(id) {
		return ErrChatBusy
	}
	defer c.unlock(id)
	c.forget(id)
	c.mu.Lock()
	delete(c.allowAll, id)
	c.mu.Unlock()
	if err := c.Store.Delete(ctx, id); err != nil {
		return err
	}
	c.removeChatFiles(id)
	return nil
}

// Stop cancels the active turn for the user's chat, if any.
func (c *Chat) Stop(ctx context.Context, u *model.User, id string) error {
	if _, err := c.own(ctx, u, id); err != nil {
		return err
	}
	c.mu.Lock()
	at := c.active[id]
	if at == nil {
		c.mu.Unlock()
		return nil
	}
	at.stopped = true
	cancel, h, sesID := at.cancel, at.h, at.sesID
	c.mu.Unlock()
	cancel()
	if h != nil && sesID != "" {
		_ = h.Cancel(ctx, sesID)
	}
	return nil
}

// StopAll cancels every active turn so shutdown does not wait on running agents.
func (c *Chat) StopAll(ctx context.Context) {
	c.mu.Lock()
	turns := make([]*activeTurn, 0, len(c.active))
	for _, at := range c.active {
		at.stopped = true
		turns = append(turns, at)
	}
	c.mu.Unlock()
	for _, at := range turns {
		at.cancel()
		c.mu.Lock()
		h, sesID := at.h, at.sesID
		c.mu.Unlock()
		if h != nil && sesID != "" {
			_ = h.Cancel(ctx, sesID)
		}
	}
}

func (c *Chat) setActiveTurn(id string, at *activeTurn) {
	c.mu.Lock()
	if c.active == nil {
		c.active = map[string]*activeTurn{}
	}
	c.active[id] = at
	c.mu.Unlock()
}

func (c *Chat) clearActiveTurn(id string, at *activeTurn) {
	c.mu.Lock()
	if c.active[id] == at {
		delete(c.active, id)
	}
	c.mu.Unlock()
}

func (c *Chat) bindActiveSession(at *activeTurn, h Harness, sesID string) bool {
	if at == nil {
		return false
	}
	c.mu.Lock()
	at.h, at.sesID = h, sesID
	stopped := at.stopped
	c.mu.Unlock()
	return stopped
}

func (c *Chat) turnStopped(at *activeTurn) bool {
	if at == nil {
		return false
	}
	c.mu.Lock()
	stopped := at.stopped
	c.mu.Unlock()
	return stopped
}

// AnswerPermission settles a pending writing tool call of the user's chat; decision is allow, allow_all or deny.
func (c *Chat) AnswerPermission(ctx context.Context, u *model.User, chatID, reqID, decision string) error {
	if decision != "allow" && decision != "allow_all" && decision != "deny" {
		return fmt.Errorf("%w: decision must be allow, allow_all or deny", ErrInvalid)
	}
	if _, err := c.own(ctx, u, chatID); err != nil {
		return err
	}
	c.mu.Lock()
	p, ok := c.perms[reqID]
	if !ok || p.chatID != chatID {
		c.mu.Unlock()
		return ErrPermissionNotFound
	}
	delete(c.perms, reqID)
	c.mu.Unlock()
	p.answer <- decision
	return nil
}

// askUser parks a writing tool call until the user answers, the turn ends, or permissionWait passes; only an explicit allow lets it run.
func (c *Chat) askUser(ctx, turn context.Context, gone <-chan struct{}, chatID string, req model.PermissionRequest, announced func(), emit func(ChatEvent), held *heldCall) bool {
	name := mcpToolName(req.Server, req.Tool)
	c.mu.Lock()
	_, always := c.allowAll[chatID][name]
	c.mu.Unlock()
	if always && held == nil {
		return true
	}
	idb := make([]byte, 8)
	if _, err := rand.Read(idb); err != nil {
		return false
	}
	id := "perm_" + hex.EncodeToString(idb)
	p := chatPerm{chatID: chatID, answer: make(chan string, 1)}
	c.mu.Lock()
	if c.perms == nil {
		c.perms = map[string]chatPerm{}
	}
	c.perms[id] = p
	c.mu.Unlock()
	input, _ := json.Marshal(req.Input)
	ev := ChatEvent{Kind: "permission", ReqID: id, Server: req.Server, Tool: req.Tool, Input: truncateBytes(string(input), maxPermissionInput)}
	if held != nil {
		sources := held.g.snapshot().Sources
		ap := &gate.Approval{ID: id, DeliveryID: held.g.delivery.ID, ThreadID: chatID, PersonaID: held.g.persona.ID,
			Action: gate.Action(req.Server, req.Tool, req.Input), Server: req.Server, Tool: req.Tool, Input: ev.Input,
			Class: held.class, Reason: held.reason, TaintSources: sources}
		bg := context.WithoutCancel(turn)
		if err := c.Gate.Create(bg, ap); err != nil {
			c.mu.Lock()
			delete(c.perms, id)
			c.mu.Unlock()
			return false
		}
		_ = c.Mail.Hold(bg, held.g.delivery.ID)
		ev.ApprovalID, ev.Action, ev.Reason, ev.TaintSources = id, ap.Action, held.reason, sources
		if ev.TaintSources == nil {
			ev.TaintSources = []string{}
		}
	}
	announced()
	emit(ev)

	timer := time.NewTimer(permissionWait)
	defer timer.Stop()
	var decision string
	select {
	case decision = <-p.answer:
	case <-ctx.Done():
	case <-turn.Done():
	case <-gone:
	case <-timer.C:
	}
	if decision == "" {
		c.mu.Lock()
		_, pending := c.perms[id]
		delete(c.perms, id)
		c.mu.Unlock()
		if !pending {
			decision = <-p.answer // answered in the same instant
		}
	}
	allowed := decision == "allow" || decision == "allow_all"
	if decision == "allow_all" && req.Server != model.RepoToolServer && held == nil { // shell and edits are approved one call at a time
		c.mu.Lock()
		if c.allowAll == nil {
			c.allowAll = map[string]map[string]struct{}{}
		}
		if c.allowAll[chatID] == nil {
			c.allowAll[chatID] = map[string]struct{}{}
		}
		c.allowAll[chatID][name] = struct{}{}
		c.mu.Unlock()
	}
	outcome := "expired"
	switch {
	case allowed:
		outcome = "allowed"
	case decision == "deny":
		outcome = "denied"
	}
	if held != nil {
		bg := context.WithoutCancel(turn)
		if outcome == "expired" {
			_ = c.Gate.Expire(bg, id)
		} else {
			_ = c.Gate.Decide(bg, id, allowed)
		}
		_ = c.Mail.Resume(bg, held.g.delivery.ID)
		if allowed && gate.IsChange(held.class) {
			_ = c.Mail.MarkActed(bg, held.g.delivery.ID)
		}
	}
	emit(ChatEvent{Kind: "permission_resolved", ReqID: id, Outcome: outcome})
	return allowed
}

func (c *Chat) Messages(ctx context.Context, u *model.User, id string) ([]model.ChatMessage, error) {
	if _, err := c.own(ctx, u, id); err != nil {
		return nil, err
	}
	return c.Store.Messages(ctx, id)
}

// ModelList is the picker: an auto entry, then the models the harness runs,
// narrowed to the workspace's allowed list when one is set.
func (c *Chat) ModelList(ctx context.Context) (*ChatModels, error) {
	out := &ChatModels{Models: []ChatModel{{Name: "Auto (default)"}}}
	if c.Default != nil {
		out.Default = c.Default(ctx)
	}
	if c.Models == nil {
		return out, nil
	}
	infos, err := c.listModels(ctx)
	if err != nil {
		return nil, err
	}
	allowed := c.allowedModels(ctx)
	for _, m := range infos {
		id := m.ProviderID + "/" + m.ModelID
		if len(allowed) > 0 && !allowed[id] {
			continue
		}
		out.Models = append(out.Models, ChatModel{ID: id, Name: m.Name, ProviderID: m.ProviderID, ModelID: m.ModelID, Harness: m.Harness})
	}
	return out, nil
}

// allowedModels is the workspace's allowed list as a set; empty means no restriction.
func (c *Chat) allowedModels(ctx context.Context) map[string]bool {
	allowed := map[string]bool{}
	if c.Settings != nil {
		if s, err := c.Settings.Get(ctx); err == nil {
			for _, a := range s.AllowedModels {
				if a = strings.TrimSpace(a); a != "" {
					allowed[a] = true
				}
			}
		}
	}
	return allowed
}

func (c *Chat) listModels(ctx context.Context) ([]model.ModelInfo, error) {
	user := ChatUser(ctx)
	if c.ModelKey != nil {
		user += "\x00" + c.ModelKey(ctx)
	}
	c.lmu.Lock()
	if l, ok := c.listed[user]; ok && time.Since(l.at) < modelListTTL {
		defer c.lmu.Unlock()
		return l.models, nil
	}
	c.lmu.Unlock()
	infos, err := c.Models(ctx)
	if err != nil {
		return nil, err
	}
	c.lmu.Lock()
	if c.listed == nil {
		c.listed = map[string]listedModels{}
	}
	c.listed[user] = listedModels{models: infos, at: time.Now()}
	c.lmu.Unlock()
	return infos, nil
}

func (c *Chat) checkModel(ctx context.Context, ref string) error {
	if ref == "" {
		return nil
	}
	list, err := c.ModelList(ctx)
	if err != nil {
		return fmt.Errorf("%w: the model list is unavailable, so %q cannot be checked", ErrInvalid, ref)
	}
	for _, m := range list.Models {
		if m.ID == ref {
			return nil
		}
	}
	return fmt.Errorf("%w: model %q is not available; pick one from /chat/models", ErrInvalid, ref)
}

func (c *Chat) lock(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.busy[id] {
		return false
	}
	if c.busy == nil {
		c.busy = map[string]bool{}
	}
	c.busy[id] = true
	return true
}

// startTurn claims a slot among the few chat turns allowed to run at once.
func (c *Chat) startTurn() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.turns >= maxChatTurns {
		return false
	}
	c.turns++
	return true
}

func (c *Chat) endTurn() {
	c.mu.Lock()
	c.turns--
	c.mu.Unlock()
}

func (c *Chat) unlock(id string) {
	c.mu.Lock()
	delete(c.busy, id)
	c.mu.Unlock()
}

// forget ends the chat's kept harness session, if any.
func (c *Chat) forget(id string) {
	c.mu.Lock()
	s, ok := c.ses[id]
	delete(c.ses, id)
	c.mu.Unlock()
	h := s.h
	if h == nil {
		h = c.Harness
	}
	if sh, can := h.(SessionHarness); ok && can {
		sh.Close(s.id)
	}
	if s.hubToken != "" {
		_ = c.HubSessions.Revoke(context.Background(), s.hubToken)
	}
}

// Send validates and stores the user's message, then answers it, reporting
// progress through emit. It returns an error only before anything is stored;
// from then on every outcome, including a failed reply, ends in a "done" or
// "error" event. The turn runs to completion even if the caller goes away, and
// emit is never called after the terminal event.
func (c *Chat) Send(ctx context.Context, u *model.User, id string, in ChatSend, emit func(ChatEvent)) error {
	ctx = WithChatUser(ctx, u.ID)
	if _, err := c.own(ctx, u, id); err != nil {
		return err
	}
	if c.Harness == nil {
		return ErrChatUnavailable
	}
	if c.Mail != nil && in.IdemKey != "" {
		if dup, err := c.Mail.ByIdem(ctx, id, in.IdemKey); err != nil {
			return err
		} else if dup != nil {
			emit(ChatEvent{Kind: "duplicate", Outcome: string(dup.State)})
			return nil
		}
	}
	prompt, atts, err := c.compose(ctx, u, in)
	if err != nil {
		return err
	}
	if !c.lock(id) {
		return ErrChatBusy
	}
	defer c.unlock(id)
	ch, err := c.own(ctx, u, id) // fresh: a model change cannot interleave once the chat is locked
	if err != nil {
		return err
	}
	if ch.ProjectID != "" && c.Projects.Authorize(ctx, u, ch.ProjectID) != nil {
		ch.ProjectID = ""
		c.forget(id)
	}
	persona, reason, err := c.route(ctx, u, ch, in.PersonaID)
	if err != nil {
		return err
	}
	tch := ch // the chat as this turn runs it: an agent's model replaces the chat's
	if persona != nil {
		if persona.Model != "" {
			cp := *ch
			cp.Model = persona.Model
			tch = &cp
		}
	}
	if allowed := c.allowedModels(ctx); tch.Model != "" && len(allowed) > 0 && !allowed[tch.Model] {
		return fmt.Errorf("%w: model %q is no longer allowed; pick another one for this chat", ErrInvalid, tch.Model)
	}
	recs, files, err := c.sendFiles(ctx, u, id, in.FileIDs)
	if err != nil {
		return err
	}
	for _, f := range recs {
		atts = append(atts, model.ChatAttachment{Kind: f.Kind, Name: f.Name, Size: f.Size, FileID: f.ID, MediaType: f.MediaType})
	}
	if !c.startTurn() {
		return ErrChatSaturated
	}
	defer c.endTurn()
	if c.Usage != nil {
		estimate := int64(chatTurnEstimate)
		if c.repoChat(ch) {
			estimate = repoTurnEstimate
		}
		release, ok := c.Usage.Reserve(estimate)
		if !ok {
			return ErrChatBudget
		}
		defer release(0)
	}

	gone := ctx.Done() // the caller left; a pending ask ends, the turn itself keeps running
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), chatTurnTimeout)
	defer cancel()
	at := &activeTurn{cancel: cancel}
	c.setActiveTurn(id, at)
	defer c.clearActiveTurn(id, at)
	var g *turnGate
	delivErr := errors.New("turn did not finish")
	if c.Mail != nil {
		d, dup, err := c.beginDelivery(ctx, u, id, in, persona)
		if err != nil {
			return err
		}
		if dup != nil {
			emit(ChatEvent{Kind: "duplicate", Outcome: string(dup.State)})
			return nil
		}
		g = &turnGate{delivery: d, persona: persona}
		defer func() {
			bg := context.WithoutCancel(ctx) // the turn's deadline must not strand the lane
			if delivErr == nil {
				_ = c.Mail.Complete(bg, d.ID)
			} else {
				_ = c.Mail.Fail(bg, d.ID, delivErr.Error())
			}
		}()
	}
	if persona != nil && persona.ID != ch.PersonaID {
		if err := c.Store.SetPersona(ctx, id, persona.ID); err != nil {
			return err
		}
		c.forget(id) // a kept session started with another soul
	}
	history, err := c.Store.Messages(ctx, id)
	if err != nil {
		return err
	}
	um := &model.ChatMessage{ChatID: id, Role: "user", Content: strings.TrimSpace(in.Content), Attachments: atts, CreatedAt: time.Now()}
	fileIDs := make([]string, len(recs))
	for i, f := range recs {
		fileIDs[i] = f.ID
	}
	if err := c.Store.AddMessageFiles(ctx, um, fileIDs); err != nil {
		if errors.Is(err, model.ErrChatFilesUnavailable) {
			return fmt.Errorf("%w: %s; upload it again", ErrInvalid, err)
		}
		return err
	}
	var titled <-chan string
	var fallback string
	if len(history) == 0 && ch.Title == defaultChatTitle {
		fallback = fallbackTitle(um.Content)
		if fallback == "" {
			fallback = defaultChatTitle
		}
		_ = c.Store.Rename(ctx, id, fallback)
		titled = c.generateTitle(ctx, u, ch, um.Content, fallback)
	}

	// the harness calls onText from its own goroutine; once finished is set
	// nothing more reaches emit, so a late chunk cannot race the terminal event
	var mu sync.Mutex
	finished := false
	var streamed strings.Builder
	var steps []model.ChatStep
	send := func(ev ChatEvent) {
		mu.Lock()
		defer mu.Unlock()
		if finished {
			return
		}
		if ev.Kind == "step" {
			for i, t := range ev.Tools {
				st := model.ChatStep{Name: t.Name, Target: t.Target, Failed: t.Failed}
				if i < len(ev.Classes) {
					st.Class = ev.Classes[i]
				}
				steps = append(steps, st)
			}
		}
		emit(ev)
	}
	finish := func(ev ChatEvent) {
		mu.Lock()
		defer mu.Unlock()
		finished = true
		emit(ev)
	}
	partial := func() string {
		mu.Lock()
		defer mu.Unlock()
		return streamed.String()
	}
	collectedSteps := func() []model.ChatStep {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(steps)
	}
	send(ChatEvent{Kind: "user_message", Message: um})
	personaID := ""
	acctFn := c.Account
	if persona != nil {
		personaID = persona.ID
		send(ChatEvent{Kind: "route", PersonaID: persona.ID, Reason: reason})
		if c.PersonaAccount != nil {
			acctFn = func(ctx context.Context, userID string) RunAccount {
				return c.PersonaAccount(ctx, userID, persona.Harness, persona.Account)
			}
		}
	}
	var acct RunAccount
	if acctFn != nil {
		acct = acctFn(ctx, ch.UserID)
	}
	res, info, err := c.answer(ctx, gone, at, tch, persona, history, prompt, files, func(t string) {
		mu.Lock()
		defer mu.Unlock()
		if finished {
			return
		}
		streamed.WriteString(t)
		emit(ChatEvent{Kind: "delta", Text: t})
	}, send, g)
	stopped := c.turnStopped(at)
	if stopped {
		c.forget(id)
		err = ErrChatStopped
	}
	delivErr = err
	bg := context.WithoutCancel(ctx)
	_ = c.Store.Touch(bg, id)
	if c.Usage != nil && (res.TokensIn != 0 || res.TokensOut != 0 || res.CostMicros != 0) {
		provider, modelID := SplitModelRef(c.resolve(bg, tch))
		rec := model.UsageRecord{
			UserID: u.ID, Role: string(model.AgentChat), Provider: provider, Model: modelID,
			TokensIn: res.TokensIn, TokensOut: res.TokensOut, CacheRead: res.CacheRead, CacheWrite: res.CacheWrite,
			CostMicros: res.CostMicros, Source: res.CostSource,
		}
		acct.Stamp(&rec)
		_ = c.Usage.Record(bg, rec)
	}
	if titled != nil {
		var expired <-chan time.Time
		if err == nil {
			expired = time.After(titleWait)
		} else {
			e := make(chan time.Time)
			close(e)
			expired = e
		}
		var t string
		select {
		case t = <-titled:
		default:
			select {
			case t = <-titled:
			case <-expired:
				t = fallback
			}
		}
		if t != "" {
			send(ChatEvent{Kind: "title", Text: t})
		}
	}
	am := &model.ChatMessage{ChatID: id, Role: "assistant", PersonaID: personaID, Attachments: []model.ChatAttachment{}, Steps: collectedSteps(), CreatedAt: time.Now()}
	am.Usage = info.usage(c.resolve(bg, tch), res)
	if acctFn != nil {
		_, id := SplitModelRef(am.Usage.Model)
		if acct.Models != nil {
			am.Usage.ServedModel = acct.Models.get(modelFamily(id))
		}
		am.Usage.ProviderHost = acct.Host
		if acct.Host != "" {
			am.Usage.CostMicros = 0
		}
	} else if c.Served != nil {
		am.Usage.ServedModel, am.Usage.ProviderHost = c.Served(bg, ch.UserID, am.Usage.Model)
	}
	if err != nil {
		am.Content, am.Error = partial(), err.Error()
		if stopped && am.Content == "" && res.Text != "" {
			am.Content = res.Text
		}
		if errors.Is(err, model.ErrToolCallAsText) {
			am.Content = ""
		}
		_ = c.Store.AddMessage(bg, am)
		finish(ChatEvent{Kind: "error", Message: am, Error: am.Error})
		return nil
	}
	am.Content = res.Text
	if err := c.Store.AddMessage(bg, am); err != nil {
		am.Error = "reply could not be saved: " + err.Error()
		delivErr = err
		finish(ChatEvent{Kind: "error", Message: am, Error: am.Error})
		return nil
	}
	finish(ChatEvent{Kind: "done", Message: am})
	return nil
}

func (c *Chat) resolve(ctx context.Context, ch *model.Chat) string {
	if ch.Model != "" {
		return ch.Model
	}
	if c.repoChat(ch) && c.RepoDefault != nil {
		return c.RepoDefault(ctx)
	}
	if c.Default == nil {
		return ""
	}
	return c.Default(ctx)
}

// repoChat reports whether ch's turns read its project's code.
func (c *Chat) repoChat(ch *model.Chat) bool { return ch.ProjectID != "" && c.Repo != nil }

// readableProject is the project whose checkout ch's turns read, or "".
func (c *Chat) readableProject(ch *model.Chat) string {
	if c.repoChat(ch) {
		return ch.ProjectID
	}
	return ""
}

// otherKeeps reports whether another chat has a kept session on ch's project, whose files a refresh would shift.
func (c *Chat) otherKeeps(ch *model.Chat) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, s := range c.ses {
		if id != ch.ID && s.projectID == ch.ProjectID {
			return true
		}
	}
	return false
}

// answer runs one turn; emit (guarded like onText) receives the "repo" and "step" events.
func (c *Chat) answer(ctx context.Context, gone <-chan struct{}, at *activeTurn, ch *model.Chat, persona *model.Persona, history []model.ChatMessage, turn string, files []model.AgentAttachment, onText func(string), emit func(ChatEvent), g *turnGate) (model.AgentResult, *turnInfo, error) {
	info := &turnInfo{}
	for _, f := range files {
		info.attachBytes += len(f.Data)
	}
	if err := os.MkdirAll(c.Dir, 0o755); err != nil {
		return model.AgentResult{}, info, err
	}
	provider, modelID := SplitModelRef(c.resolve(ctx, ch))
	req := model.AgentRequest{Role: model.AgentChat, ProviderID: provider, ModelID: modelID, WorkspaceDir: c.Dir, Attachments: files}
	// the repo event must reach the browser before the first delta or step, which the harness may send before Start returns
	var cur chatSession
	defer func() { info.sha, info.project = cur.sha, cur.projectID }()
	var announce sync.Once
	announced := func() {
		announce.Do(func() {
			if cur.sha != "" {
				emit(ChatEvent{Kind: "repo", ProjectID: cur.projectID, SHA: cur.sha})
			}
		})
	}
	req.OnText = func(t string) { announced(); onText(t) }
	req.OnStep = func(s model.AgentStep) {
		announced()
		info.countCalls(s.Tools)
		ev := ChatEvent{Kind: "step", Tools: s.Tools}
		if g != nil {
			ev.Classes = c.observeStep(ctx, g, s.Tools)
		}
		emit(ev)
	}
	req.OnPermission = func(hctx context.Context, p model.PermissionRequest) bool {
		if p.Server == model.RepoToolServer && repoShellReadOnly(p) {
			return true
		}
		switch {
		case g == nil:
			return c.askUser(hctx, ctx, gone, ch.ID, p, announced, emit, nil)
		case g.persona == nil:
			ok := c.askUser(hctx, ctx, gone, ch.ID, p, announced, emit, nil)
			if ok && gate.IsChange(gate.Classify(p.Server, p.Tool, p.Input)) {
				_ = c.Mail.MarkActed(context.WithoutCancel(ctx), g.delivery.ID)
			}
			return ok
		}
		return c.gatedPermission(hctx, ctx, gone, ch.ID, g, p, announced, emit)
	}
	h, env, args := c.Harness, []string(nil), []string(nil)
	if c.Runner != nil {
		var err error
		if h, env, args, err = c.Runner(ctx, ch.UserID); err != nil {
			return model.AgentResult{}, info, err
		}
	}
	soul, fingerprint := "", ""
	if persona != nil {
		soul, fingerprint = persona.Soul+"\n\n", persona.ID+"\x00"+persona.Harness+"\x00"+persona.Model+"\x00"+persona.Soul
		if c.PersonaRunner != nil {
			var err error
			if h, env, args, err = c.PersonaRunner(ctx, ch.UserID, persona.Harness, persona.Account); err != nil {
				return model.AgentResult{}, info, err
			}
		}
	}
	req.Env, req.Args = env, args
	useHub := g != nil && g.persona != nil && c.HubSessions != nil && c.HubURL != "" && harnessTakesHTTPMCP(ctx, h)
	if persona != nil && c.Skills != nil {
		if sp := c.Skills.SkillsPrompt(ctx, *persona, useHub); sp != "" {
			soul, fingerprint = soul+sp+"\n\n", fingerprint+"\x00"+sp
		}
	}
	sh, canKeep := h.(SessionHarness)
	var sel model.MCPSelection
	if c.MCP != nil && harnessTakesMCP(h) {
		sel, _ = c.MCP.Selection(ctx, model.AgentChat)
		if c.Settings != nil {
			if st, err := c.Settings.Get(ctx); err == nil && st.ChatReadOnly() {
				sel = readOnlySelection(sel)
			}
		}
	}
	if g != nil && g.persona != nil {
		sel = gateSelection(g, sel, g.persona.MCPAllow)
	}
	mcp := mcpFingerprint(model.AgentRequest{MCP: sel.Servers, MCPAllow: sel.Allow, MCPDeny: sel.Deny, MCPAsk: sel.Ask})
	hubToken, hubKept := "", false
	if useHub {
		mcp = "hub"
		g.userAsk = nil
		g.hubRO = map[string]bool{}
		if c.HubTools != nil {
			if tools, err := c.HubTools(ctx, hub.Session{UserID: ch.UserID, PersonaID: g.persona.ID, ChatID: ch.ID}); err == nil {
				for _, t := range tools {
					g.hubRO[t.Name] = t.ReadOnly
				}
			}
		}
		ht := &hubTurn{ctx: ctx, gone: gone, chatID: ch.ID, g: g, announced: announced, emit: emit}
		c.setHubTurn(ch.ID, g.persona.ID, ht)
		defer c.clearHubTurn(ch.ID, g.persona.ID, ht)
		defer func() {
			if hubToken != "" && !hubKept {
				_ = c.HubSessions.Revoke(context.WithoutCancel(ctx), hubToken)
			}
		}()
	} else if len(sel.Servers) > 0 {
		info.mcpBytes = sel.Bytes
	}

	var ses model.AgentSession
	if canKeep {
		c.mu.Lock()
		kept, ok := c.ses[ch.ID]
		c.mu.Unlock()
		if ok && (kept.projectID != c.readableProject(ch) || kept.mcp != mcp || kept.persona != fingerprint || kept.h != h || (useHub && hubTokenStale(kept.hubExp))) {
			c.forget(ch.ID)
			c.mu.Lock()
			delete(c.allowAll, ch.ID)
			c.mu.Unlock()
			ok = false
		}
		if ok {
			cur = kept
			hubToken, hubKept = kept.hubToken, true
			req.Prompt = turn
			var err error
			ses, err = sh.Continue(ctx, cur.id, req)
			if errors.Is(err, model.ErrAgentSessionNotFound) {
				c.forget(ch.ID)
				ses, hubToken, hubKept = nil, "", false
			} else if err != nil {
				c.forget(ch.ID)
				return model.AgentResult{}, info, err
			}
			info.promptBytes = len(req.Prompt)
		}
	}
	keep := canKeep
	if ses == nil {
		cur = chatSession{}
		preamble, seed := chatPreamble, ""
		if c.repoChat(ch) {
			dir, sha, err := c.Repo(ctx, ch.ProjectID, !c.otherKeeps(ch))
			if err != nil {
				preamble += chatRepoUnreadable
				keep = false // the next turn tries the checkout again
			} else {
				cur = chatSession{projectID: ch.ProjectID, sha: sha}
				req.WorkspaceDir, req.RepoAccess, preamble = dir, true, chatRepoPreamble
				if c.RepoFacts != nil {
					if f := strings.TrimSpace(c.RepoFacts(ctx, ch.ProjectID, dir)); f != "" {
						seed = f + "\n\n"
					}
				}
			}
		}
		if useHub {
			var err error
			if hubToken, err = c.HubSessions.Issue(ctx, hub.Session{UserID: ch.UserID, PersonaID: g.persona.ID, ChatID: ch.ID}, hubTokenTTL); err != nil {
				return model.AgentResult{}, info, err
			}
			req.MCP = []model.MCPServer{{Name: hubServerName, Transport: model.MCPHTTP, URL: c.HubURL, Secret: map[string]string{"Authorization": "Bearer " + hubToken}}}
			req.MCPHub = true
			req.MCPAllow = []string{"mcp__" + hubServerName}
		} else {
			applySelection(&req, sel)
		}
		replays := c.replayFiles(ch.ID, history, min(chatReplayBudget, maxChatMessageBytes-info.attachBytes))
		for _, f := range replays {
			info.attachBytes += len(f.Data)
		}
		req.Attachments = append(replays, files...)
		req.Prompt = soul + preamble + seed + replayNote(replays) + historyText(history) + turn
		req.Keep = keep
		info.newSession, info.promptBytes, info.factsBytes = true, len(req.Prompt), len(seed)
		var err error
		if ses, err = h.Start(ctx, req); err != nil {
			return model.AgentResult{}, info, err
		}
	}
	announced()
	if c.bindActiveSession(at, h, ses.ID()) {
		_ = h.Cancel(context.Background(), ses.ID())
	}
	res, err := h.Result(ctx, ses.ID())
	if err != nil {
		c.forget(ch.ID)
		return res, info, err
	}
	if keep {
		c.mu.Lock()
		if c.ses == nil {
			c.ses = map[string]chatSession{}
		}
		kept := chatSession{id: ses.ID(), projectID: cur.projectID, sha: cur.sha, mcp: mcp, persona: fingerprint, h: h, hubToken: hubToken, hubExp: cur.hubExp}
		if hubToken != "" && cur.hubToken == "" {
			kept.hubExp = time.Now().Add(hubTokenTTL)
		}
		c.ses[ch.ID] = kept
		hubKept = true
		c.mu.Unlock()
	}
	return res, info, nil
}

const chatMCPNote = "You may call the MCP tools you are offered; those that change something ask the user to approve each call, and a refused MCP call means the user said no. A refused file read was refused by the app, not the user. " +
	"When a tool result is saved to a file because it is too large, read that file in parts: search it for the sections you need, then read those ranges. " +
	"To review a pull request, start from its list of changed files and line counts, skip generated and vendored files (lockfiles, vendor/, generated JSON such as dashboards, snapshots), and read only the diffs that matter.\n\n"

const chatTone = "Talk like a helpful colleague: lead with the answer, plain and short. Never mention plan mode, sandboxing or other internal mechanics; if something needs a write, offer it only when one of your tools can do it. Add at most one short caveat, only when it changes the conclusion, and do not end with lists of what you did not check. Suggest a next step in a sentence when useful, not a menu.\n\n"

const chatPreamble = "You are an assistant in the Legos factory app, in a general conversation. You cannot run commands or change local files; answer from what you know, the context you are given and the MCP tools you are offered. " + chatMCPNote + chatTone

const chatRepoUnreadable = "This chat is bound to a project, but its repository could not be read for this conversation; tell the user so before you answer.\n\n"

const chatRepoPreamble = "You are an assistant in the Legos factory app, in a conversation about this project. Your working directory is the project's own folder, exactly as it is on disk now (current branch, uncommitted changes included): you may read and search it, and you should whenever a question is about the code. Cite every claim about the code as path:line. Read-only commands (git status/log/diff, go test, ls, cat, grep and similar) run on their own; any other command and any change to a file waits for the user's approval, so do not change files unless asked to, and if the user denies a call, do not retry it. The MCP tools you are offered are the only other way to act. When you describe code you have not read, say so.\n\n" + chatMCPNote + chatTone

// RepoFacts is Chat.RepoFacts: the checkout's repository facts, then the project's Code Map lines.
func (f *Factory) RepoFacts(ctx context.Context, projectID, dir string) string {
	facts := repoFacts(ctx, dir)
	if f.KB == nil || f.KB.Bundle == nil {
		return facts
	}
	lines := f.readCodeMap(projectID)
	if len(lines) == 0 {
		return facts
	}
	var b strings.Builder
	b.WriteString(facts + "\nCode Map (facts agents verified in merged work orders, as `path:line @commit — claim`; a line may be out of date, the code wins):\n")
	for _, cf := range lines {
		b.WriteString(mapLine(cf) + "\n")
	}
	return b.String()
}

// historyText replays the recent turns for an agent that has no memory of them.
func historyText(history []model.ChatMessage) string {
	if len(history) > historyMessages {
		history = history[len(history)-historyMessages:]
	}
	var lines []string
	total := 0
	for i := len(history) - 1; i >= 0; i-- {
		m := history[i]
		if m.Content == "" {
			continue
		}
		who := "User"
		if m.Role == "assistant" {
			who = "Assistant"
		}
		line := who + ": " + truncateRunes(m.Content, 4000)
		for _, a := range m.Attachments {
			line += fmt.Sprintf("\n(attached %s: %s)", a.Kind, a.Name)
		}
		if total += utf8.RuneCountInString(line); total > historyRunes {
			break
		}
		lines = append([]string{line}, lines...)
	}
	if len(lines) == 0 {
		return ""
	}
	return "Earlier in this conversation:\n" + strings.Join(lines, "\n") + "\n\n"
}

// compose validates the message and builds this turn's prompt: knowledge
// context, then the question. Uploaded files travel separately, as attachments.
func (c *Chat) compose(ctx context.Context, u *model.User, in ChatSend) (string, []model.ChatAttachment, error) {
	content := strings.TrimSpace(in.Content)
	if content == "" {
		return "", nil, fmt.Errorf("%w: content is required", ErrInvalid)
	}
	if len(content) > maxChatMessage {
		return "", nil, fmt.Errorf("%w: message is over %d KB", ErrInvalid, maxChatMessage>>10)
	}
	if len(in.FileIDs) > maxChatMessageFiles {
		return "", nil, fmt.Errorf("%w: Up to %d files per message.", ErrInvalid, maxChatMessageFiles)
	}
	var b strings.Builder
	atts := []model.ChatAttachment{}
	if in.KB != nil && in.KB.ID != "" {
		if c.Docs == nil {
			return "", nil, fmt.Errorf("%w: knowledge context is not available", ErrInvalid)
		}
		if len(in.KB.Quote) > maxChatQuote {
			return "", nil, fmt.Errorf("%w: quoted selection is over %d KB", ErrInvalid, maxChatQuote>>10)
		}
		det, err := c.Docs.Detail(ctx, u, in.KB.ID)
		if err != nil {
			return "", nil, err
		}
		body := det.Body
		if len(body) > maxChatDoc {
			body = truncateBytes(body, maxChatDoc) + "\n[document truncated]"
		}
		fmt.Fprintf(&b, "Knowledge document %q (%s):\n<document>\n%s\n</document>\n\n", det.Doc.Title, det.Doc.ID, body)
		if q := strings.TrimSpace(in.KB.Quote); q != "" {
			fmt.Fprintf(&b, "The user selected this passage of it:\n<selection>\n%s\n</selection>\n\n", q)
		}
		atts = append(atts, model.ChatAttachment{Kind: "kb", Name: det.Doc.Title, DocID: det.Doc.ID, Quote: strings.TrimSpace(in.KB.Quote)})
	}
	b.WriteString(content)
	return b.String(), atts, nil
}

// imageType names the image type by its signature, or "" if it is none of PNG, JPEG, GIF, WebP.
func imageType(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case bytes.HasPrefix(b, []byte{0xFF, 0xD8, 0xFF}):
		return "image/jpeg"
	case bytes.HasPrefix(b, []byte("GIF87a")), bytes.HasPrefix(b, []byte("GIF89a")):
		return "image/gif"
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "image/webp"
	}
	return ""
}

// fallbackTitle is the first sentence of s, cut at a word boundary.
func fallbackTitle(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	s = strings.Join(strings.Fields(s), " ")
	for i, r := range s {
		if (r == '.' || r == '?' || r == '!') && (i+1 == len(s) || s[i+1] == ' ') {
			s = s[:i]
			break
		}
	}
	if r := []rune(s); len(r) > fallbackTitleRunes {
		cut := string(r[:fallbackTitleRunes])
		if i := strings.LastIndexByte(cut, ' '); i > 0 && r[fallbackTitleRunes] != ' ' {
			cut = cut[:i]
		}
		s = cut
	}
	return strings.TrimRight(s, " .,;:!?-")
}

func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

func truncateBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// gateSelection sends every allowed MCP call through the gate (the harness only asks for tools on the ask list), keeps the
// user's own ask choices in g, and narrows the allow list to the persona's mcp_allow (server names or tool names) when it has one.
func gateSelection(g *turnGate, sel model.MCPSelection, personaAllow []string) model.MCPSelection {
	g.userAsk = map[string]bool{}
	for _, n := range sel.Ask {
		g.userAsk[n] = true
	}
	if len(personaAllow) > 0 {
		var allow []string
		for _, n := range sel.Allow {
			if slices.ContainsFunc(personaAllow, func(a string) bool { return a == n || strings.HasPrefix(n, "mcp__"+a+"__") }) {
				allow = append(allow, n)
			}
		}
		sel.Allow = allow
	}
	sel.Ask = slices.Clone(sel.Allow)
	return sel
}

// readOnlySelection removes the tools that need a human's approval, which are the ones that change something.
func readOnlySelection(sel model.MCPSelection) model.MCPSelection {
	if len(sel.Ask) == 0 {
		return sel
	}
	ask := map[string]bool{}
	for _, n := range sel.Ask {
		ask[n] = true
	}
	out := sel
	out.Allow = nil
	for _, n := range sel.Allow {
		if !ask[n] {
			out.Allow = append(out.Allow, n)
		}
	}
	out.Deny = append(append([]string{}, sel.Deny...), sel.Ask...)
	out.Ask = nil
	return out
}

type listedModels struct {
	models []model.ModelInfo
	at     time.Time
}

type chatUserKey struct{}

// WithChatUser marks ctx with the chat owner, so model lists and defaults come from that user's agent account.
func WithChatUser(ctx context.Context, userID string) context.Context {
	return context.WithValue(ctx, chatUserKey{}, userID)
}

// ChatUser is the chat owner WithChatUser put on ctx, or "".
func ChatUser(ctx context.Context) string {
	id, _ := ctx.Value(chatUserKey{}).(string)
	return id
}

// harnessTakesMCP is false for a harness that starts no MCP servers (codex, opencode), so a run on it records no MCP use.
func harnessTakesMCP(h Harness) bool {
	m, ok := h.(interface{ SupportsMCP() bool })
	return !ok || m.SupportsMCP()
}

// harnessTakesHTTPMCP is true when the harness said at initialize that it accepts HTTP MCP servers, which is what the hub is.
func harnessTakesHTTPMCP(ctx context.Context, h Harness) bool {
	m, ok := h.(interface{ SupportsHTTPMCP(context.Context) bool })
	return ok && m.SupportsHTTPMCP(ctx)
}

func (c *Chat) account(ctx context.Context, userID string) RunAccount {
	if c.Account == nil {
		return RunAccount{}
	}
	return c.Account(ctx, userID)
}
