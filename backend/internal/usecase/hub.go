package usecase

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"legos-factory/backend/internal/gate"
	"legos-factory/backend/internal/hub"
	"legos-factory/backend/internal/model"
)

const hubServerName = "legos"

// hubTokenTTL outlives a kept session's idle time; a token with less than a turn left is replaced by starting a new session.
const hubTokenTTL = 4 * time.Hour

func hubTokenStale(exp time.Time) bool { return time.Until(exp) < chatTurnTimeout+5*time.Minute }

// HubUpstreams serves the hub the enabled tools of the MCP servers, narrowed by the agent's mcp_allow.
type HubUpstreams struct {
	MCP      *MCPServers
	Personas interface {
		Get(ctx context.Context, userID, id string) (*model.Persona, error)
	}
	Settings SettingsReader
	// CallTool runs one tool on a server, as agent.CallMCPTool.
	CallTool func(ctx context.Context, s model.MCPServer, name string, args any) (string, error)
}

type hubEntry struct {
	rec      model.MCPServerRec
	tool     model.MCPTool
	readOnly bool
}

func personaAllows(allow []string, server, tool string) bool {
	return len(allow) == 0 || slices.Contains(allow, server) || slices.Contains(allow, mcpToolName(server, tool))
}

func (u *HubUpstreams) entries(ctx context.Context, s hub.Session) ([]hubEntry, error) {
	p, err := u.Personas.Get(ctx, s.UserID, s.PersonaID)
	if err != nil {
		return nil, err
	}
	readOnlyChat := false
	if u.Settings != nil {
		if st, err := u.Settings.Get(ctx); err == nil {
			readOnlyChat = st.ChatReadOnly()
		}
	}
	recs, err := u.MCP.Store.List(ctx)
	if err != nil {
		return nil, err
	}
	var out []hubEntry
	for _, rec := range recs {
		if rec.Status != model.MCPActive || !slices.Contains(rec.Roles, string(model.AgentChat)) {
			continue
		}
		for _, t := range rec.Tools {
			ro := toolReadOnly(rec.Tools, t)
			if t.Enabled && !t.Unusable && personaAllows(p.MCPAllow, rec.Name, t.Name) && (ro || !readOnlyChat) {
				out = append(out, hubEntry{rec, t, ro})
			}
		}
	}
	return out, nil
}

func (u *HubUpstreams) Tools(ctx context.Context, s hub.Session) ([]hub.Tool, error) {
	es, err := u.entries(ctx, s)
	if err != nil {
		return nil, err
	}
	out := make([]hub.Tool, len(es))
	for i, e := range es {
		out[i] = hub.Tool{Name: e.rec.Name + "__" + e.tool.Name, Description: e.tool.Description, InputSchema: e.tool.InputSchema, ReadOnly: e.readOnly}
	}
	return out, nil
}

func (u *HubUpstreams) Call(ctx context.Context, s hub.Session, name string, args json.RawMessage) (string, error) {
	es, err := u.entries(ctx, s)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(es, func(e hubEntry) bool { return e.rec.Name+"__"+e.tool.Name == name })
	if i < 0 {
		return "", fmt.Errorf("tool %s is not available to this agent", name)
	}
	wire, err := u.MCP.Wire(ctx, es[i].rec.ID)
	if err != nil {
		return "", err
	}
	var a any = map[string]any{}
	if len(args) > 0 && string(args) != "null" {
		a = args
	}
	return u.CallTool(ctx, wire, es[i].tool.Name, a)
}

// hubTurn is what a hub call needs from the turn that is running for its (chat, agent).
type hubTurn struct {
	ctx       context.Context
	gone      <-chan struct{}
	chatID    string
	g         *turnGate
	announced func()
	emit      func(ChatEvent)
}

func hubKey(chatID, personaID string) string { return chatID + "\x00" + personaID }

func (c *Chat) setHubTurn(chatID, personaID string, t *hubTurn) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.hubTurns == nil {
		c.hubTurns = map[string]*hubTurn{}
	}
	c.hubTurns[hubKey(chatID, personaID)] = t
}

func (c *Chat) clearHubTurn(chatID, personaID string, t *hubTurn) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.hubTurns[hubKey(chatID, personaID)] == t {
		delete(c.hubTurns, hubKey(chatID, personaID))
	}
}

// HubGuard is the hub's gate: it runs a call through the turn that is answering the chat, holding it for the owner when the gate says so.
type HubGuard struct{ Chat *Chat }

func (h HubGuard) Check(ctx context.Context, s hub.Session, server, tool string, readOnly bool, args json.RawMessage) (bool, string, error) {
	c := h.Chat
	c.mu.Lock()
	t := c.hubTurns[hubKey(s.ChatID, s.PersonaID)]
	c.mu.Unlock()
	if t == nil {
		return false, "No active turn", nil
	}
	var input map[string]any
	_ = json.Unmarshal(args, &input)
	class := gate.ClassOutsideRead
	if !readOnly {
		class = gate.ClassOutsideWrite
		if server != model.RepoToolServer {
			class = gate.Classify(server, tool, input)
		}
	}
	outcome := ""
	emit := func(ev ChatEvent) {
		if ev.Kind == "permission_resolved" {
			outcome = ev.Outcome
		}
		t.emit(ev)
	}
	p := model.PermissionRequest{Server: server, Tool: tool, Input: input}
	if c.gateCall(ctx, t.ctx, t.gone, t.chatID, t.g, p, class, t.announced, emit) {
		return true, "", nil
	}
	if outcome == "expired" {
		return false, "No answer from the owner; not run.", nil
	}
	return false, "The owner denied this call.", nil
}
