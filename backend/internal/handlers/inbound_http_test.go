package handlers

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rpsoftech/cad-portal/backend/internal/service"
)

// The WhatsApp server's webhook: off until a secret is set, then only with the right X-Webhook-Secret.
func TestWhatsappInboundWebhook(t *testing.T) {
	r, svc := mobileEnv(t, nil)
	svc.SettingsKey = []byte("test-jwt-secret-0123456789abcdef")
	post := func(secret, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/v1/public/whatsapp/inbound", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if secret != "" {
			req.Header.Set("X-Webhook-Secret", secret)
		}
		req.RemoteAddr = "203.0.113.7:4000"
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	msg := `{"message_id":"wamid.1","from":"919876500001","name":"Ravi","text":"hello","timestamp":1766736000}`
	if w := post("anything", msg); w.Code != 503 {
		t.Errorf("no secret set: %d %s", w.Code, w.Body)
	}
	sec := "a-long-test-secret-1234"
	if _, err := svc.UpdateSettings(context.Background(), service.SettingsInput{InboundSecret: &sec}, 0); err != nil {
		t.Fatal(err)
	}
	if w := post("", msg); w.Code != 401 {
		t.Errorf("no secret sent: %d", w.Code)
	}
	if w := post(sec, `{"from":`); w.Code != 400 {
		t.Errorf("broken JSON: %d", w.Code)
	}
	if w := post(sec, `{"message_id":"wamid.2","from":"12"}`); w.Code != 400 {
		t.Errorf("bad number: %d", w.Code)
	}
	w := post(sec, msg)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"ok":true`) || !strings.Contains(w.Body.String(), `"handled":"ignored"`) {
		t.Fatalf("plain message: %d %s", w.Code, w.Body)
	}
	if w := post(sec, msg); w.Code != 200 || !strings.Contains(w.Body.String(), `"handled":"duplicate"`) {
		t.Errorf("same message again: %d %s", w.Code, w.Body)
	}
	if w := post(sec, `{"message_id":"wamid.3","direction":"out","to":"919876500001","text":"Yes?"}`); w.Code != 200 ||
		!strings.Contains(w.Body.String(), `"handled":"outgoing"`) {
		t.Errorf("outgoing: %d %s", w.Code, w.Body)
	}
	// Guessing the secret is cut off after a few tries.
	got429 := false
	for i := 0; i < 20 && !got429; i++ {
		got429 = post("wrong", msg).Code == 429
	}
	if !got429 {
		t.Error("wrong secrets are not limited")
	}
	if w := post(sec, `{"message_id":"wamid.4","from":"919876500001","text":"x"}`); w.Code != 200 {
		t.Errorf("the right secret after the limit: %d", w.Code)
	}
}
