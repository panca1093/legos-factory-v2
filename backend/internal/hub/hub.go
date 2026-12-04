// Package hub is the factory's MCP server: one per agent session, showing only the tools that agent may use.
package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

type Tool struct {
	Name, Description string // Name is "server__tool"
	InputSchema       json.RawMessage
	ReadOnly          bool
}

func UpstreamName(server, tool string) string {
	if server == "skills" {
		// Registered server names cannot start with an underscore.
		server = "_skills"
	}
	return server + "__" + tool
}

// Upstreams lists the servers and tools an agent may use and calls them.
type Upstreams interface {
	Tools(ctx context.Context, s Session) ([]Tool, error)
	Call(ctx context.Context, s Session, name string, args json.RawMessage) (string, error)
}

// Guard is the gate for one call; for a hold it asks the owner and blocks until answered or expired.
// When not allowed, reason is the text the agent sees.
type Guard interface {
	Check(ctx context.Context, s Session, server, tool string, readOnly bool, args json.RawMessage) (allowed bool, reason string, err error)
}

// Skills is optional; nil means no skill tools.
type Skills interface {
	ForPersona(ctx context.Context, personaID string) ([]SkillInfo, error)
	Read(ctx context.Context, personaID, name string) (string, error)
	ReadFile(ctx context.Context, personaID, name, path string) (string, error)
}

type SkillInfo struct{ Name, Description string }

type Hub struct {
	Up       Upstreams
	Guard    Guard
	Skills   Skills
	Sessions *Sessions
}

var protocolVersions = []string{"2025-06-18", "2025-03-26"}

const (
	skillsList     = "skills__list"
	skillsRead     = "skills__read"
	skillsReadFile = "skills__read_file"

	errInvalidRequest = -32600
	errNoMethod       = -32601
	errBadParams      = -32602
	errInternal       = -32603
)

func IsSkillTool(name string) bool {
	return name == skillsList || name == skillsRead || name == skillsReadFile
}

type rpcRequest struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func reply(id json.RawMessage, result any, e *rpcError) (json.RawMessage, error) {
	m := map[string]any{"jsonrpc": "2.0", "id": id}
	if e != nil {
		m["error"] = e
	} else {
		m["result"] = result
	}
	return json.Marshal(m)
}

type textResult struct {
	Content []map[string]string `json:"content"`
	IsError bool                `json:"isError"`
}

func text(s string, isErr bool) textResult {
	return textResult{Content: []map[string]string{{"type": "text", "text": s}}, IsError: isErr}
}

// Handle answers one JSON-RPC message; a notification returns nil.
func (h *Hub) Handle(ctx context.Context, s Session, req json.RawMessage) (json.RawMessage, error) {
	var r rpcRequest
	if err := json.Unmarshal(req, &r); err != nil || r.Method == "" {
		return reply(json.RawMessage("null"), nil, &rpcError{errInvalidRequest, "invalid request"})
	}
	if len(r.ID) == 0 {
		return nil, nil
	}
	switch r.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(r.Params, &p)
		v := protocolVersions[0]
		if slices.Contains(protocolVersions, p.ProtocolVersion) {
			v = p.ProtocolVersion
		}
		return reply(r.ID, map[string]any{"protocolVersion": v, "capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]string{"name": "legos", "version": "1"}}, nil)
	case "ping":
		return reply(r.ID, map[string]any{}, nil)
	case "tools/list":
		tools, err := h.list(ctx, s)
		if err != nil {
			return reply(r.ID, nil, &rpcError{errInternal, err.Error()})
		}
		return reply(r.ID, map[string]any{"tools": tools}, nil)
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(r.Params, &p); err != nil || p.Name == "" {
			return reply(r.ID, nil, &rpcError{errBadParams, "tools/call needs a tool name"})
		}
		res, rerr := h.call(ctx, s, p.Name, p.Arguments)
		if rerr != nil {
			return reply(r.ID, nil, rerr)
		}
		return reply(r.ID, res, nil)
	}
	return reply(r.ID, nil, &rpcError{errNoMethod, "method not found: " + r.Method})
}

type listed struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

func (h *Hub) skillInfos(ctx context.Context, s Session) []SkillInfo {
	if h.Skills == nil {
		return nil
	}
	infos, _ := h.Skills.ForPersona(ctx, s.PersonaID)
	return infos
}

func (h *Hub) list(ctx context.Context, s Session) ([]listed, error) {
	ups, err := h.Up.Tools(ctx, s)
	if err != nil {
		return nil, err
	}
	out := []listed{}
	for _, t := range ups {
		schema := t.InputSchema
		if len(schema) == 0 {
			schema = json.RawMessage(`{"type":"object"}`)
		}
		out = append(out, listed{t.Name, t.Description, schema})
	}
	if len(h.skillInfos(ctx, s)) > 0 {
		name := `{"type":"object","properties":{"name":{"type":"string"}},"required":["name"]}`
		out = append(out,
			listed{skillsList, "List your skills with what each one is for.", json.RawMessage(`{"type":"object"}`)},
			listed{skillsRead, "Read a skill's full instructions.", json.RawMessage(name)},
			listed{skillsReadFile, "Read a file that belongs to a skill, by its path inside the skill folder.",
				json.RawMessage(`{"type":"object","properties":{"name":{"type":"string"},"path":{"type":"string"}},"required":["name","path"]}`)})
	}
	return out, nil
}

func (h *Hub) call(ctx context.Context, s Session, name string, args json.RawMessage) (textResult, *rpcError) {
	if IsSkillTool(name) {
		return h.skill(ctx, s, name, args)
	}
	ups, err := h.Up.Tools(ctx, s)
	if err != nil {
		return textResult{}, &rpcError{errInternal, err.Error()}
	}
	i := slices.IndexFunc(ups, func(t Tool) bool { return t.Name == name })
	server, tool, ok := strings.Cut(name, "__")
	if i < 0 || !ok {
		return textResult{}, &rpcError{errBadParams, "unknown tool: " + name}
	}
	if server == "_skills" {
		server = "skills"
	}
	allowed, reason, err := h.Guard.Check(ctx, s, server, tool, ups[i].ReadOnly, args)
	if err != nil {
		return text("The call was not run: "+err.Error(), true), nil
	}
	if !allowed {
		if reason == "" {
			reason = "The owner denied this call."
		}
		return text(reason, true), nil
	}
	out, err := h.Up.Call(ctx, s, name, args)
	if err != nil {
		return text(err.Error(), true), nil
	}
	return text(out, false), nil
}

func (h *Hub) skill(ctx context.Context, s Session, name string, args json.RawMessage) (textResult, *rpcError) {
	infos := h.skillInfos(ctx, s)
	if len(infos) == 0 {
		return textResult{}, &rpcError{errBadParams, "unknown tool: " + name}
	}
	var a struct{ Name, Path string }
	if len(args) > 0 {
		_ = json.Unmarshal(args, &a)
	}
	var out string
	var err error
	switch name {
	case skillsList:
		lines := make([]string, len(infos))
		for i, k := range infos {
			lines[i] = "- " + k.Name + ": " + k.Description
		}
		out = strings.Join(lines, "\n")
	case skillsRead:
		out, err = h.Skills.Read(ctx, s.PersonaID, a.Name)
	case skillsReadFile:
		if slices.Contains(strings.Split(strings.ReplaceAll(a.Path, `\`, "/"), "/"), "..") || strings.HasPrefix(a.Path, "/") {
			return text("The path must stay inside the skill folder.", true), nil
		}
		out, err = h.Skills.ReadFile(ctx, s.PersonaID, a.Name, a.Path)
	default:
		return textResult{}, &rpcError{errBadParams, "unknown tool: " + name}
	}
	if err != nil {
		return text(fmt.Sprint(err), true), nil
	}
	return text(out, false), nil
}
