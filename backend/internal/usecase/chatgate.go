package usecase

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"legos-factory/backend/internal/gate"
	"legos-factory/backend/internal/hub"
	"legos-factory/backend/internal/mailbox"
	"legos-factory/backend/internal/model"
)

// turnGate is one turn's view of the gate: its delivery, the agent's permission level and what the turn has read from outside.
type turnGate struct {
	mu       sync.Mutex
	turn     gate.Turn
	delivery *mailbox.Delivery
	persona  *model.Persona  // nil: no agent, every writing call asks the user
	userAsk  map[string]bool // MCP tools the user set to ask, set before the agent starts
	hubRO    map[string]bool // discovered read_only of the hub tools this turn, keyed server__tool
}

func (g *turnGate) snapshot() gate.Turn {
	g.mu.Lock()
	defer g.mu.Unlock()
	return gate.Turn{Tainted: g.turn.Tainted, Sources: append([]string(nil), g.turn.Sources...)}
}

func (g *turnGate) observe(c gate.Class, source string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.turn.Observe(c, source)
}

// heldCall is a writing call the gate refused to allow on its own.
type heldCall struct {
	g      *turnGate
	class  gate.Class
	reason string
}

func newMessageID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "msg_" + hex.EncodeToString(b)
}

// beginDelivery stores the user's message and starts its delivery in the chat's lane; dup is the existing delivery when the idem key was already used, d is nil then.
func (c *Chat) beginDelivery(ctx context.Context, u *model.User, chatID string, in ChatSend, persona *model.Persona) (d, dup *mailbox.Delivery, err error) {
	lane, toID := "chat:"+chatID, ""
	if persona != nil {
		lane, toID = mailbox.AgentLane(persona.ID)+":"+chatID, persona.ID
	}
	idem := in.IdemKey
	if idem == "" {
		idem = newMessageID()
	}
	body, _ := json.Marshal(mailbox.Question{Text: strings.TrimSpace(in.Content)})
	msg := mailbox.Message{ID: newMessageID(), ThreadID: chatID, Kind: mailbox.KindQuestion, FromKind: "user", FromID: u.ID, Body: body, IdemKey: idem}
	d, dup, err = c.Mail.EnqueueRunning(ctx, msg, mailbox.Target{Lane: lane, ToID: toID, Origin: "user"})
	if errors.Is(err, mailbox.ErrLaneBusy) {
		err = ErrChatBusy
	}
	return d, dup, err
}

// stepCall maps a step's tool to the call the gate classifies: by the ACP tool kind, or by the title when the harness gave no kind.
func stepCall(t model.AgentTool) (server, tool string, input map[string]any) {
	if rest, ok := strings.CutPrefix(t.Name, "mcp__"); ok {
		if s, n, ok := strings.Cut(rest, "__"); ok {
			if s == hubServerName {
				if s2, n2, ok := strings.Cut(n, "__"); ok {
					return s2, n2, nil
				}
			}
			return s, n, nil
		}
	}
	switch t.Kind {
	case "":
	case "read", "search", "think":
		return model.RepoToolServer, "read", nil
	case "edit", "delete", "move":
		return model.RepoToolServer, "edit", nil
	case "execute":
		return model.RepoToolServer, "bash", map[string]any{"command": t.Target}
	case "fetch":
		return model.RepoToolServer, "fetch", nil
	default:
		return model.RepoToolServer, "other", nil
	}
	w, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(t.Name)), " ")
	switch {
	case w == "bash" || w == "shell" || w == "execute":
		return model.RepoToolServer, "bash", map[string]any{"command": t.Target}
	case gate.Classify(model.RepoToolServer, w, nil) != gate.ClassShell:
		return model.RepoToolServer, w, nil
	}
	// TODO: uncertain — a title that is neither a known tool nor a command is classed as shell (the safe side), verify against real harness titles
	return model.RepoToolServer, "bash", map[string]any{"command": t.Name}
}

// unknownKind: a repo tool of a kind the gate cannot place may both read from outside and change something.
func unknownKind(t model.AgentTool) bool {
	return t.Kind != "" && !strings.HasPrefix(t.Name, "mcp__") && !slices.Contains([]string{"read", "search", "think", "edit", "delete", "move", "execute", "fetch"}, t.Kind)
}

func (c *Chat) taintDelivery(ctx context.Context, g *turnGate, src string) {
	g.observe(gate.ClassOutsideRead, src)
	_ = c.Mail.Taint(context.WithoutCancel(ctx), g.delivery.ID, src)
}

// stepClass is the gate class of a step's tool; a hub tool uses its discovered read_only over the name rules.
func (g *turnGate) stepClass(t model.AgentTool, server, name string, input map[string]any) gate.Class {
	if hubName, ok := strings.CutPrefix(t.Name, "mcp__"+hubServerName+"__"); ok && g.hubRO != nil {
		if hub.IsSkillTool(hubName) {
			return gate.ClassRead
		}
		if ro, found := g.hubRO[hubName]; found {
			if ro {
				return gate.ClassOutsideRead
			}
			return gate.ClassOutsideWrite
		}
	}
	return gate.Classify(server, name, input)
}

// observeStep classes each tool of a step, taints the turn on outside reads and marks the delivery acted on changes.
func (c *Chat) observeStep(ctx context.Context, g *turnGate, tools []model.AgentTool) []string {
	classes := make([]string, len(tools))
	for i, t := range tools {
		server, name, input := stepCall(t)
		cl := g.stepClass(t, server, name, input)
		classes[i] = string(cl)
		if cl == gate.ClassOutsideRead || unknownKind(t) {
			src := "web: " + strings.TrimSpace(t.Target+" "+t.Name)
			if server != model.RepoToolServer {
				src = server + ": " + name
			}
			c.taintDelivery(ctx, g, src)
		}
		if gate.IsChange(cl) && !t.Failed {
			_ = c.Mail.MarkActed(ctx, g.delivery.ID)
		}
	}
	return classes
}

// gatedPermission decides a writing call for an agent: allow on its own, or hold it for the user with an approval card.
func (c *Chat) gatedPermission(hctx, turn context.Context, gone <-chan struct{}, chatID string, g *turnGate, p model.PermissionRequest, announced func(), emit func(ChatEvent)) bool {
	return c.gateCall(hctx, turn, gone, chatID, g, p, gate.Classify(p.Server, p.Tool, p.Input), announced, emit)
}

// gateCall is gatedPermission for a call whose class the caller already knows.
func (c *Chat) gateCall(hctx, turn context.Context, gone <-chan struct{}, chatID string, g *turnGate, p model.PermissionRequest, class gate.Class, announced func(), emit func(ChatEvent)) bool {
	decision, reason := gate.Decide(gate.Level(g.persona.Permission), class, g.snapshot())
	if g.userAsk[mcpToolName(p.Server, p.Tool)] {
		decision, reason = gate.Hold, "set to ask in your tool settings"
	}
	ok := decision == gate.Allow
	if !ok {
		ok = c.askUser(hctx, turn, gone, chatID, p, announced, emit, &heldCall{g: g, class: class, reason: reason})
	}
	if ok && decision == gate.Allow && gate.IsChange(class) {
		_ = c.Mail.MarkActed(context.WithoutCancel(turn), g.delivery.ID)
	}
	if ok && class == gate.ClassOutsideRead {
		c.taintDelivery(turn, g, p.Server+": "+p.Tool)
	}
	return ok
}

// ChatSummary is a chat as the list shows it.
type ChatSummary struct {
	model.Chat
	PendingApprovals int `json:"pending_approvals"`
}

func (c *Chat) ListSummaries(ctx context.Context, u *model.User) ([]ChatSummary, error) {
	chats, err := c.Store.List(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	var pending map[string]int
	if c.Gate != nil && len(chats) > 0 {
		ids := make([]string, len(chats))
		for i, ch := range chats {
			ids[i] = ch.ID
		}
		if pending, err = c.Gate.PendingByThread(ctx, ids); err != nil {
			return nil, err
		}
	}
	out := make([]ChatSummary, len(chats))
	for i, ch := range chats {
		out[i] = ChatSummary{Chat: ch, PendingApprovals: pending[ch.ID]}
	}
	return out, nil
}

func (c *Chat) Deliveries(ctx context.Context, u *model.User, chatID string) ([]mailbox.Delivery, error) {
	if _, err := c.own(ctx, u, chatID); err != nil {
		return nil, err
	}
	if c.Mail == nil {
		return []mailbox.Delivery{}, nil
	}
	return c.Mail.Thread(ctx, chatID)
}

func (c *Chat) Approvals(ctx context.Context, u *model.User, chatID string) ([]gate.Approval, error) {
	if _, err := c.own(ctx, u, chatID); err != nil {
		return nil, err
	}
	if c.Gate == nil {
		return []gate.Approval{}, nil
	}
	return c.Gate.Thread(ctx, chatID)
}

// Retry answers the user's message of an interrupted delivery again, as a new turn.
func (c *Chat) Retry(ctx context.Context, u *model.User, chatID, deliveryID string, emit func(ChatEvent)) error {
	ds, err := c.Deliveries(ctx, u, chatID)
	if err != nil {
		return err
	}
	for _, d := range ds {
		if d.ID != deliveryID {
			continue
		}
		if d.State != mailbox.StateInterrupted || d.Kind != mailbox.KindQuestion {
			return fmt.Errorf("%w: only an interrupted question can be retried", ErrInvalid)
		}
		m, err := c.Mail.Message(ctx, d.MessageID)
		if err != nil {
			return err
		}
		var q mailbox.Question
		if err := json.Unmarshal(m.Body, &q); err != nil {
			return err
		}
		return c.Send(ctx, u, chatID, ChatSend{Content: q.Text, PersonaID: d.ToID, IdemKey: "retry:" + d.ID}, emit)
	}
	return fmt.Errorf("%w: delivery not found", model.ErrChatNotFound)
}
