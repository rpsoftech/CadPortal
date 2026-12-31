package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rpsoftech/cad-portal/backend/chatbot"
	"github.com/rpsoftech/cad-portal/backend/internal/service"
)

// waServer stands in for the WhatsApp server's version 2: it answers each send with a message id.
type waServer struct {
	mu   sync.Mutex
	sent []waSent
	bad  []string // calls it did not expect
}

type waSent struct{ id, to, call, msg string }

func (s *waServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var in struct {
		To  []string `json:"to"`
		Msg string   `json:"msg"`
	}
	if !strings.HasPrefix(r.URL.Path, "/v2/send_") || json.NewDecoder(r.Body).Decode(&in) != nil {
		s.bad = append(s.bad, r.URL.Path)
		http.Error(w, "unexpected", http.StatusBadRequest)
		return
	}
	out := map[string]any{}
	for _, n := range in.To {
		id := fmt.Sprintf("3EB0%04d", len(s.sent)+1)
		s.sent = append(s.sent, waSent{id, n, strings.TrimPrefix(r.URL.Path, "/v2/"), in.Msg})
		out[n] = id
	}
	_ = json.NewEncoder(w).Encode(out)
}

func (s *waServer) last(part string) (waSent, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.sent) - 1; i >= 0; i-- {
		if strings.Contains(s.sent[i].msg, part) {
			return s.sent[i], true
		}
	}
	return waSent{}, false
}

// The whole round trip with only the WhatsApp server faked: set up as an admin does it, a visitor writes
// the exhibition's code, the portal's real client sends each answer over HTTP, statuses come back, staff
// take the chat over and hand it back, and the chat screen shows all of it.
func TestChatBotWholeRoundTrip(t *testing.T) {
	r, svc := mobileEnv(t, nil)
	ctx := context.Background()
	svc.SettingsKey = []byte("k")
	svc.Bot = &chatbot.Engine{Pool: svc.Pool, Host: service.BotHost{S: svc}, Key: []byte("k")}
	mkUser(t, svc, "admin@example.com", "admin")
	admin := bearer(t, r, "admin@example.com")
	wa := &waServer{}
	srv := httptest.NewServer(wa)
	defer srv.Close()

	call := func(method, path string, body any) string {
		t.Helper()
		w := do(r, method, path, admin, "application/json", jsonBody(body))
		if w.Code != 200 {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	const sec = "a-long-test-secret-1234"
	call("PUT", "/api/v1/settings", map[string]any{"whatsapp_api_url": srv.URL, "whatsapp_api_token": "tok", "whatsapp_api_version": "v2"})
	call("PUT", "/api/v1/chatbot/settings", map[string]any{"secret": sec, "handoff_numbers": []string{"919811111111"}})
	day := time.Now().Format("2006-01-02")
	e, err := svc.CreateExhibition(ctx, service.ExhibitionInput{Name: "GGJS", StartsOn: day, EndsOn: time.Now().AddDate(0, 0, 2).Format("2006-01-02")}, 0)
	if err != nil {
		t.Fatal(err)
	}
	var chat struct {
		FlowID int64  `json:"flow_id"`
		Hello  string `json:"hello"`
	}
	if err := json.Unmarshal([]byte(call("POST", "/api/v1/exhibitions/"+itoa(e.ID)+"/chat", map[string]any{})), &chat); err != nil {
		t.Fatal(err)
	}
	var flow map[string]any
	if err := json.Unmarshal([]byte(call("GET", "/api/v1/chatbot/flows/"+itoa(chat.FlowID), nil)), &flow); err != nil {
		t.Fatal(err)
	}
	flow["on"] = true
	call("PUT", "/api/v1/chatbot/flows/"+itoa(chat.FlowID), flow)

	hook := func(path string, body map[string]any) string {
		t.Helper()
		req := httptest.NewRequest("POST", "/api/v1/public/whatsapp/"+path, bytes.NewReader(jsonBody(body)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Webhook-Secret", sec)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		var out chatbot.Result
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		return out.Handled
	}
	send := func() {
		t.Helper()
		for i := 0; i < 20; i++ {
			more, err := svc.SendNextQueued(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if !more {
				return
			}
		}
		t.Fatal("the queue never emptied")
	}
	const visitor = "919876500009"
	n := 0
	write := func(text string) string {
		t.Helper()
		n++
		got := hook("incoming", map[string]any{"message_id": fmt.Sprintf("IN%d", n), "from": visitor, "text": text, "timestamp": time.Now().Unix()})
		send()
		return got
	}

	if got := write(chat.Hello); got != "started" {
		t.Fatalf("first message: %s", got)
	}
	q, ok := wa.last("May we have your name")
	if !ok || q.to != visitor {
		t.Fatalf("the name was not asked: %+v", wa.sent)
	}
	for _, s := range []string{"sent", "delivered", "read"} {
		if got := hook("status", map[string]any{"message_id": q.id, "status": s}); got == "unknown" {
			t.Fatalf("status %s was not matched to the question", s)
		}
	}
	write("Ravi Mehta")
	// Staff answer from the stall phone, the bot stays quiet, then they hand the chat back.
	if got := hook("outgoing", map[string]any{"message_id": "OUT1", "to": visitor, "text": "Hello from the stall"}); got != "taken_over" {
		t.Fatalf("typed by hand: %s", got)
	}
	before := len(wa.sent)
	if got := write("ok"); got != "paused" || len(wa.sent) != before {
		t.Fatalf("while staff have it: %s, sent %d", got, len(wa.sent)-before)
	}
	var chats []chatbot.ConversationView
	if err := json.Unmarshal([]byte(call("GET", "/api/v1/chatbot/conversations?status=paused", nil)), &chats); err != nil || len(chats) != 1 {
		t.Fatalf("waiting chats: %+v %v", chats, err)
	}
	call("POST", "/api/v1/chatbot/conversations/"+itoa(chats[0].ID)+"/hand-back", nil)
	write("Mehta Jewellers")
	if got := write("Surat"); got != "done" {
		t.Fatalf("last answer: %s", got)
	}
	var d chatbot.ConversationDetail
	if err := json.Unmarshal([]byte(call("GET", "/api/v1/chatbot/conversations/"+itoa(chats[0].ID), nil)), &d); err != nil {
		t.Fatal(err)
	}
	from := map[string]int{}
	read := false
	for _, l := range d.Lines {
		from[l.From]++
		read = read || l.Delivery == "read"
		if l.From == "bot" && (l.Delivery == "" || l.Delivery == "failed") {
			t.Errorf("a bot message is not marked sent: %+v", l)
		}
	}
	if d.Status != "done" || from["visitor"] != 5 || from["staff"] != 1 || from["bot"] < 4 || !read {
		t.Errorf("chat screen: %s %v read=%v", d.Status, from, read)
	}
	vs, err := svc.ListExhibitionVisitors(ctx, e.ID)
	if err != nil || len(vs) != 1 || vs[0].DetailsMissing {
		t.Errorf("visitor: %+v %v", vs, err)
	}
	if len(wa.bad) > 0 {
		t.Errorf("calls the WhatsApp server does not have: %v", wa.bad)
	}

	// The module switched off in Settings: no screens, no webhooks.
	if _, err := svc.UpdateSettings(ctx, service.SettingsInput{Modules: map[string]bool{"chatbot": false}}, 0); err != nil {
		t.Fatal(err)
	}
	if w := do(r, "GET", "/api/v1/chatbot/flows", admin, "", nil); w.Code != 404 {
		t.Errorf("screens while off: %d", w.Code)
	}
	req := httptest.NewRequest("POST", "/api/v1/public/whatsapp/incoming", strings.NewReader(`{}`))
	req.Header.Set("X-Webhook-Secret", sec)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 404 {
		t.Errorf("webhook while off: %d", w.Code)
	}
}
