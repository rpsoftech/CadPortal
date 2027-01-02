package chatbot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The WhatsApp server's own webhook bodies, copied from its tests (rpsoftech/GolangServers,
// functions/whatsapp/webhook, PRs 243-246 and 299; the status fields after timestamp from PR 300): incoming, outgoing (typed on the stall phone) and status.
const (
	serverIncoming = `{"message_id":"3EB0AA","from":"919876543210","name":"Mehta Jewellers","text":"Hi (EXH4)","timestamp":1798349400,"lid":"123456789012345@lid","group_id":"","from_me":false}`
	serverOutgoing = `{"message_id":"3EB0BB","to":"919876543210","text":"Yes, 999 silver","timestamp":1798349400,"lid":"123456789012345@lid","group_id":"","from_me":true}`
	serverStatus   = `{"message_id":"3EB0CC","status":"read","timestamp":1798349400,"lid":"123456789012345@lid","group_id":"","from_me":true}`
)

func TestWhatsAppServerWebhookBodies(t *testing.T) {
	e, h := newEngine(t)
	ctx := context.Background()
	sec := "a-long-test-secret-1234"
	if _, err := e.UpdateSettings(ctx, SettingsInput{Secret: &sec}); err != nil {
		t.Fatal(err)
	}
	// A flow with no dates, so it runs whatever the day.
	f := FlowInput{Name: "Stall", On: true, TriggerCode: "EXH4", Graph: Graph{
		Start: "ask",
		Nodes: []Node{
			{ID: "ask", Type: NodeQuestion, Text: "Your city?", FollowUp: &FollowUp{After: "read", WaitSeconds: 3600, Text: "Still there?"}},
			{ID: "end", Type: NodeEnd},
		},
		Edges: []Edge{{From: "ask", To: "end"}},
	}}
	if _, err := e.SaveFlow(ctx, 0, f); err != nil {
		t.Fatal(err)
	}
	post := func(path, body string) Result {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Webhook-Secret", sec)
		w := httptest.NewRecorder()
		e.Webhooks().ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s answered %d: %s", path, w.Code, w.Body)
		}
		var out Result
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	if got := post("/incoming", serverIncoming); got.Handled != "started" {
		t.Fatalf("incoming = %+v", got)
	}
	if len(h.queued) != 1 || !strings.HasPrefix(h.queued[0], "919876543210|Your city?|") {
		t.Fatalf("queued = %v", h.queued)
	}
	// The portal sends the question; a v2 send answer gives its id, and the server's status names it.
	ref := h.queued[0][strings.LastIndex(h.queued[0], "|")+1:]
	if err := e.MessageSent(ctx, ref, "3EB0CC"); err != nil {
		t.Fatal(err)
	}
	if got := post("/status", serverStatus); got.Handled != "follow_up" {
		t.Fatalf("status = %+v", got)
	}
	var timers int
	if err := e.Pool.QueryRow(ctx, `SELECT count(*) FROM chatbot_timers WHERE kind = 'follow_up'`).Scan(&timers); err != nil || timers != 1 {
		t.Fatalf("follow-up timers = %d, %v", timers, err)
	}
	// Someone types on the stall phone: the bot steps aside.
	if got := post("/outgoing", serverOutgoing); got.Handled != "taken_over" {
		t.Fatalf("outgoing = %+v", got)
	}
	// A status for a message the portal did not send (typed on the phone) is left alone.
	if got := post("/status", `{"message_id":"3EB0BB","status":"delivered","timestamp":1798349401}`); got.Handled != "unknown" {
		t.Fatalf("status of a typed message = %+v", got)
	}
}
