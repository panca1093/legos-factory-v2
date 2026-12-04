package hub

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"legos-factory/backend/internal/store"
)

type fakeUp struct {
	tools []Tool
	calls []string
}

func (f *fakeUp) Tools(context.Context, Session) ([]Tool, error) { return f.tools, nil }
func (f *fakeUp) Call(_ context.Context, _ Session, name string, args json.RawMessage) (string, error) {
	f.calls = append(f.calls, name+" "+string(args))
	return "ran " + name, nil
}

type fakeGuard struct {
	allow  bool
	reason string
	seen   []string
}

func (g *fakeGuard) Check(_ context.Context, _ Session, server, tool string, ro bool, _ json.RawMessage) (bool, string, error) {
	g.seen = append(g.seen, server+"/"+tool)
	return g.allow, g.reason, nil
}

type fakeSkills struct{ files []string }

func (fakeSkills) ForPersona(_ context.Context, id string) ([]SkillInfo, error) {
	if id != "p1" {
		return nil, nil
	}
	return []SkillInfo{{"review", "Review a diff"}}, nil
}
func (fakeSkills) Read(context.Context, string, string) (string, error) { return "BODY", nil }
func (f *fakeSkills) ReadFile(_ context.Context, _, _, path string) (string, error) {
	f.files = append(f.files, path)
	return "FILE", nil
}

var sess = Session{UserID: "u", PersonaID: "p1", ChatID: "c"}

func rpc(t *testing.T, h *Hub, s Session, method string, params any) map[string]any {
	t.Helper()
	req, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	out, err := h.Handle(context.Background(), s, req)
	if err != nil || out == nil {
		t.Fatalf("%s: %v %s", method, err, out)
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func newHub(allow bool, reason string) (*Hub, *fakeUp, *fakeGuard) {
	up := &fakeUp{tools: []Tool{
		{Name: "github__get_pr", Description: "d", InputSchema: json.RawMessage(`{"type":"object","properties":{"n":{}}}`), ReadOnly: true},
		{Name: "github__merge"},
	}}
	g := &fakeGuard{allow: allow, reason: reason}
	return &Hub{Up: up, Guard: g}, up, g
}

func TestInitializeNegotiatesVersionAndNotificationHasNoReply(t *testing.T) {
	h, _, _ := newHub(true, "")
	for _, c := range []struct{ ask, want string }{{"2025-03-26", "2025-03-26"}, {"2025-06-18", "2025-06-18"}, {"1999-01-01", "2025-06-18"}} {
		res := rpc(t, h, sess, "initialize", map[string]any{"protocolVersion": c.ask})["result"].(map[string]any)
		if res["protocolVersion"] != c.want {
			t.Fatalf("%s -> %v", c.ask, res["protocolVersion"])
		}
	}
	out, err := h.Handle(context.Background(), sess, []byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`))
	if out != nil || err != nil {
		t.Fatalf("notification: %s %v", out, err)
	}
	if rpc(t, h, sess, "ping", nil)["result"] == nil {
		t.Fatal("ping")
	}
}

func TestToolsListShapeAndDefaultSchema(t *testing.T) {
	h, _, _ := newHub(true, "")
	tools := rpc(t, h, sess, "tools/list", nil)["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 2 {
		t.Fatalf("tools: %v", tools)
	}
	first := tools[0].(map[string]any)
	if first["name"] != "github__get_pr" || first["inputSchema"].(map[string]any)["type"] != "object" {
		t.Fatalf("first: %v", first)
	}
	if tools[1].(map[string]any)["inputSchema"].(map[string]any)["type"] != "object" {
		t.Fatalf("no schema must default: %v", tools[1])
	}
}

func callText(t *testing.T, m map[string]any) (string, bool) {
	t.Helper()
	res := m["result"].(map[string]any)
	c := res["content"].([]any)[0].(map[string]any)
	return c["text"].(string), res["isError"].(bool)
}

func TestToolsCallAllowedDeniedExpiredUnknown(t *testing.T) {
	h, up, g := newHub(true, "")
	txt, isErr := callText(t, rpc(t, h, sess, "tools/call", map[string]any{"name": "github__merge", "arguments": map[string]any{"n": 1}}))
	if isErr || txt != "ran github__merge" || up.calls[0] != `github__merge {"n":1}` || g.seen[0] != "github/merge" {
		t.Fatalf("allowed: %q %v %v %v", txt, isErr, up.calls, g.seen)
	}
	h, up, _ = newHub(false, "")
	txt, isErr = callText(t, rpc(t, h, sess, "tools/call", map[string]any{"name": "github__merge"}))
	if !isErr || txt != "The owner denied this call." || len(up.calls) != 0 {
		t.Fatalf("denied: %q %v %v", txt, isErr, up.calls)
	}
	h, _, _ = newHub(false, "No answer from the owner; not run.")
	if txt, isErr = callText(t, rpc(t, h, sess, "tools/call", map[string]any{"name": "github__merge"})); !isErr || txt != "No answer from the owner; not run." {
		t.Fatalf("expired: %q", txt)
	}
	if rpc(t, h, sess, "tools/call", map[string]any{"name": "other__x"})["error"] == nil {
		t.Fatal("a tool outside the list must be an error")
	}
	if rpc(t, h, sess, "nope", nil)["error"] == nil {
		t.Fatal("unknown method must be an error")
	}
}

func TestHubDispatchesUpstreamSkillsServerAndCatalogSeparately(t *testing.T) {
	h, up, g := newHub(true, "")
	h.Skills = &fakeSkills{}
	upstream := UpstreamName("skills", "read")
	up.tools = append(up.tools, Tool{Name: upstream, ReadOnly: true})
	if txt, failed := callText(t, rpc(t, h, sess, "tools/call", map[string]any{"name": upstream})); failed || txt != "ran "+upstream {
		t.Fatalf("upstream read: %q", txt)
	}
	if txt, failed := callText(t, rpc(t, h, sess, "tools/call", map[string]any{"name": skillsRead})); failed || txt != "BODY" {
		t.Fatalf("catalog read: %q", txt)
	}
	if len(g.seen) != 1 || g.seen[0] != "skills/read" {
		t.Fatalf("guard received %v", g.seen)
	}
}

func TestSkillToolsOnlyWithSkillsAndPersonaSkills(t *testing.T) {
	h, _, g := newHub(true, "")
	names := func(s Session) string {
		var out []string
		for _, x := range rpc(t, h, s, "tools/list", nil)["result"].(map[string]any)["tools"].([]any) {
			out = append(out, x.(map[string]any)["name"].(string))
		}
		return strings.Join(out, ",")
	}
	if strings.Contains(names(sess), "skills__") {
		t.Fatal("no Skills: no skill tools")
	}
	fs := &fakeSkills{}
	h.Skills = fs
	if !strings.Contains(names(sess), "skills__list,skills__read,skills__read_file") {
		t.Fatalf("tools: %s", names(sess))
	}
	if strings.Contains(names(Session{PersonaID: "p2"}), "skills__") {
		t.Fatal("persona without skills gets none")
	}
	txt, isErr := callText(t, rpc(t, h, sess, "tools/call", map[string]any{"name": "skills__read", "arguments": map[string]any{"name": "review"}}))
	if isErr || txt != "BODY" {
		t.Fatalf("read: %q", txt)
	}
	if txt, _ := callText(t, rpc(t, h, sess, "tools/call", map[string]any{"name": "skills__list"})); !strings.Contains(txt, "- review: Review a diff") {
		t.Fatalf("list: %q", txt)
	}
	for _, p := range []string{"../x", "a/../../x", "/etc/passwd"} {
		if _, isErr := callText(t, rpc(t, h, sess, "tools/call", map[string]any{"name": "skills__read_file", "arguments": map[string]any{"name": "review", "path": p}})); !isErr {
			t.Fatalf("%s must be refused", p)
		}
	}
	if len(fs.files) != 0 || len(g.seen) != 0 {
		t.Fatalf("refused paths reached the skills store or skill reads went through the guard: %v %v", fs.files, g.seen)
	}
	if txt, _ := callText(t, rpc(t, h, sess, "tools/call", map[string]any{"name": "skills__read_file", "arguments": map[string]any{"name": "review", "path": "ref/a.md"}})); txt != "FILE" {
		t.Fatalf("read_file: %q", txt)
	}
}

func TestSessionsHashExpireRevoke(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "f.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	now := time.Now()
	x := &Sessions{DB: db, Now: func() time.Time { return now }}
	ctx := context.Background()
	tok, err := x.Issue(ctx, sess, time.Minute)
	if err != nil || len(tok) != 64 {
		t.Fatalf("issue: %q %v", tok, err)
	}
	var stored string
	if err := db.QueryRow(`SELECT token FROM hub_sessions`).Scan(&stored); err != nil || stored == tok || len(stored) != 64 {
		t.Fatalf("the token must be stored hashed: %q %v", stored, err)
	}
	got, err := x.Resolve(ctx, tok)
	if err != nil || got != sess {
		t.Fatalf("resolve: %+v %v", got, err)
	}
	if _, err := x.Resolve(ctx, "nope"); !errors.Is(err, ErrUnknownSession) {
		t.Fatalf("unknown: %v", err)
	}
	now = now.Add(2 * time.Minute)
	if _, err := x.Resolve(ctx, tok); !errors.Is(err, ErrUnknownSession) {
		t.Fatalf("expired: %v", err)
	}
	now = now.Add(-2 * time.Minute)
	if err := x.Revoke(ctx, tok); err != nil {
		t.Fatal(err)
	}
	if _, err := x.Resolve(ctx, tok); !errors.Is(err, ErrUnknownSession) {
		t.Fatalf("revoked: %v", err)
	}
}
