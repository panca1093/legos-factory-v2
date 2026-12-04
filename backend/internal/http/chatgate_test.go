package http

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"legos-factory/backend/internal/gate"
	"legos-factory/backend/internal/mailbox"
	"legos-factory/backend/internal/model"
	"legos-factory/backend/internal/store"
)

func TestChatMailboxAPI(t *testing.T) {
	srv := bootChat(t)
	db := srv.Chat.Store.(*store.ChatRepo).DB
	mail, appr := &mailbox.Store{DB: db}, &gate.Approvals{DB: db}
	srv.Chat.Mail, srv.Chat.Gate = mail, appr

	_, body := chatDo(srv, "ana", "POST", "/api/v1/chats", `{}`)
	var created struct{ Chat model.Chat }
	_ = json.Unmarshal([]byte(body), &created)
	id := created.Chat.ID
	base := "/api/v1/chats/" + id

	if code, body := chatDo(srv, "ana", "POST", base+"/messages", `{"content":"hello","idem_key":"k1"}`); code != 200 || !strings.Contains(body, "event: done") {
		t.Fatalf("send: %d %s", code, body)
	}
	code, body := chatDo(srv, "ana", "POST", base+"/messages", `{"content":"hello","idem_key":"k1"}`)
	if code != 200 || !strings.HasPrefix(body, "event: duplicate\n") || !strings.Contains(body, `"state":"done"`) || strings.Contains(body, "event: done") {
		t.Fatalf("duplicate send: %d %s", code, body)
	}

	code, body = chatDo(srv, "ana", "GET", base+"/deliveries", "")
	var ds struct {
		Deliveries []map[string]any `json:"deliveries"`
	}
	_ = json.Unmarshal([]byte(body), &ds)
	if code != 200 || len(ds.Deliveries) != 1 || ds.Deliveries[0]["kind"] != "question" || ds.Deliveries[0]["state"] != "done" || ds.Deliveries[0]["lane"] != "chat:"+id || ds.Deliveries[0]["taint_sources"] == nil {
		t.Fatalf("deliveries: %d %s", code, body)
	}
	if code, body = chatDo(srv, "ana", "GET", base+"/approvals", ""); code != 200 || body != "{\"approvals\":[]}\n" {
		t.Fatalf("approvals: %d %q", code, body)
	}
	if code, body = chatDo(srv, "ana", "GET", "/api/v1/chats", ""); code != 200 || !strings.Contains(body, `"pending_approvals":0`) {
		t.Fatalf("list: %d %s", code, body)
	}

	if code, _ := chatDo(srv, "bob", "GET", base+"/deliveries", ""); code != http.StatusNotFound {
		t.Fatalf("other user's deliveries: %d", code)
	}
	if code, _ := chatDo(srv, "bob", "GET", base+"/approvals", ""); code != http.StatusNotFound {
		t.Fatalf("other user's approvals: %d", code)
	}
	did, _ := ds.Deliveries[0]["id"].(string)
	if code, _ := chatDo(srv, "ana", "POST", base+"/deliveries/"+did+"/retry", ""); code != http.StatusBadRequest {
		t.Fatalf("retry of a finished delivery: %d", code)
	}
	if code, _ := chatDo(srv, "vic", "POST", base+"/deliveries/"+did+"/retry", ""); code != http.StatusForbidden {
		t.Fatalf("viewer retry: %d", code)
	}

	ctx := context.Background()
	m, err := mail.Enqueue(ctx, mailbox.Message{ThreadID: id, Kind: mailbox.KindQuestion, FromKind: "user", FromID: "ana", Body: []byte(`{"text":"again please"}`)},
		[]mailbox.Target{{Lane: "agent:legacy", Origin: "user"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = mail.Claim(ctx, "agent:legacy")
	if n, err := mail.Reconcile(ctx); err != nil || n != 1 {
		t.Fatalf("reconcile: %d %v", n, err)
	}
	if code, body := chatDo(srv, "ana", "POST", base+"/deliveries/"+m[0].ID+"/retry", ""); code != 200 || !strings.Contains(body, "event: done") {
		t.Fatalf("retry: %d %s", code, body)
	}
	if code, body = chatDo(srv, "ana", "GET", base+"/messages", ""); !strings.Contains(body, "again please") {
		t.Fatalf("retried message: %d %s", code, body)
	}
}
