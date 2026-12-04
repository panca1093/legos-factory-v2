package agent

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"legos-factory/backend/internal/model"
)

// The test binary doubles as a fake ACP agent when ACP_FAKE_AGENT is set.
func TestMain(m *testing.M) {
	if mode := os.Getenv("MCP_FAKE_SERVER"); mode != "" {
		fakeMCPStdio(mode)
		os.Exit(0)
	}
	if scenario := os.Getenv("ACP_FAKE_AGENT"); scenario != "" {
		fakeAgent(scenario)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func fakeAgent(scenario string) {
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 1<<20), 1<<20)
	out := json.NewEncoder(os.Stdout)
	send := func(v map[string]any) { v["jsonrpc"] = "2.0"; _ = out.Encode(v) }
	update := func(u map[string]any) {
		send(map[string]any{"method": "session/update", "params": map[string]any{"sessionId": "fake-ses", "update": u}})
	}
	reply := func(id any, result any) { send(map[string]any{"id": id, "result": result}) }
	var cwd, chosenModel, sessionMeta, sessionMCP string
	var setCalls []string
	var noticesDeclared bool
	var promptID any
	turns := 0
	for in.Scan() {
		var m struct {
			ID     any             `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			Result json.RawMessage `json:"result"`
		}
		_ = json.Unmarshal(in.Bytes(), &m)
		switch m.Method {
		case "initialize":
			var ip struct {
				ClientCapabilities struct {
					Session struct {
						Notices map[string]any `json:"notices"`
					} `json:"session"`
				} `json:"clientCapabilities"`
			}
			_ = json.Unmarshal(m.Params, &ip)
			noticesDeclared = ip.ClientCapabilities.Session.Notices != nil
			res := map[string]any{"protocolVersion": 1, "agentInfo": map[string]any{"name": "Fake", "version": "0"}}
			if os.Getenv("ACP_FAKE_EMBEDDED") != "" {
				res["agentCapabilities"] = map[string]any{"promptCapabilities": map[string]any{"image": true, "embeddedContext": true}}
			}
			if os.Getenv("ACP_FAKE_HTTP_MCP") != "" {
				res["agentCapabilities"] = map[string]any{"mcpCapabilities": map[string]any{"http": true, "sse": true}}
			}
			if scenario == "steer" || scenario == "steer-exit" {
				res["_meta"] = map[string]any{"steering": map[string]any{"supported": true}}
			}
			reply(m.ID, res)
		case "_session/steering":
			var p struct {
				Prompt []struct{ Text string } `json:"prompt"`
				Meta   struct {
					Steering struct{ IdleBehavior string } `json:"steering"`
				} `json:"_meta"`
			}
			_ = json.Unmarshal(m.Params, &p)
			if p.Meta.Steering.IdleBehavior != "promptRequired" {
				send(map[string]any{"id": m.ID, "error": map[string]any{"code": -32602, "message": "want idleBehavior promptRequired"}})
				continue
			}
			if scenario == "steer-exit" {
				os.Exit(3)
			}
			if promptID == nil {
				reply(m.ID, map[string]any{"outcome": "promptRequired", "reason": "noRunningTurn"})
				continue
			}
			reply(m.ID, map[string]any{"outcome": "injected"})
			update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "steered: " + p.Prompt[0].Text}})
			reply(promptID, map[string]any{"stopReason": "end_turn"})
			promptID = nil
		case "session/new":
			var p struct {
				Cwd        string
				Meta       json.RawMessage `json:"_meta"`
				McpServers json.RawMessage `json:"mcpServers"`
			}
			_ = json.Unmarshal(m.Params, &p)
			cwd, sessionMeta, sessionMCP = p.Cwd, string(p.Meta), string(p.McpServers)
			if scenario == "auth-new" {
				send(map[string]any{"id": m.ID, "error": map[string]any{"code": -32000, "message": "Authentication required"}})
				continue
			}
			modes := []any{map[string]any{"value": "build", "name": "Build"}, map[string]any{"value": "plan", "name": "Plan"}}
			if os.Getenv("ACP_FAKE_CODEX") != "" {
				modes = []any{map[string]any{"value": "read-only", "name": "Read only"}, map[string]any{"value": "workspace-write", "name": "Workspace write"}}
			}
			reply(m.ID, map[string]any{"sessionId": "fake-ses", "configOptions": []any{
				map[string]any{"id": "mode", "category": "mode", "currentValue": "build", "options": modes},
				map[string]any{"id": "model", "category": "model", "currentValue": "opencode/free-a", "options": []any{
					map[string]any{"value": "opencode/free-a", "name": "opencode/Free A"},
					map[string]any{"value": "opencode-go/kimi", "name": "opencode-go/Kimi"},
					map[string]any{"value": "sonnet", "name": "Sonnet"},
				}},
			}})
		case "session/set_config_option":
			var p struct{ ConfigID, Value string }
			_ = json.Unmarshal(m.Params, &p)
			setCalls = append(setCalls, p.ConfigID+"="+p.Value)
			if p.ConfigID == "model" {
				chosenModel = p.ConfigID + "=" + p.Value
			}
			reply(m.ID, map[string]any{"configOptions": []any{}})
		case "session/cancel":
			if promptID != nil {
				reply(promptID, map[string]any{"stopReason": "cancelled"})
			}
		case "session/prompt":
			promptID = m.ID
			switch scenario {
			case "ok":
				update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "t1", "title": "read", "kind": "read", "status": "pending", "rawInput": map[string]any{}})
				update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "t1", "status": "in_progress", "rawInput": map[string]any{"path": "/data/workspaces/wo/a/b/c.go"}})
				update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "t2", "title": "shell", "kind": "execute", "status": "pending"})
				update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "t1", "status": "completed",
					"content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": "Read file"}}}})
				update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "t2", "status": "in_progress", "rawInput": map[string]any{"command": "go test ./..."}})
				update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "t2", "status": "failed"})
				update(map[string]any{"sessionUpdate": "agent_thought_chunk", "content": map[string]any{"type": "text", "text": "thinking"}})
				update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": `{"cwd":"` + cwd + `",`}})
				update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": `"model":"` + chosenModel + `","config":` + fmt.Sprintf("%q", os.Getenv("OPENCODE_CONFIG_CONTENT")) + `,"meta":` + fmt.Sprintf("%q", sessionMeta) + `,"mcp":` + fmt.Sprintf("%q", sessionMCP) + `,"set":` + fmt.Sprintf("%q", strings.Join(setCalls, ",")) + `}`}})
				update(map[string]any{"sessionUpdate": "usage_update", "cost": map[string]any{"amount": 0.0123, "currency": "USD"}})
				reply(m.ID, map[string]any{"stopReason": "end_turn", "usage": map[string]any{"inputTokens": 100, "outputTokens": 20, "cachedReadTokens": 4000, "cachedWriteTokens": 900}})
			case "read-steps":
				file := cwd + "/backend/internal/usecase/chat.go"
				update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "r1", "title": "Read File", "kind": "read", "status": "pending", "rawInput": map[string]any{}})
				update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "r1", "status": "completed", "rawInput": map[string]any{"file_path": file}, "locations": []any{map[string]any{"path": file, "line": 1}}})
				update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "r2", "title": "Read File", "kind": "read", "status": "pending", "rawInput": map[string]any{}, "locations": []any{map[string]any{"path": cwd + "/go.mod"}}})
				update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "r2", "status": "completed"})
				update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "g1", "title": "grep", "kind": "search", "status": "pending", "rawInput": map[string]any{"pattern": "decidePlanGate", "path": cwd}, "locations": []any{map[string]any{"path": cwd}}})
				update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "g1", "status": "completed"})
				reply(m.ID, map[string]any{"stopReason": "end_turn"})
			case "permission":
				send(map[string]any{"id": "perm-1", "method": "session/request_permission", "params": map[string]any{
					"sessionId": "fake-ses",
					"toolCall":  fakePermissionCall(),
					"options": []any{
						map[string]any{"optionId": "yes", "name": "Allow", "kind": "allow_once"},
						map[string]any{"optionId": "no", "name": "Reject", "kind": "reject_once"},
					},
				}})
				in.Scan()
				var r struct {
					Result struct {
						Outcome struct{ OptionID string } `json:"outcome"`
					} `json:"result"`
				}
				_ = json.Unmarshal(in.Bytes(), &r)
				update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": r.Result.Outcome.OptionID}})
				reply(m.ID, map[string]any{"stopReason": "end_turn"})
			case "permission-cancel":
				send(map[string]any{"id": "perm-1", "method": "session/request_permission", "params": map[string]any{
					"sessionId": "fake-ses",
					"toolCall":  fakePermissionCall(),
					"options": []any{
						map[string]any{"optionId": "yes", "name": "Allow", "kind": "allow_once"},
						map[string]any{"optionId": "no", "name": "Reject", "kind": "reject_once"},
					},
				}})
				in.Scan()
				reply(m.ID, map[string]any{"stopReason": "cancelled"})
			case "permission-live":
				send(map[string]any{"id": "perm-1", "method": "session/request_permission", "params": map[string]any{
					"sessionId": "fake-ses",
					"toolCall":  fakePermissionCall(),
					"options": []any{
						map[string]any{"optionId": "yes", "name": "Allow", "kind": "allow_once"},
						map[string]any{"optionId": "no", "name": "Reject", "kind": "reject_once"},
					},
				}})
				update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "while-asking;"}})
				in.Scan()
				var r struct {
					Result struct {
						Outcome struct{ OptionID string } `json:"outcome"`
					} `json:"result"`
				}
				_ = json.Unmarshal(in.Bytes(), &r)
				update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": r.Result.Outcome.OptionID}})
				reply(m.ID, map[string]any{"stopReason": "end_turn"})
			case "multi":
				var p struct{ Prompt []struct{ Text string } }
				_ = json.Unmarshal(m.Params, &p)
				turns++
				update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": fmt.Sprintf("turn %d: %s", turns, p.Prompt[0].Text)}})
				if turns == 1 {
					update(map[string]any{"sessionUpdate": "usage_update", "used": 3000, "size": 200000})
					update(map[string]any{"sessionUpdate": "usage_update", "used": 5000, "size": 200000})
				}
				update(map[string]any{"sessionUpdate": "usage_update", "cost": map[string]any{"amount": 0.01 * float64(turns), "currency": "USD"}})
				reply(m.ID, map[string]any{"stopReason": "end_turn", "usage": map[string]any{"inputTokens": 10, "outputTokens": 2}})
			case "echo":
				var p struct {
					Prompt json.RawMessage `json:"prompt"`
				}
				_ = json.Unmarshal(m.Params, &p)
				update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": string(p.Prompt)}})
				reply(m.ID, map[string]any{"stopReason": "end_turn"})
			case "auth":
				send(map[string]any{"id": m.ID, "error": map[string]any{"code": -32000, "message": "Authentication required"}})
			case "args":
				update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": strings.Join(os.Args[1:], " ")}})
				reply(m.ID, map[string]any{"stopReason": "end_turn"})
			case "setcalls":
				update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": strings.Join(setCalls, ",")}})
				reply(m.ID, map[string]any{"stopReason": "end_turn"})
			case "codexhome":
				home := os.Getenv("CODEX_HOME")
				cfg, _ := os.ReadFile(filepath.Join(home, "config.toml"))
				auth, _ := os.ReadFile(filepath.Join(home, "auth.json"))
				if os.Getenv("ACP_FAKE_ROTATE") != "" {
					_ = os.WriteFile(filepath.Join(home, "auth.json"), []byte("rotated"), 0o600)
				}
				b, _ := json.Marshal(map[string]string{"home": home, "config": string(cfg), "auth": string(auth)})
				update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": string(b)}})
				reply(m.ID, map[string]any{"stopReason": "end_turn"})
			case "quota":
				send(map[string]any{"id": m.ID, "error": map[string]any{"code": -32603, "message": "Go usage limit exceeded"}})
			case "funds":
				send(map[string]any{"id": m.ID, "error": map[string]any{"code": -32603, "message": "Internal error: Upstream request failed: Insufficient account funds"}})
			case "notice":
				update(map[string]any{"sessionUpdate": "notice", "severity": "warning", "title": "Warning: auto mode", "description": "api.example.com"})
				update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": fmt.Sprintf("answer notices=%v", noticesDeclared)}})
				reply(m.ID, map[string]any{"stopReason": "end_turn"})
			case "dsml":
				update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "<\uff5c\uff5cDSML\uff5c\uff5c calls>\n<\uff5c\uff5cDSML\uff5c\uff5c invoke name=\"Write\">"}})
				reply(m.ID, map[string]any{"stopReason": "end_turn", "usage": map[string]any{"inputTokens": 7, "outputTokens": 3}})
			case "dsml-quote":
				update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "strings.Contains(t, \"\uff5cDSML\")"}})
				reply(m.ID, map[string]any{"stopReason": "end_turn"})
			case "dsml-then-tool":
				update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "<\uff5c\uff5cDSML\uff5c\uff5c calls>\n<\uff5c\uff5cDSML\uff5c\uff5c invoke name=\"Write\">"}})
				update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "t1", "title": "write", "status": "pending"})
				update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "t1", "status": "completed"})
				update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "done"}})
				reply(m.ID, map[string]any{"stopReason": "end_turn"})
			case "dsml-after-tool":
				update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "t1", "title": "write", "status": "pending"})
				update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "t1", "status": "completed"})
				update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "<\uff5c\uff5cDSML\uff5c\uff5c calls>\n<\uff5c\uff5cDSML\uff5c\uff5c invoke name=\"Write\">"}})
				reply(m.ID, map[string]any{"stopReason": "end_turn"})
			case "notice-empty":
				update(map[string]any{"sessionUpdate": "notice", "severity": "warning", "title": "Hook blocked", "description": "no force pushes"})
				update(map[string]any{"sessionUpdate": "notice", "severity": "info", "title": "just fyi"})
				reply(m.ID, map[string]any{"stopReason": "end_turn"})
			case "dsml-word":
				update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "DSML is DeepSeek's markup"}})
				reply(m.ID, map[string]any{"stopReason": "end_turn"})
			case "refusal":
				reply(m.ID, map[string]any{"stopReason": "refusal"})
			case "crash":
				fmt.Fprintln(os.Stderr, "fatal: provider exploded")
				os.Exit(3)
			case "hang":
			}
		}
	}
}

func fakePermissionCall() map[string]any {
	call := map[string]any{"toolCallId": "t9", "kind": os.Getenv("ACP_FAKE_KIND")}
	if n := os.Getenv("ACP_FAKE_TOOLNAME"); n != "" {
		call["_meta"] = map[string]any{"claudeCode": map[string]any{"toolName": n}}
	}
	if n := os.Getenv("ACP_FAKE_TITLE"); n != "" {
		call["title"] = n
	}
	if n := os.Getenv("ACP_FAKE_NAME"); n != "" {
		call["name"] = n
	}
	if p := os.Getenv("ACP_FAKE_PATH"); p != "" {
		call["locations"] = []any{map[string]any{"path": p}}
	}
	if in := os.Getenv("ACP_FAKE_INPUT"); in != "" {
		var raw map[string]any
		_ = json.Unmarshal([]byte(in), &raw)
		call["rawInput"] = raw
	}
	return call
}

func fakeHarness(t *testing.T, scenario string, extraEnv ...string) *ACPHarness {
	t.Helper()
	h := NewACPHarness([]string{os.Args[0]}, t.TempDir())
	h.Env = append([]string{"ACP_FAKE_AGENT=" + scenario}, extraEnv...)
	return h
}

func runFake(t *testing.T, h *ACPHarness, req model.AgentRequest) (model.AgentResult, error) {
	t.Helper()
	if req.WorkspaceDir == "" {
		req.WorkspaceDir = t.TempDir()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ses, err := h.Start(ctx, req)
	if err != nil {
		return model.AgentResult{}, err
	}
	return h.Result(ctx, ses.ID())
}

func TestACPRunReportsStepsTextAndUsage(t *testing.T) {
	var steps []model.AgentStep
	var streamed strings.Builder
	ws := t.TempDir()
	res, err := runFake(t, fakeHarness(t, "ok"), model.AgentRequest{
		Role: model.AgentInspector, ProviderID: "opencode-go", ModelID: "kimi", WorkspaceDir: ws, Prompt: "go",
		OnStep: func(s model.AgentStep) { steps = append(steps, s) },
		OnText: func(s string) { streamed.WriteString(s) },
	})
	if err != nil {
		t.Fatal(err)
	}
	var reply struct{ Cwd, Model, Config string }
	if err := json.Unmarshal([]byte(res.Text), &reply); err != nil {
		t.Fatalf("reply text %q: %v", res.Text, err)
	}
	if reply.Cwd != ws || reply.Model != "model=opencode-go/kimi" {
		t.Fatalf("session setup = %+v", reply)
	}
	if !strings.Contains(reply.Config, `"external_directory":"deny"`) || !strings.Contains(reply.Config, `"edit":"deny"`) {
		t.Fatalf("reviewer config = %s", reply.Config)
	}
	want := []model.AgentStep{
		{N: 1, Tools: []model.AgentTool{{Name: "read", Kind: "read", Target: "a/b/c.go"}}},
		{N: 2, Tools: []model.AgentTool{{Name: "shell", Kind: "execute", Target: "go test ./...", Failed: true}}},
	}
	if fmt.Sprint(steps) != fmt.Sprint(want) {
		t.Fatalf("steps = %+v\nwant   %+v", steps, want)
	}
	if streamed.String() != res.Text {
		t.Fatalf("OnText streamed %q, result text %q", streamed.String(), res.Text)
	}
	if res.TokensIn != 5000 || res.TokensOut != 20 || res.CacheRead != 4000 || res.CacheWrite != 900 || res.CostMicros != 12300 || res.CostSource != "measured" || res.SessionRef != "fake-ses" {
		t.Fatalf("result = %+v", res)
	}
}

func TestACPClaudeReadOnlyRolesStartInPlanModeWithoutWriteTools(t *testing.T) {
	type sent struct{ Meta, Set string }
	run := func(role model.AgentRole) sent {
		h := fakeHarness(t, "ok")
		h.Provider = "claude"
		res, err := runFake(t, h, model.AgentRequest{Role: role, ProviderID: "claude", ModelID: "sonnet", Prompt: "go"})
		if err != nil {
			t.Fatal(err)
		}
		var s sent
		if err := json.Unmarshal([]byte(res.Text), &s); err != nil {
			t.Fatalf("reply %q: %v", res.Text, err)
		}
		return s
	}
	for _, r := range []model.AgentRole{model.AgentArchitect, model.AgentForeman, model.AgentInspector, model.AgentCataloger} {
		s := run(r)
		var meta struct {
			ClaudeCode struct {
				Options struct {
					Tools           []string
					DisallowedTools []string
					SettingSources  []string
					StrictMcpConfig bool
				}
			}
		}
		if err := json.Unmarshal([]byte(s.Meta), &meta); err != nil {
			t.Fatalf("%s: meta %q: %v", r, s.Meta, err)
		}
		o := meta.ClaudeCode.Options
		if strings.Join(o.Tools, ",") != "Read,Grep,Glob" || !strings.Contains(s.Meta, `"settingSources":[]`) || !o.StrictMcpConfig ||
			!strings.Contains(strings.Join(o.DisallowedTools, ","), "Bash") || !strings.Contains(strings.Join(o.DisallowedTools, ","), "Write") {
			t.Fatalf("%s: options = %+v", r, o)
		}
		if s.Set != "model=sonnet,mode=plan" {
			t.Fatalf("%s: config calls = %q; want the model, then plan mode", r, s.Set)
		}
	}
	chat := run(model.AgentChat)
	if !strings.Contains(chat.Meta, `"tools":[]`) || !strings.Contains(chat.Meta, `"Read"`) || !strings.Contains(chat.Meta, `"WebFetch"`) || chat.Set != "model=sonnet,mode=plan" {
		t.Fatalf("chat must get no tools: meta %q, set %q", chat.Meta, chat.Set)
	}
	if b := run(model.AgentBuilder); b.Meta != `{"claudeCode":{"options":{"settingSources":["project","local"],"strictMcpConfig":true}}}` || b.Set != "model=sonnet" {
		t.Fatalf("builder must keep its tools and the repo settings but not the user's settings or account connectors: meta %q, set %q", b.Meta, b.Set)
	}
}

func TestACPRoleConfig(t *testing.T) {
	chatCfg := acpRoleConfig(model.AgentChat)
	for _, tool := range []string{"read", "webfetch", "bash", "edit"} {
		if !strings.Contains(chatCfg, `"`+tool+`":"deny"`) {
			t.Fatalf("chat config must deny %s: %s", tool, chatCfg)
		}
	}
	if strings.Contains(acpRoleConfig(model.AgentInspector), `"read":"deny"`) {
		t.Fatal("reviewers keep read access")
	}

	builder := acpRoleConfig(model.AgentBuilder)
	if !strings.Contains(builder, `"external_directory":"deny"`) || strings.Contains(builder, `"edit":"deny"`) {
		t.Fatalf("builder config = %s", builder)
	}
	for _, r := range []model.AgentRole{model.AgentArchitect, model.AgentForeman, model.AgentInspector, model.AgentCataloger} {
		c := acpRoleConfig(r)
		for _, tool := range []string{"edit", "write", "patch", "apply_patch", "bash", "shell", "execute", "external_directory"} {
			if !strings.Contains(c, `"`+tool+`":"deny"`) {
				t.Fatalf("%s config must deny %s: %s", r, tool, c)
			}
		}
	}
}

func TestACPUnknownModelFailsBeforePrompt(t *testing.T) {
	_, err := runFake(t, fakeHarness(t, "ok"), model.AgentRequest{Role: model.AgentBuilder, ProviderID: "anthropic", ModelID: "claude", Prompt: "go"})
	if err == nil || !errors.Is(err, model.ErrPermanent) || !strings.Contains(err.Error(), "anthropic/claude") || !strings.Contains(err.Error(), "log in to its provider") {
		t.Fatalf("err = %v", err)
	}
}

func TestACPPermissionPolicy(t *testing.T) {
	ws := t.TempDir()
	cases := []struct {
		role       model.AgentRole
		kind, path string
		want       string
	}{
		{model.AgentBuilder, "edit", ws + "/main.go", "yes"},
		{model.AgentBuilder, "read", "/etc/passwd", "no"},
		{model.AgentBuilder, "edit", ws + "/../other/x.go", "no"},
		{model.AgentInspector, "read", ws + "/main.go", "yes"},
		{model.AgentInspector, "edit", ws + "/main.go", "no"},
		{model.AgentInspector, "execute", ws, "no"},
		{model.AgentChat, "read", ws + "/main.go", "no"},
	}
	for _, c := range cases {
		res, err := runFake(t, fakeHarness(t, "permission", "ACP_FAKE_KIND="+c.kind, "ACP_FAKE_PATH="+c.path),
			model.AgentRequest{Role: c.role, WorkspaceDir: ws, Prompt: "go"})
		if err != nil {
			t.Fatal(err)
		}
		if res.Text != c.want {
			t.Fatalf("%s %s %s: answered %q, want %q", c.role, c.kind, c.path, res.Text, c.want)
		}
	}
}

func TestACPFailures(t *testing.T) {
	_, err := runFake(t, fakeHarness(t, "quota"), model.AgentRequest{Role: model.AgentBuilder, Prompt: "go"})
	if err == nil || !strings.Contains(err.Error(), "Go usage limit exceeded") || !errors.Is(err, model.ErrPermanent) {
		t.Fatalf("quota err = %v", err)
	}
	_, err = runFake(t, fakeHarness(t, "funds"), model.AgentRequest{Role: model.AgentBuilder, Prompt: "go"})
	if err == nil || !strings.Contains(err.Error(), "Insufficient account funds") || !errors.Is(err, model.ErrPermanent) {
		t.Fatalf("funds err = %v", err)
	}
	_, err = runFake(t, fakeHarness(t, "refusal"), model.AgentRequest{Role: model.AgentBuilder, Prompt: "go"})
	if err == nil || !strings.Contains(err.Error(), "refusal") {
		t.Fatalf("refusal err = %v", err)
	}
	_, err = runFake(t, fakeHarness(t, "crash"), model.AgentRequest{Role: model.AgentBuilder, Prompt: "go"})
	if err == nil || !strings.Contains(err.Error(), "provider exploded") {
		t.Fatalf("crash err = %v", err)
	}
}

func TestACPCancel(t *testing.T) {
	h := fakeHarness(t, "hang")
	ctx := context.Background()
	ses, err := h.Start(ctx, model.AgentRequest{Role: model.AgentBuilder, WorkspaceDir: t.TempDir(), Prompt: "go"})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Cancel(ctx, ses.ID()); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Result(ctx, ses.ID()); err == nil || err.Error() != "cancelled" {
		t.Fatalf("err = %v", err)
	}
	if err := h.Cancel(ctx, "nope"); err != model.ErrAgentSessionNotFound {
		t.Fatalf("unknown session err = %v", err)
	}
}

func TestACPModels(t *testing.T) {
	models, err := fakeHarness(t, "ok").Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 3 || models[1].ProviderID != "opencode-go" || models[1].ModelID != "kimi" || models[1].Name != "opencode-go/Kimi" {
		t.Fatalf("models = %+v", models)
	}
}

func TestACPRecordsHTTPMCPCapabilityFromInitialize(t *testing.T) {
	for _, c := range []struct {
		env  []string
		want bool
	}{{[]string{"ACP_FAKE_HTTP_MCP=1"}, true}, {nil, false}} {
		h := fakeHarness(t, "ok", c.env...)
		h.Provider = "claude"
		if got := h.SupportsHTTPMCP(context.Background()); got != c.want {
			t.Fatalf("env %v: SupportsHTTPMCP = %v", c.env, got)
		}
	}
}

func TestACPCapableNonClaudeReceivesHub(t *testing.T) {
	h := fakeHarness(t, "ok", "ACP_FAKE_HTTP_MCP=1", "ACP_FAKE_CODEX=1")
	h.Provider = "codex"
	if !h.SupportsHTTPMCP(context.Background()) {
		t.Fatal("HTTP MCP capability was not picked up")
	}
	res, err := runFake(t, h, model.AgentRequest{
		Role:   model.AgentChat,
		MCPHub: true,
		MCP:    []model.MCPServer{{Name: "legos", Transport: model.MCPHTTP, URL: "http://localhost/hub"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Text, `\"name\":\"legos\"`) {
		t.Fatalf("session/new did not receive the hub: %s", res.Text)
	}
}

func TestACPServerWideAllowAdmitsEveryToolOfThatServer(t *testing.T) {
	if serverEntry("mcp__legos__github__get_pr") != "mcp__legos" || serverEntry("mcp__docs__read") != "mcp__docs" {
		t.Fatalf("serverEntry: %s %s", serverEntry("mcp__legos__github__get_pr"), serverEntry("mcp__docs__read"))
	}
}

func TestACPUnqualifiedModelsUseHarnessProvider(t *testing.T) {
	h := fakeHarness(t, "ok")
	h.Provider = "claude"
	models, err := h.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if m := models[2]; m.ProviderID != "claude" || m.ModelID != "sonnet" {
		t.Fatalf("models = %+v", models)
	}
	res, err := runFake(t, h, model.AgentRequest{Role: model.AgentBuilder, ProviderID: "claude", ModelID: "sonnet", Prompt: "go"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Text, `"model":"model=sonnet"`) {
		t.Fatalf("text = %s", res.Text)
	}
}

func TestACPHarnessName(t *testing.T) {
	if n := NewACPHarness([]string{"/opt/homebrew/bin/claude-agent-acp"}, "").Name(); n != "claude-acp" {
		t.Fatalf("name = %s", n)
	}
	if n := NewACPHarness([]string{"npx", "@agentclientprotocol/claude-agent-acp"}, "").Name(); n != "claude-acp" {
		t.Fatalf("wrapped name = %s", n)
	}
	if n := NewACPHarness([]string{"opencode", "acp"}, "").Name(); n != "opencode-acp" {
		t.Fatalf("name = %s", n)
	}
}

func TestACPKeptSessionTakesFurtherPrompts(t *testing.T) {
	h := fakeHarness(t, "multi")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ws := t.TempDir()
	ses, err := h.Start(ctx, model.AgentRequest{Role: model.AgentForeman, Prompt: "first", WorkspaceDir: ws, Keep: true})
	if err != nil {
		t.Fatal(err)
	}
	res, err := h.Result(ctx, ses.ID())
	if err != nil || res.Text != "turn 1: first" || res.CostMicros != 10000 {
		t.Fatalf("first turn: %+v, %v", res, err)
	}
	if res.ContextUsed != 5000 || res.ContextSize != 200000 {
		t.Fatalf("the latest usage_update sets context use and window: %+v", res)
	}
	var streamed string
	next, err := h.Continue(ctx, ses.ID(), model.AgentRequest{Role: model.AgentForeman, Prompt: "second", WorkspaceDir: ws, OnText: func(s string) { streamed += s }})
	if err != nil {
		t.Fatal(err)
	}
	res, err = h.Result(ctx, next.ID())
	if err != nil || res.Text != "turn 2: second" || res.CostMicros != 10000 || res.TokensOut != 2 {
		t.Fatalf("a continued turn reports its own text and cost: %+v, %v", res, err)
	}
	if res.ContextUsed != 0 || res.ContextSize != 0 {
		t.Fatalf("context use resets per turn: %+v", res)
	}
	if streamed != "turn 2: second" {
		t.Fatalf("a continued turn streams to its own OnText: %q", streamed)
	}
	h.Close(ses.ID())
	if _, err := h.Continue(ctx, ses.ID(), model.AgentRequest{Prompt: "third"}); !errors.Is(err, model.ErrAgentSessionNotFound) {
		t.Fatalf("continue after Close: %v", err)
	}
}

func TestACPSessionWithoutKeepIsNotContinuable(t *testing.T) {
	h := fakeHarness(t, "multi")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ses, err := h.Start(ctx, model.AgentRequest{Role: model.AgentArchitect, Prompt: "one", WorkspaceDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Result(ctx, ses.ID()); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Continue(ctx, ses.ID(), model.AgentRequest{Prompt: "two"}); !errors.Is(err, model.ErrAgentSessionNotFound) {
		t.Fatalf("continue without Keep: %v", err)
	}
}

func TestACPIdleKeptSessionExpires(t *testing.T) {
	h := fakeHarness(t, "multi")
	h.IdleTTL = 100 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ses, err := h.Start(ctx, model.AgentRequest{Role: model.AgentForeman, Prompt: "first", WorkspaceDir: t.TempDir(), Keep: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Result(ctx, ses.ID()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		h.mu.Lock()
		n := len(h.kept)
		h.mu.Unlock()
		if n == 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := h.Continue(ctx, ses.ID(), model.AgentRequest{Prompt: "late"}); !errors.Is(err, model.ErrAgentSessionNotFound) {
		t.Fatalf("an idle session must expire: %v", err)
	}
}

func TestACPContinueRacingCloseLeavesNothingParked(t *testing.T) {
	for i := 0; i < 8; i++ {
		h := fakeHarness(t, "multi")
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		ses, err := h.Start(ctx, model.AgentRequest{Role: model.AgentForeman, Prompt: "first", WorkspaceDir: t.TempDir(), Keep: true})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.Result(ctx, ses.ID()); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		var next model.AgentSession
		wg.Add(2)
		go func() { defer wg.Done(); next, _ = h.Continue(ctx, ses.ID(), model.AgentRequest{Prompt: "second"}) }()
		go func() { defer wg.Done(); h.Close(ses.ID()) }()
		wg.Wait()
		if next != nil {
			_, _ = h.Result(ctx, next.ID())
		}
		h.mu.Lock()
		parked := len(h.kept)
		h.mu.Unlock()
		cancel()
		if parked != 0 {
			t.Fatalf("iteration %d: a closed session stayed parked", i)
		}
	}
}

func TestACPSteerInjectsIntoRunningTurn(t *testing.T) {
	h := fakeHarness(t, "steer")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ses, err := h.Start(ctx, model.AgentRequest{Role: model.AgentBuilder, Prompt: "go", WorkspaceDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Steer(ctx, ses.ID(), "use the helper in util.ts"); err != nil {
		t.Fatalf("steer: %v", err)
	}
	res, err := h.Result(ctx, ses.ID())
	if err != nil || res.Text != "steered: use the helper in util.ts" {
		t.Fatalf("result %q, %v", res.Text, err)
	}
	if err := h.Steer(ctx, ses.ID(), "late"); !errors.Is(err, model.ErrAgentSessionNotFound) {
		t.Fatalf("steer after the turn: %v", err)
	}
}

func TestACPSteerRacingTeardownIsSessionGone(t *testing.T) {
	h := fakeHarness(t, "steer-exit")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ses, err := h.Start(ctx, model.AgentRequest{Role: model.AgentBuilder, Prompt: "go", WorkspaceDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Steer(ctx, ses.ID(), "hi"); !errors.Is(err, model.ErrAgentSessionNotFound) {
		t.Fatalf("steer while the agent exits: %v; want ErrAgentSessionNotFound (a 409, not a 500)", err)
	}
}

func TestACPSteerUnsupported(t *testing.T) {
	h := fakeHarness(t, "hang")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ses, err := h.Start(ctx, model.AgentRequest{Role: model.AgentBuilder, Prompt: "go", WorkspaceDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Cancel(ctx, ses.ID())
	if err := h.Steer(ctx, ses.ID(), "hi"); !errors.Is(err, model.ErrSteeringUnsupported) {
		t.Fatalf("got %v", err)
	}
}

func TestACPImageBlock(t *testing.T) {
	h := fakeHarness(t, "echo")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ws := t.TempDir()
	png := []byte("\x89PNG\r\n\x1a\nbytes")
	jpg := []byte("\xff\xd8\xffjpg")
	imgs := []model.AgentAttachment{{Name: "a.png", MediaType: "image/png", Data: png}, {Name: "b.jpg", MediaType: "image/jpeg", Data: jpg}}
	want := func(text string) string {
		b, _ := json.Marshal([]any{
			map[string]any{"type": "image", "mimeType": "image/png", "data": base64.StdEncoding.EncodeToString(png)},
			map[string]any{"type": "image", "mimeType": "image/jpeg", "data": base64.StdEncoding.EncodeToString(jpg)},
			map[string]any{"type": "text", "text": text},
		})
		return string(b)
	}
	ses, err := h.Start(ctx, model.AgentRequest{Role: model.AgentChat, Prompt: "look", WorkspaceDir: ws, Keep: true, Attachments: imgs})
	if err != nil {
		t.Fatal(err)
	}
	res, err := h.Result(ctx, ses.ID())
	if err != nil || res.Text != want("look") {
		t.Fatalf("start prompt = %q, %v", res.Text, err)
	}
	next, err := h.Continue(ctx, ses.ID(), model.AgentRequest{Role: model.AgentChat, Prompt: "again", WorkspaceDir: ws, Attachments: imgs})
	if err != nil {
		t.Fatal(err)
	}
	res, err = h.Result(ctx, next.ID())
	if err != nil || res.Text != want("again") {
		t.Fatalf("continue prompt = %q, %v", res.Text, err)
	}
}

func TestACPFileBlocks(t *testing.T) {
	pdf := []byte("%PDF-1.4 body")
	txt := []byte("hello\nworld")
	atts := []model.AgentAttachment{
		{Name: "my report.pdf", MediaType: "application/pdf", Data: pdf},
		{Name: "n.txt", MediaType: "text/plain", Data: txt},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	run := func(h *ACPHarness) (string, error) {
		ses, err := h.Start(ctx, model.AgentRequest{Role: model.AgentChat, Prompt: "q", WorkspaceDir: t.TempDir(), Attachments: atts})
		if err != nil {
			return "", err
		}
		res, err := h.Result(ctx, ses.ID())
		return res.Text, err
	}

	got, err := run(fakeHarness(t, "echo", "ACP_FAKE_EMBEDDED=1"))
	b64 := base64.StdEncoding.EncodeToString
	want, _ := json.Marshal([]any{
		map[string]any{"type": "resource", "resource": map[string]any{"uri": "file:///attachments/my%20report.pdf", "mimeType": "application/pdf", "blob": b64(pdf)}},
		map[string]any{"type": "resource", "resource": map[string]any{"uri": "file:///attachments/n.txt", "mimeType": "text/plain", "blob": b64(txt)}},
		map[string]any{"type": "text", "text": "q"},
	})
	if err != nil || got != string(want) {
		t.Fatalf("with embeddedContext: %q, %v", got, err)
	}

	if _, err := run(fakeHarness(t, "echo")); !errors.Is(err, model.ErrPermanent) || !strings.Contains(err.Error(), "cannot read PDF") {
		t.Fatalf("pdf without embeddedContext: %v", err)
	}
	atts = atts[1:]
	got, err = run(fakeHarness(t, "echo"))
	want, _ = json.Marshal([]any{
		map[string]any{"type": "text", "text": "Attached file n.txt:\n<file>\nhello\nworld\n</file>"},
		map[string]any{"type": "text", "text": "q"},
	})
	if err != nil || got != string(want) {
		t.Fatalf("text without embeddedContext: %q, %v", got, err)
	}
}

func TestACPNoImagesPayloadUnchanged(t *testing.T) {
	h := fakeHarness(t, "echo")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ws := t.TempDir()
	const want = `[{"text":"hi","type":"text"}]`
	ses, err := h.Start(ctx, model.AgentRequest{Role: model.AgentChat, Prompt: "hi", WorkspaceDir: ws, Keep: true})
	if err != nil {
		t.Fatal(err)
	}
	res, err := h.Result(ctx, ses.ID())
	if err != nil || res.Text != want {
		t.Fatalf("start prompt = %q, %v", res.Text, err)
	}
	next, err := h.Continue(ctx, ses.ID(), model.AgentRequest{Role: model.AgentChat, Prompt: "hi", WorkspaceDir: ws})
	if err != nil {
		t.Fatal(err)
	}
	res, err = h.Result(ctx, next.ID())
	if err != nil || res.Text != want {
		t.Fatalf("continue prompt = %q, %v", res.Text, err)
	}
}

func TestACPRepoChatGetsReadOnlyToolsWithSecretDenials(t *testing.T) {
	h := fakeHarness(t, "ok")
	h.Provider = "claude"
	res, err := runFake(t, h, model.AgentRequest{Role: model.AgentChat, ProviderID: "claude", ModelID: "sonnet", Prompt: "go", RepoAccess: true})
	if err != nil {
		t.Fatal(err)
	}
	var s struct{ Meta, Set string }
	if err := json.Unmarshal([]byte(res.Text), &s); err != nil {
		t.Fatalf("reply %q: %v", res.Text, err)
	}
	want := `{"claudeCode":{"options":{"disallowedTools":["Agent","Task","Read(./.env)","Read(./.env.*)","Read(./**/.env)","Read(./**/*.pem)","Read(./**/*.key)","Read(./.git/**)","Read(./**/.env.*)"],"extraArgs":{"settings":"{\"permissions\":{\"ask\":[\"Read\",\"Grep\",\"Glob\",\"Bash\",\"Edit\",\"Write\",\"MultiEdit\",\"NotebookEdit\"]}}"},"settingSources":[],"strictMcpConfig":true,"tools":["Read","Grep","Glob","Bash","Edit","Write","MultiEdit","NotebookEdit"]}}}`
	if s.Meta != want {
		t.Fatalf("repo chat meta = %s\nwant %s", s.Meta, want)
	}
	if s.Set != "model=sonnet" {
		t.Fatalf("repo chat config calls = %q; want the model only, as plan mode would refuse calls sent for approval", s.Set)
	}
}

func TestACPRepoChatOpenCodeConfigKeepsReadTools(t *testing.T) {
	res, err := runFake(t, fakeHarness(t, "ok"), model.AgentRequest{Role: model.AgentChat, Prompt: "go", RepoAccess: true})
	if err != nil {
		t.Fatal(err)
	}
	var s struct{ Config string }
	if err := json.Unmarshal([]byte(res.Text), &s); err != nil {
		t.Fatalf("reply %q: %v", res.Text, err)
	}
	for _, tool := range []string{"read", "grep", "glob", "list"} {
		if strings.Contains(s.Config, `"`+tool+`":"deny"`) {
			t.Fatalf("repo chat must keep %s: %s", tool, s.Config)
		}
	}
	for _, tool := range []string{"webfetch", "websearch", "task", "skill", "todowrite", "todoread"} {
		if !strings.Contains(s.Config, `"`+tool+`":"deny"`) {
			t.Fatalf("repo chat config must deny %s: %s", tool, s.Config)
		}
	}
	for _, tool := range []string{"shell", "execute", "external_directory"} {
		if !strings.Contains(s.Config, `"`+tool+`":"deny"`) {
			t.Fatalf("repo chat config must deny %s: %s", tool, s.Config)
		}
	}
	for _, tool := range []string{"edit", "write", "patch", "apply_patch", "bash"} {
		if !strings.Contains(s.Config, `"`+tool+`":"ask"`) {
			t.Fatalf("repo chat config must ask for %s: %s", tool, s.Config)
		}
	}
	plain, err := runFake(t, fakeHarness(t, "ok"), model.AgentRequest{Role: model.AgentChat, Prompt: "go"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plain.Text, `\"read\":\"deny\"`) {
		t.Fatalf("plain chat must still lose read: %s", plain.Text)
	}
}

func TestACPRepoChatPermissionPolicy(t *testing.T) {
	ws := t.TempDir()
	cases := []struct {
		repo       bool
		kind, path string
		want       string
	}{
		{true, "read", ws + "/main.go", "yes"},
		{true, "search", ws, "yes"},
		{true, "think", ws, "yes"},
		{true, "read", "/etc/passwd", "no"},
		{true, "read", ws + "/../other/.env", "no"},
		{true, "edit", ws + "/main.go", "no"},
		{true, "delete", ws + "/main.go", "no"},
		{true, "move", ws + "/main.go", "no"},
		{true, "execute", ws, "no"},
		{true, "fetch", ws, "no"},
		{false, "read", ws + "/main.go", "no"},
		{false, "search", ws, "no"},
	}
	for _, c := range cases {
		res, err := runFake(t, fakeHarness(t, "permission", "ACP_FAKE_KIND="+c.kind, "ACP_FAKE_PATH="+c.path),
			model.AgentRequest{Role: model.AgentChat, WorkspaceDir: ws, Prompt: "go", RepoAccess: c.repo})
		if err != nil {
			t.Fatal(err)
		}
		if res.Text != c.want {
			t.Fatalf("repo=%v %s %s: answered %q, want %q", c.repo, c.kind, c.path, res.Text, c.want)
		}
	}
}

func TestACPRepoChatSendsShellAndEditsToApproval(t *testing.T) {
	ws := t.TempDir()
	cases := []struct {
		kind, tool, path, input string
		approve                 bool
		want, wantTool          string
	}{
		{"execute", "Bash", "", `{"command":"go build ./..."}`, true, "yes", "Bash"},
		{"execute", "Bash", "", `{"command":"go build ./..."}`, false, "no", "Bash"},
		{"edit", "Edit", ws + "/main.go", `{"file_path":"main.go"}`, true, "yes", "Edit"},
		{"edit", "Write", ws + "/main.go", `{"file_path":"main.go"}`, false, "no", "Write"},
		{"edit", "Edit", ws + "/../other/main.go", "", true, "no", ""},
		{"edit", "Edit", "/etc/hosts", "", true, "no", ""},
		{"execute", "", "", `{"command":["git","status"]}`, true, "yes", "execute"},
	}
	for _, c := range cases {
		env := []string{"ACP_FAKE_KIND=" + c.kind, "ACP_FAKE_TOOLNAME=" + c.tool, "ACP_FAKE_PATH=" + c.path, "ACP_FAKE_INPUT=" + c.input}
		var asked []model.PermissionRequest
		res, err := runFake(t, fakeHarness(t, "permission", env...), model.AgentRequest{Role: model.AgentChat, WorkspaceDir: ws, Prompt: "go", RepoAccess: true,
			OnPermission: func(_ context.Context, p model.PermissionRequest) bool { asked = append(asked, p); return c.approve }})
		if err != nil {
			t.Fatal(err)
		}
		if res.Text != c.want {
			t.Fatalf("%+v: answered %q", c, res.Text)
		}
		if c.wantTool == "" {
			if len(asked) != 0 {
				t.Fatalf("%+v: a write outside the folder must not reach the user: %+v", c, asked)
			}
			continue
		}
		if len(asked) != 1 || asked[0].Server != model.RepoToolServer || asked[0].Tool != c.wantTool {
			t.Fatalf("%+v: asked %+v", c, asked)
		}
	}
}

func TestACPChatPermissionSurvivesContinue(t *testing.T) {
	ws := t.TempDir()
	for _, c := range []struct {
		repo bool
		want string
	}{{true, "yes"}, {false, "no"}} {
		h := fakeHarness(t, "permission", "ACP_FAKE_KIND=read", "ACP_FAKE_PATH="+ws+"/main.go")
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		ses, err := h.Start(ctx, model.AgentRequest{Role: model.AgentChat, WorkspaceDir: ws, Prompt: "one", Keep: true, RepoAccess: c.repo})
		if err != nil {
			t.Fatal(err)
		}
		if res, err := h.Result(ctx, ses.ID()); err != nil || res.Text != c.want {
			t.Fatalf("repo=%v first turn: %q, %v", c.repo, res.Text, err)
		}
		// a continued prompt cannot widen (or narrow) what the session was started with
		next, err := h.Continue(ctx, ses.ID(), model.AgentRequest{Role: model.AgentChat, WorkspaceDir: ws, Prompt: "two", RepoAccess: !c.repo})
		if err != nil {
			t.Fatal(err)
		}
		if res, err := h.Result(ctx, next.ID()); err != nil || res.Text != c.want {
			t.Fatalf("repo=%v continued turn: %q, %v", c.repo, res.Text, err)
		}
		h.Close(ses.ID())
		cancel()
	}
}

func TestACPReadStepTargetIsWorkspaceRelative(t *testing.T) {
	var steps []model.AgentStep
	ws := t.TempDir()
	_, err := runFake(t, fakeHarness(t, "read-steps"), model.AgentRequest{
		Role: model.AgentChat, WorkspaceDir: ws, Prompt: "go", RepoAccess: true,
		OnStep: func(s model.AgentStep) { steps = append(steps, s) },
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []model.AgentStep{
		{N: 1, Tools: []model.AgentTool{{Name: "Read File", Kind: "read", Target: "backend/internal/usecase/chat.go"}}},
		{N: 2, Tools: []model.AgentTool{{Name: "Read File", Kind: "read", Target: "go.mod"}}},
		{N: 3, Tools: []model.AgentTool{{Name: "grep", Kind: "search", Target: "decidePlanGate"}}},
	}
	if fmt.Sprint(steps) != fmt.Sprint(want) {
		t.Fatalf("steps = %+v\nwant   %+v", steps, want)
	}
}

func TestACPRepoChatPermissionChecksRawInputPaths(t *testing.T) {
	ws := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(outside+"/secret", []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside+"/secret", ws+"/link.txt"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, ws+"/linkdir"); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, kind, path, input, want string
	}{
		{"grep path outside", "search", "", `{"pattern":"root","path":"/etc"}`, "no"},
		{"grep path inside", "search", "", `{"pattern":"root","path":"` + ws + `/sub"}`, "yes"},
		{"grep relative path", "search", "", `{"pattern":"x","path":"sub"}`, "yes"},
		{"grep relative escape", "search", "", `{"pattern":"x","path":"../x"}`, "no"},
		{"grep no path", "search", "", `{"pattern":"x"}`, "yes"},
		{"glob absolute pattern outside", "search", "", `{"pattern":"/etc/*"}`, "no"},
		{"glob dotdot pattern", "search", "", `{"pattern":"../**/*.go"}`, "no"},
		{"glob plain pattern", "search", "", `{"pattern":"**/*.go"}`, "yes"},
		{"glob absolute pattern inside", "search", "", `{"pattern":"` + ws + `/**/*.go"}`, "yes"},
		{"read file_path outside", "read", "", `{"file_path":"/etc/hosts"}`, "no"},
		{"read filePath outside", "read", "", `{"filePath":"/etc/hosts"}`, "no"},
		{"read file_path inside", "read", "", `{"file_path":"` + ws + `/main.go"}`, "yes"},
		{"read relative", "read", "", `{"file_path":"main.go"}`, "yes"},
		{"read names no path", "read", "", `{}`, "no"},
		{"read location inside, input outside", "read", ws + "/main.go", `{"file_path":"/etc/hosts"}`, "no"},
		{"read symlink file", "read", "", `{"file_path":"` + ws + `/link.txt"}`, "no"},
		{"read through symlink dir", "read", ws + "/linkdir/secret", "", "no"},
		{"read home tilde", "read", "~/.ssh/id_rsa", `{"file_path":"~/.ssh/id_rsa"}`, "no"},
		{"read home tilde input only", "read", "", `{"file_path":"~/.ssh/id_rsa"}`, "no"},
		{"grep home", "search", "", `{"pattern":"x","path":"~"}`, "no"},
		{"glob home pattern", "search", "", `{"pattern":"~/.ssh/*"}`, "no"},
	}
	for _, c := range cases {
		res, err := runFake(t, fakeHarness(t, "permission", "ACP_FAKE_KIND="+c.kind, "ACP_FAKE_PATH="+c.path, "ACP_FAKE_INPUT="+c.input),
			model.AgentRequest{Role: model.AgentChat, WorkspaceDir: ws, Prompt: "go", RepoAccess: true})
		if err != nil {
			t.Fatal(err)
		}
		if res.Text != c.want {
			t.Fatalf("%s: answered %q, want %q", c.name, res.Text, c.want)
		}
	}
}

func TestACPChatMayReadOnlyItsOwnToolResults(t *testing.T) {
	ws, home := t.TempDir(), t.TempDir()
	own := home + "/projects/-ws/fake-ses/tool-results/mcp-x.txt"
	other := home + "/projects/-ws/other-ses/tool-results/mcp-x.txt"
	cases := []struct {
		name  string
		repo  bool
		kind  string
		input string
		want  string
	}{
		{"repo chat reads own spill", true, "read", `{"file_path":"` + own + `"}`, "yes"},
		{"repo chat greps own spill", true, "search", `{"pattern":"^diff","path":"` + own + `"}`, "yes"},
		{"plain chat reads own spill", false, "read", `{"file_path":"` + own + `"}`, "yes"},
		{"another session's spill", true, "read", `{"file_path":"` + other + `"}`, "no"},
		{"escapes the spill dir", true, "read", `{"file_path":"` + home + `/projects/-ws/fake-ses/tool-results/../../../settings.json"}`, "no"},
		{"session transcript beside it", true, "read", `{"file_path":"` + home + `/projects/-ws/fake-ses.jsonl"}`, "no"},
		{"spill path but an edit", true, "edit", `{"file_path":"` + own + `"}`, "no"},
	}
	for _, c := range cases {
		h := fakeHarness(t, "permission", "ACP_FAKE_KIND="+c.kind, "ACP_FAKE_INPUT="+c.input)
		h.Provider = "claude"
		res, err := runFake(t, h, model.AgentRequest{Role: model.AgentChat, WorkspaceDir: ws, Prompt: "go", RepoAccess: c.repo,
			Env: []string{"CLAUDE_CONFIG_DIR=" + home}})
		if err != nil {
			t.Fatal(err)
		}
		if res.Text != c.want {
			t.Fatalf("%s: answered %q, want %q", c.name, res.Text, c.want)
		}
	}
}

func TestWithinResolvesSymlinks(t *testing.T) {
	ws := t.TempDir()
	outside := t.TempDir()
	_ = os.WriteFile(ws+"/in.txt", []byte("x"), 0o644)
	_ = os.WriteFile(outside+"/out.txt", []byte("x"), 0o644)
	_ = os.Symlink(outside+"/out.txt", ws+"/link.txt")
	_ = os.Symlink(outside, ws+"/linkdir")
	for path, want := range map[string]bool{
		ws + "/in.txt":          true,
		ws + "/new/file.txt":    true,
		ws:                      true,
		ws + "/link.txt":        false,
		ws + "/linkdir/out.txt": false,
		ws + "/linkdir/nope":    false,
		outside + "/out.txt":    false,
	} {
		if got := within(ws, path); got != want {
			t.Errorf("within(ws, %s) = %v, want %v", path, got, want)
		}
	}
	real, _ := filepath.EvalSymlinks(ws)
	if real != ws {
		if !within(ws, real+"/in.txt") || !within(real, ws+"/in.txt") {
			t.Errorf("a workspace and its real path must contain each other's files")
		}
	}
	dir := t.TempDir()
	alias := filepath.Join(dir, "alias")
	if err := os.Symlink(ws, alias); err != nil {
		t.Fatal(err)
	}
	if !within(alias, ws+"/in.txt") || !within(ws, alias+"/in.txt") {
		t.Errorf("a symlinked workspace path must contain its own files")
	}
}

func TestACPStepTargetFromPathInputs(t *testing.T) {
	ws := t.TempDir()
	c := &acpConn{workspace: ws}
	for _, tc := range []struct {
		input map[string]any
		want  string
	}{
		{map[string]any{"filePath": ws + "/a/b.go"}, "a/b.go"},
		{map[string]any{"path": ws + "/a/b.go"}, "a/b.go"},
		{map[string]any{"path": ws}, "."},
		{map[string]any{"file_path": ws}, "."},
	} {
		if got := c.target(&acpTool{input: tc.input}); got != tc.want {
			t.Errorf("target(%v) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestACPNoticesStayOutOfTheReply(t *testing.T) {
	res, err := runFake(t, fakeHarness(t, "notice"), model.AgentRequest{Role: model.AgentBuilder, Prompt: "go"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "answer notices=true" {
		t.Fatalf("text = %q", res.Text)
	}
}

func TestACPToolCallReturnedAsDSMLTextIsRetryable(t *testing.T) {
	res, err := runFake(t, fakeHarness(t, "dsml"), model.AgentRequest{Role: model.AgentBuilder, Prompt: "go"})
	if !errors.Is(err, model.ErrToolCallAsText) || errors.Is(err, model.ErrPermanent) || strings.Contains(err.Error(), "DSML") {
		t.Fatalf("err = %v", err)
	}
	if res.Text != "" || res.TokensIn != 7 || res.TokensOut != 3 {
		t.Fatalf("result = %+v", res)
	}
	for _, sc := range []string{"dsml-after-tool"} {
		if _, err := runFake(t, fakeHarness(t, sc), model.AgentRequest{Role: model.AgentBuilder, Prompt: "go"}); !errors.Is(err, model.ErrToolCallAsText) {
			t.Fatalf("%s err = %v", sc, err)
		}
	}
	for sc, want := range map[string]string{"dsml-quote": "DSML", "dsml-then-tool": "done"} {
		if res, err := runFake(t, fakeHarness(t, sc), model.AgentRequest{Role: model.AgentBuilder, Prompt: "go"}); err != nil || !strings.Contains(res.Text, want) {
			t.Fatalf("%s: %q %v", sc, res.Text, err)
		}
	}
	res, err = runFake(t, fakeHarness(t, "dsml-word"), model.AgentRequest{Role: model.AgentBuilder, Prompt: "go"})
	if err != nil || !strings.Contains(res.Text, "DSML") {
		t.Fatalf("plain word: %q %v", res.Text, err)
	}
}

func TestACPEmptyReplyAfterWarningNoticeFailsWithTheNotice(t *testing.T) {
	_, err := runFake(t, fakeHarness(t, "notice-empty"), model.AgentRequest{Role: model.AgentBuilder, Prompt: "go"})
	if err == nil || errors.Is(err, model.ErrPermanent) || !strings.Contains(err.Error(), "Hook blocked no force pushes") || strings.Contains(err.Error(), "fyi") {
		t.Fatalf("err = %v", err)
	}
}
