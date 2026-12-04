package http

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"legos-factory/backend/internal/store"
	"legos-factory/backend/internal/usecase"
)

func TestPersonaAPI(t *testing.T) {
	srv, db := bootRevamp(t)
	if code, _ := chatDo(srv, "eng", "GET", "/api/v1/personas", ""); code != http.StatusServiceUnavailable {
		t.Fatalf("unwired: %d", code)
	}
	srv.Personas = &usecase.Personas{Store: &store.PersonaRepo{DB: db}, Agents: srv.Agents}
	const base = "/api/v1/personas"

	if code, _ := chatDo(srv, "", "GET", base, ""); code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", code)
	}
	code, out := chatDo(srv, "eng", "GET", base, "")
	if code != http.StatusOK || out != "{\"personas\":[]}\n" {
		t.Fatalf("empty list: %d %q", code, out)
	}

	code, out = chatDo(srv, "eng", "POST", base, `{"name":"Kai","template":"default","harness":"claude"}`)
	if code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, out)
	}
	var made struct{ Persona map[string]any }
	_ = json.Unmarshal([]byte(out), &made)
	p := made.Persona
	id, _ := p["id"].(string)
	if !strings.HasPrefix(id, "persona_") || p["name"] != "Kai" || p["color"] != "brand" || p["permission"] != "edits" || p["status"] != "ready" ||
		p["harness"] != "claude" || !strings.HasPrefix(p["soul"].(string), "You are Kai, the owner's all-round agent.") {
		t.Fatalf("created: %s", out)
	}
	if _, leaked := p["user_id"]; leaked {
		t.Fatal("user_id must not be serialised")
	}

	for body, want := range map[string]int{
		`{"name":"Kai","template":"default","harness":"claude"}`:                         http.StatusBadRequest,
		`{"name":"","template":"default","harness":"claude"}`:                            http.StatusBadRequest,
		`{"name":"X","template":"default","harness":"emacs"}`:                            http.StatusBadRequest,
		`{"name":"X","soul":"s","color":"brand","harness":"claude","permission":"root"}`: http.StatusBadRequest,
		`not json`: http.StatusBadRequest,
	} {
		if code, out := chatDo(srv, "eng", "POST", base, body); code != want {
			t.Errorf("%s: %d %s", body, code, out)
		}
	}

	code, out = chatDo(srv, "eng", "PATCH", base+"/"+id, `{"permission":"ask","model":"anthropic/opus","greeting_rank":2}`)
	if code != http.StatusOK || !strings.Contains(out, `"permission":"ask"`) || !strings.Contains(out, `"model":"anthropic/opus"`) || !strings.Contains(out, `"greeting_rank":2`) {
		t.Fatalf("patch: %d %s", code, out)
	}
	if code, _ := chatDo(srv, "eng", "PATCH", base+"/"+id, `{"soul":""}`); code != http.StatusBadRequest {
		t.Fatalf("empty soul: %d", code)
	}
	if code, _ := chatDo(srv, "eng2", "GET", base+"/"+id, ""); code != http.StatusNotFound {
		t.Fatalf("stranger get: %d", code)
	}
	if code, _ := chatDo(srv, "eng2", "DELETE", base+"/"+id, ""); code != http.StatusNotFound {
		t.Fatalf("stranger delete: %d", code)
	}

	code, out = chatDo(srv, "eng", "GET", base+"/templates", "")
	var tpls []map[string]any
	if err := json.Unmarshal([]byte(out), &tpls); code != http.StatusOK || err != nil || len(tpls) != 7 || tpls[0]["id"] != "default" || tpls[0]["name"] != "Kai" ||
		!strings.Contains(tpls[0]["soul"].(string), "{name}") || tpls[4]["permission"] != "ask" {
		t.Fatalf("templates: %d %v %s", code, err, out)
	}

	code, out = chatDo(srv, "eng", "GET", "/api/v1/harnesses", "")
	var hs []map[string]any
	if err := json.Unmarshal([]byte(out), &hs); code != http.StatusOK || err != nil || len(hs) != len(usecase.AgentSpecs) {
		t.Fatalf("harnesses: %d %v %s", code, err, out)
	}
	if hs[0]["id"] != "claude" || hs[0]["state"] != "signed_out" || hs[0]["installed"] != true || hs[0]["signed_in"] != false ||
		hs[0]["models_known"] != false || hs[0]["cli"] != "claude" || hs[0]["login_cmd"] != "claude auth login" || strings.Join(toStrings(hs[0]["used_by"]), ",") != "Kai" {
		t.Fatalf("claude harness: %v", hs[0])
	}

	if code, _ := chatDo(srv, "eng", "DELETE", base+"/"+id, ""); code != http.StatusNoContent {
		t.Fatalf("delete: %d", code)
	}
	if code, _ := chatDo(srv, "eng", "GET", base+"/"+id, ""); code != http.StatusNotFound {
		t.Fatalf("after delete: %d", code)
	}
}

func toStrings(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}

func TestChatAPIPersonaFieldsAndRouteEvent(t *testing.T) {
	srv := bootChat(t)
	db := srv.Chat.Store.(*store.ChatRepo).DB
	ps := &usecase.Personas{Store: &store.PersonaRepo{DB: db}}
	srv.Personas, srv.Chat.Personas = ps, ps

	code, out := chatDo(srv, "ana", "POST", "/api/v1/personas", `{"name":"Kai","template":"default","harness":"claude"}`)
	if code != http.StatusCreated {
		t.Fatalf("persona: %d %s", code, out)
	}
	var made struct{ Persona struct{ ID string } }
	_ = json.Unmarshal([]byte(out), &made)
	pid := made.Persona.ID

	if code, _ := chatDo(srv, "ana", "POST", "/api/v1/chats", `{"persona_id":"persona_nope"}`); code != http.StatusNotFound {
		t.Fatalf("unknown persona: %d", code)
	}
	code, out = chatDo(srv, "ana", "POST", "/api/v1/chats", `{"persona_id":"`+pid+`"}`)
	if code != http.StatusCreated || !strings.Contains(out, `"persona_id":"`+pid+`"`) {
		t.Fatalf("create chat: %d %s", code, out)
	}
	var ch struct{ Chat struct{ ID string } }
	_ = json.Unmarshal([]byte(out), &ch)

	code, out = chatDo(srv, "ana", "PATCH", "/api/v1/chats/"+ch.Chat.ID, `{"persona_id":""}`)
	if code != http.StatusOK || !strings.Contains(out, `"persona_id":""`) {
		t.Fatalf("clear persona: %d %s", code, out)
	}

	code, out = chatDo(srv, "ana", "POST", "/api/v1/chats/"+ch.Chat.ID+"/messages", `{"content":"hi","persona_id":"`+pid+`"}`)
	route := "event: route\ndata: {\"persona_id\":\"" + pid + "\",\"reason\":\"picked\"}\n"
	if code != http.StatusOK || !strings.Contains(out, route) || strings.Index(out, "event: user_message") > strings.Index(out, "event: route") {
		t.Fatalf("send: %d %s", code, out)
	}
	if !strings.Contains(out, `"persona_id":"`+pid+`"`) || !strings.Contains(out, "event: done") {
		t.Fatalf("the reply carries its agent: %s", out)
	}
}
