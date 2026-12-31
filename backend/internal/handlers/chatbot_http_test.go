package handlers

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rpsoftech/cad-portal/backend/chatbot"
	"github.com/rpsoftech/cad-portal/backend/internal/service"
)

// The chat bot's webhooks sit under /api/v1/public/whatsapp/ with the secret header; its screens
// under /api/v1/chatbot/ for admins only; an exhibition makes its chat flow from the standard one.
func TestChatBotRoutes(t *testing.T) {
	r, svc := mobileEnv(t, nil)
	ctx := context.Background()
	svc.Bot = &chatbot.Engine{Pool: svc.Pool, Host: service.BotHost{S: svc}, Key: []byte("k")}
	mkUser(t, svc, "admin@example.com", "admin")
	mkUser(t, svc, "stall@example.com", "reception")
	post := func(path, secret, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/v1/public/whatsapp/"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if secret != "" {
			req.Header.Set("X-Webhook-Secret", secret)
		}
		req.RemoteAddr = "203.0.113.9:4000"
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	msg := `{"message_id":"w1","from":"919876500001","text":"hello"}`
	if w := post("incoming", "x", msg); w.Code != 503 {
		t.Errorf("no secret set: %d %s", w.Code, w.Body)
	}
	admin := bearer(t, r, "admin@example.com")
	sec := "a-long-test-secret-1234"
	if w := do(r, "PUT", "/api/v1/chatbot/settings", admin, "application/json", jsonBody(map[string]any{"secret": sec})); w.Code != 200 ||
		!strings.Contains(w.Body.String(), `"secret_set":true`) || strings.Contains(w.Body.String(), sec) {
		t.Fatalf("set secret: %d %s", w.Code, w.Body)
	}
	if w := do(r, "GET", "/api/v1/chatbot/settings", bearer(t, r, "stall@example.com"), "", nil); w.Code != 403 {
		t.Errorf("reception on the bot's settings: %d", w.Code)
	}
	if w := post("incoming", "", msg); w.Code != 401 {
		t.Errorf("no secret sent: %d", w.Code)
	}
	if w := post("incoming", sec, `{"from":`); w.Code != 400 {
		t.Errorf("broken JSON: %d", w.Code)
	}
	if w := post("incoming", sec, msg); w.Code != 200 || !strings.Contains(w.Body.String(), `"handled":"ignored"`) {
		t.Errorf("plain message: %d %s", w.Code, w.Body)
	}
	if w := post("outgoing", sec, `{"message_id":"w2","to":"919876500001","text":"Yes?"}`); w.Code != 200 {
		t.Errorf("outgoing: %d %s", w.Code, w.Body)
	}
	if w := post("status", sec, `{"message_id":"none","status":"read"}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"handled":"unknown"`) {
		t.Errorf("status: %d %s", w.Code, w.Body)
	}
	if w := post("status", sec, `{"message_id":"none","status":"lost"}`); w.Code != 400 {
		t.Errorf("bad status: %d", w.Code)
	}
	// The webhooks are calls of a machine, not actions of a user: none fills the audit log.
	var logged int
	if err := svc.Pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action LIKE '%whatsapp%'`).Scan(&logged); err != nil || logged != 0 {
		t.Errorf("webhook calls in the audit log: %d %v", logged, err)
	}
	got429 := false
	for i := 0; i < 20 && !got429; i++ {
		got429 = post("incoming", "wrong", msg).Code == 429
	}
	if !got429 {
		t.Error("wrong secrets are not limited")
	}

	e, err := svc.CreateExhibition(ctx, service.ExhibitionInput{Name: "GGJS", StartsOn: "2026-12-26", EndsOn: "2026-12-28"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/exhibitions/" + itoa(e.ID) + "/chat"
	if w := do(r, "POST", path, bearer(t, r, "stall@example.com"), "", nil); w.Code != 403 {
		t.Errorf("reception making a flow: %d", w.Code)
	}
	if w := do(r, "POST", path, admin, "", nil); w.Code != 200 || strings.Contains(w.Body.String(), `"flow_id":0`) {
		t.Fatalf("make flow: %d %s", w.Code, w.Body)
	}
	if w := do(r, "GET", path, bearer(t, r, "stall@example.com"), "", nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"code":"EXH`) {
		t.Errorf("chat for reception: %d %s", w.Code, w.Body)
	}
	if w := do(r, "GET", "/api/v1/chatbot/flows", admin, "", nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"key":"exhibition:`) {
		t.Errorf("flows: %d %s", w.Code, w.Body)
	}
	if w := do(r, "GET", "/api/v1/chatbot/catalog", admin, "", nil); w.Code != 200 || !strings.Contains(w.Body.String(), "start_visit") {
		t.Errorf("catalog: %d %s", w.Code, w.Body)
	}
}
