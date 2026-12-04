package http

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"legos-factory/backend/internal/hub"
	"legos-factory/backend/internal/model"
	"legos-factory/backend/internal/store"
	"legos-factory/backend/internal/usecase"
)

type hubUp struct{}

func (hubUp) Tools(context.Context, hub.Session) ([]hub.Tool, error) {
	return []hub.Tool{{Name: "docs__read", ReadOnly: true}}, nil
}
func (hubUp) Call(_ context.Context, s hub.Session, name string, _ json.RawMessage) (string, error) {
	return name + " for " + s.ChatID, nil
}

type hubAllow struct{}

func (hubAllow) Check(context.Context, hub.Session, string, string, bool, json.RawMessage) (bool, string, error) {
	return true, "", nil
}

func TestHubEndpointAuthAndRoundTrip(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	users := &store.UserRepo{DB: db}
	if err := users.Create(context.Background(), model.User{ID: "ana", Email: "a@t", Name: "ana", Role: model.RoleEngineer}); err != nil {
		t.Fatal(err)
	}
	_ = users.CreateSession(context.Background(), "sess-ana", "ana", time.Now().Add(time.Hour))
	now := time.Now()
	sessions := &hub.Sessions{DB: db, Now: func() time.Time { return now }}
	srv := New(&model.Config{FrontendOrigin: "http://localhost:5173"}, slog.New(slog.NewTextHandler(testDiscard{}, nil)))
	srv.Auth = &usecase.Identity{Users: users, Mode: "dev"}
	srv.Hub = &hub.Hub{Up: hubUp{}, Guard: hubAllow{}, Sessions: sessions}
	ts := httptest.NewServer(srv.Echo)
	defer ts.Close()

	post := func(token, cookie, body string) (int, string) {
		req, _ := http.NewRequest("POST", ts.URL+"/api/v1/hub/mcp", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: "factory_session", Value: cookie})
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var b strings.Builder
		buf := make([]byte, 4096)
		for n, _ := res.Body.Read(buf); n > 0; n, _ = res.Body.Read(buf) {
			b.Write(buf[:n])
		}
		return res.StatusCode, b.String()
	}
	list := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	tok, err := sessions.Issue(context.Background(), hub.Session{UserID: "ana", PersonaID: "p", ChatID: "c1"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	if code, _ := post("", "sess-ana", list); code != 401 {
		t.Fatalf("a user session without a hub token: %d", code)
	}
	if code, _ := post("wrong", "", list); code != 401 {
		t.Fatalf("unknown token: %d", code)
	}
	if code, body := post(tok, "", list); code != 200 || !strings.Contains(body, `"name":"docs__read"`) {
		t.Fatalf("tools/list: %d %s", code, body)
	}
	call := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"docs__read","arguments":{}}}`
	if code, body := post(tok, "", call); code != 200 || !strings.Contains(body, "docs__read for c1") || !strings.Contains(body, `"isError":false`) {
		t.Fatalf("tools/call: %d %s", code, body)
	}
	if code, _ := post(tok, "", `{"jsonrpc":"2.0","method":"notifications/initialized"}`); code != 202 {
		t.Fatalf("notification: %d", code)
	}
	if code, _ := post(tok, "", `{"x":"`+strings.Repeat("a", 1<<20)+`"}`); code != 413 {
		t.Fatalf("oversize: %d", code)
	}
	now = now.Add(2 * time.Minute)
	if code, _ := post(tok, "", list); code != 401 {
		t.Fatalf("expired token: %d", code)
	}
	now = now.Add(-2 * time.Minute)
	_ = sessions.Revoke(context.Background(), tok)
	if code, _ := post(tok, "", list); code != 401 {
		t.Fatalf("revoked token: %d", code)
	}
}
