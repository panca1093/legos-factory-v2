package app

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"legos-factory/backend/internal/hub"
	"legos-factory/backend/internal/store"
)

func TestDesktopDataDirAndAuthDefaults(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("FACTORY_DATA_DIR", "")
	t.Setenv("FACTORY_AUTH_MODE", "oidc")
	cfg, err := LoadDesktopConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DataDir != filepath.Join(home, ".legos-factory") || cfg.AuthMode != "dev" {
		t.Fatalf("desktop defaults = %q %q", cfg.DataDir, cfg.AuthMode)
	}
}

func TestDesktopLoopbackLaunchAndHub(t *testing.T) {
	home := t.TempDir()
	ownerStore := filepath.Join(home, ".legos-factory")
	if err := os.Mkdir(ownerStore, 0o700); err != nil {
		t.Fatal(err)
	}
	ownerDB := filepath.Join(ownerStore, "factory.db")
	if err := os.WriteFile(ownerDB, []byte("unchanged"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("FACTORY_DATA_DIR", t.TempDir())
	t.Setenv("FACTORY_HARNESS", "")
	cfg, err := LoadDesktopConfig()
	if err != nil {
		t.Fatal(err)
	}
	start := func() *Desktop {
		t.Helper()
		d, err := StartDesktop(t.Context(), *cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	d := start()
	t.Cleanup(func() {
		if d != nil {
			_ = d.Close()
		}
	})
	if got := d.application.Server.Chat.HubURL; got != d.access.origin+"/api/v1/hub/mcp" {
		t.Fatalf("hub URL = %q", got)
	}
	client := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	request := func(method, url, body string, cookie *http.Cookie, headers map[string]string, want int) *http.Response {
		t.Helper()
		r, err := http.NewRequest(method, url, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range headers {
			if k == "Host" {
				r.Host = v
			} else {
				r.Header.Set(k, v)
			}
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		res, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = res.Body.Close() })
		if res.StatusCode != want {
			b, _ := io.ReadAll(res.Body)
			t.Fatalf("%s %s: got %d want %d: %s", method, r.URL.Path, res.StatusCode, want, b)
		}
		return res
	}
	for _, path := range []string{"/", "/assets/index.js", "/api/v1/auth/session", "/api/v1/events"} {
		request("GET", d.access.origin+path, "", nil, nil, http.StatusUnauthorized)
	}
	request("GET", d.access.origin+desktopLaunchPath, "", nil, nil, http.StatusUnauthorized)
	request("GET", d.access.origin+desktopLaunchPath+"?launch=wrong", "", nil, nil, http.StatusUnauthorized)
	request("GET", d.LaunchURL(), "", nil, map[string]string{"Host": "127.0.0.1:1"}, http.StatusForbidden)
	response := request("GET", d.LaunchURL(), "", nil, nil, http.StatusSeeOther)
	cookies := response.Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode ||
		response.Header.Get("Location") != "/" || response.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("unsafe bootstrap response")
	}
	request("GET", d.LaunchURL(), "", cookies[0], nil, http.StatusUnauthorized)
	request("GET", d.access.origin+"/ready", "", cookies[0], nil, http.StatusOK)
	request("POST", d.access.origin+"/api/v1/auth/dev-login", "", cookies[0], map[string]string{"Origin": "http://127.0.0.1:1"}, http.StatusForbidden)
	login := request("POST", d.access.origin+"/api/v1/auth/dev-login", "", cookies[0], map[string]string{"Origin": d.access.origin}, http.StatusOK)
	identity := login.Cookies()[0]
	agentHeaders := map[string]string{
		"Cookie": identity.Name + "=" + identity.Value, "Content-Type": "application/json",
	}
	chat := request("POST", d.access.origin+"/api/v1/chats", `{"title":"desktop fixture"}`, cookies[0], agentHeaders, http.StatusCreated)
	var thread struct {
		Chat struct{ ID string }
	}
	if err := json.NewDecoder(chat.Body).Decode(&thread); err != nil || thread.Chat.ID == "" {
		t.Fatalf("invalid thread response: %v", err)
	}
	stream := request("POST", d.access.origin+"/api/v1/chats/"+thread.Chat.ID+"/messages",
		`{"content":"Desktop streaming check"}`, cookies[0], agentHeaders, http.StatusOK)
	events, err := io.ReadAll(stream.Body)
	if err != nil || strings.Count(string(events), "event: delta\n") < 2 || !strings.Contains(string(events), "event: done\n") {
		t.Fatalf("desktop chat did not stream multiple deltas and finish: %v %s", err, events)
	}

	db, err := store.Open(filepath.Join(cfg.DataDir, "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	bearer, err := (&hub.Sessions{DB: db}).Issue(context.Background(), hub.Session{
		UserID: "fixture-user", PersonaID: "fixture-agent", ChatID: "fixture-chat",
	}, time.Minute)
	_ = db.Close()
	if err != nil {
		t.Fatal(err)
	}
	hubURL := d.application.Server.Chat.HubURL
	payload := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`
	headers := map[string]string{"Content-Type": "application/json"}
	request("POST", hubURL, payload, cookies[0], headers, http.StatusUnauthorized)
	headers["Authorization"] = "Bearer " + bearer
	res := request("POST", hubURL, payload, nil, headers, http.StatusOK)
	var reply struct {
		Result json.RawMessage
	}
	if err := json.NewDecoder(res.Body).Decode(&reply); err != nil || len(reply.Result) == 0 {
		t.Fatalf("invalid hub reply: %v", err)
	}
	oldURL, oldAddr := d.LaunchURL(), d.access.addr
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	d = nil
	if conn, err := net.DialTimeout("tcp4", oldAddr, time.Second); err == nil {
		_ = conn.Close()
		t.Fatal("desktop still accepts connections after shutdown")
	}
	d = start()
	request("GET", d.access.origin+"/ready", "", cookies[0], nil, http.StatusUnauthorized)
	request("GET", d.access.origin+strings.TrimPrefix(oldURL, "http://"+oldAddr), "", nil, nil, http.StatusUnauthorized)
	if data, err := os.ReadFile(ownerDB); err != nil || string(data) != "unchanged" {
		t.Fatal("desktop accessed the other store")
	}
}
