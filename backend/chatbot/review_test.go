package chatbot

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"
)

func chatStatus(t *testing.T, e *Engine, num, id string) string {
	t.Helper()
	var s string
	if err := e.Pool.QueryRow(context.Background(), `SELECT status FROM chatbot_conversations WHERE number = $1 ORDER BY id DESC LIMIT 1`, num).Scan(&s); err != nil {
		t.Fatalf("%s: %v", id, err)
	}
	return s
}

func timers(t *testing.T, e *Engine, num string) string {
	t.Helper()
	var s string
	if err := e.Pool.QueryRow(context.Background(), `SELECT COALESCE(string_agg(t.kind || ':' || t.node_id, ',' ORDER BY t.kind), '')
		FROM chatbot_timers t JOIN chatbot_conversations c ON c.id = t.conversation_id WHERE c.number = $1`, num).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

// After STOP only a flow's code starts the messages again, not a pattern or a flow for any message.
func TestStopHoldsUntilACode(t *testing.T) {
	e, h := newEngine(t)
	ctx := context.Background()
	fl := FlowInput{Name: "All", On: true, TriggerCode: "ALL1", TriggerPattern: `(?i)price`, Graph: Graph{
		Start: "hi", Nodes: []Node{{ID: "hi", Type: NodeMessage, Text: "Hello!"}, {ID: "end", Type: NodeEnd}},
		Edges: []Edge{{From: "hi", To: "end"}}, Entries: []Entry{{ID: "all", Match: "any", Node: "hi"}},
	}}
	if _, err := e.SaveFlow(ctx, 0, fl); err != nil {
		t.Fatal(err)
	}
	const num = "919800000101"
	now := time.Now()
	if got := in(t, e, "s1", num, "hello", now); got != "started" {
		t.Fatalf("any message: %s", got)
	}
	in(t, e, "s2", num, "STOP", now)
	if out, err := e.OptedOut(ctx, num); err != nil || !out {
		t.Fatalf("not opted out: %v %v", out, err)
	}
	n := len(h.queued)
	for i, text := range []string{"ok thanks", "price?"} {
		if got := in(t, e, fmt.Sprint("s3", i), num, text, now); got != "ignored" || !h.optOuts[num] || len(h.queued) != n {
			t.Errorf("%q after STOP: %s, opted out %v, %d new messages", text, got, h.optOuts[num], len(h.queued)-n)
		}
	}
	if got := in(t, e, "s4", num, "all1", now); got != "started" || h.optOuts[num] {
		t.Errorf("the code after STOP: %s", got)
	}
}

// The nudge still comes after a wrong answer, a picture and a hand-back, which also restarts the time limit.
func TestIdleAndTimeLimitKeepRunning(t *testing.T) {
	e, h := newEngine(t)
	ctx := context.Background()
	fl := FlowInput{Name: "Menu", On: true, TriggerCode: "MENU", Graph: Graph{
		Start: "pick",
		Nodes: []Node{{ID: "pick", Type: NodeQuestion, Text: "Which?", TimeoutSeconds: 7200, Options: []Option{{ID: "a", Label: "Rings"}, {ID: "b", Label: "Chains"}}},
			{ID: "end", Type: NodeEnd}},
		Edges:    []Edge{{From: "pick", To: "end"}, {From: "pick", To: "end", When: "timeout"}},
		Settings: FlowSettings{IdleSeconds: 600, IdleNudge: "Are you there?"},
	}}
	if _, err := e.SaveFlow(ctx, 0, fl); err != nil {
		t.Fatal(err)
	}
	const num = "919800000102"
	now := time.Now()
	const both = "idle:pick,timeout:pick"
	in(t, e, "i1", num, "MENU", now)
	if got := in(t, e, "i2", num, "hello", now); got != "retry" || timers(t, e, num) != both {
		t.Errorf("wrong answer: %s, timers %s", got, timers(t, e, num))
	}
	if got := in(t, e, "i3", num, "", now); got != "ignored" || timers(t, e, num) != both {
		t.Errorf("a picture: %s, timers %s", got, timers(t, e, num))
	}
	e.Outgoing(ctx, Message{MessageID: "i4", To: num, Text: "One moment"}, now)
	if got := timers(t, e, num); got != "" {
		t.Errorf("with staff: timers %s", got)
	}
	var id int64
	e.Pool.QueryRow(ctx, `SELECT id FROM chatbot_conversations WHERE number = $1`, num).Scan(&id)
	if err := e.HandBack(ctx, id); err != nil || timers(t, e, num) != both {
		t.Fatalf("handed back: %v, timers %s", err, timers(t, e, num))
	}
	if n, err := e.RunDue(ctx, time.Now().Add(11*time.Minute)); err != nil || n != 1 || h.lastText(num) != "Are you there?" {
		t.Errorf("nudge: %d %v %q", n, err, h.lastText(num))
	}
}

// The choice is kept and saved, not the number typed for it, and each step counts a chat once.
func TestChoiceIsKeptAndStepsCountOnce(t *testing.T) {
	e, h := newEngine(t)
	ctx := context.Background()
	fl := FlowInput{Name: "City", On: true, TriggerCode: "CITY", Graph: Graph{
		Start: "visit",
		Nodes: []Node{{ID: "visit", Type: NodeAction, Call: "start_visit"},
			{ID: "city", Type: NodeQuestion, Text: "Which city?", SaveTo: "city", Options: []Option{{ID: "s", Label: "Surat"}, {ID: "m", Label: "Mumbai"}}},
			{ID: "is", Type: NodeCondition, Rules: []Rule{{ID: "yes", Var: "answer.city", Op: "equals", Value: "Mumbai"}}},
			{ID: "ok", Type: NodeMessage, Text: "See you in {answer.city}."}, {ID: "end", Type: NodeEnd}},
		Edges: []Edge{{From: "visit", To: "city"}, {From: "city", To: "is"}, {From: "is", To: "ok", When: "yes"}, {From: "is", To: "end"}, {From: "ok", To: "end"}},
	}}
	f, err := e.SaveFlow(ctx, 0, fl)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for i := range 3 {
		num := fmt.Sprintf("91980000011%d", i)
		in(t, e, fmt.Sprint("c1", i), num, "CITY", now)
		if i < 2 {
			in(t, e, fmt.Sprint("c2", i), num, "2", now)
			if h.contacts[num].Fields["city"] != "Mumbai" || h.lastText(num) != "See you in Mumbai." {
				t.Errorf("saved %q, said %q", h.contacts[num].Fields["city"], h.lastText(num))
			}
		}
	}
	stats, err := e.FlowStats(ctx, f.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]StepCount{}
	for _, s := range stats {
		got[s.NodeID] = s
	}
	if c := got["city"]; c.Reached != 3 || c.Branches["asked"] != 3 || c.Branches["m"] != 2 {
		t.Errorf("city: %+v", c)
	}
	if got["ok"].Reached != 2 {
		t.Errorf("ok: %+v", got["ok"])
	}
}

// A chat with staff that is in use never runs out; one nobody touched for three days does.
func TestAPausedChatInUseStaysWithStaff(t *testing.T) {
	e, _ := newEngine(t)
	ctx := context.Background()
	fl := exhibitionFlow()
	fl.StartsOn, fl.EndsOn = "", ""
	if _, err := e.SaveFlow(ctx, 0, fl); err != nil {
		t.Fatal(err)
	}
	const num = "919800000103"
	in(t, e, "p1", num, "EXH1", time.Now())
	in(t, e, "p2", num, "talk to a person", time.Now())
	age := func() {
		t.Helper()
		if _, err := e.Pool.Exec(ctx, `UPDATE chatbot_conversations SET updated_at = now() - interval '50 hours' WHERE number = $1`, num); err != nil {
			t.Fatal(err)
		}
	}
	later := time.Now().Add(30 * time.Hour) // 80 hours after the aged time
	age()
	in(t, e, "p3", num, "are you there?", time.Now())
	if got := in(t, e, "p4", num, "hello", later); got != "paused" {
		t.Errorf("after the visitor wrote: %s", got)
	}
	age()
	e.Outgoing(ctx, Message{MessageID: "p5", To: num, Text: "Yes, here"}, time.Now())
	if got := in(t, e, "p6", num, "good", later); got != "paused" {
		t.Errorf("after staff wrote: %s", got)
	}
	age()
	if got := in(t, e, "p7", num, "good", later); got == "paused" || chatStatus(t, e, num, "p7") != "done" {
		t.Errorf("untouched for three days: %s", got)
	}
}

// A question reached by a time limit gets its own follow-up, not blocked by the earlier question's.
func TestFollowUpOfTheNextQuestion(t *testing.T) {
	e, h := newEngine(t)
	ctx := context.Background()
	fl := FlowInput{Name: "Two", On: true, TriggerCode: "TWO", Graph: Graph{
		Start: "a",
		Nodes: []Node{{ID: "a", Type: NodeQuestion, Text: "A?", TimeoutSeconds: 3600, FollowUp: &FollowUp{After: "read", WaitSeconds: 86400, Text: "A again"}},
			{ID: "b", Type: NodeQuestion, Text: "B?", FollowUp: &FollowUp{After: "read", WaitSeconds: 600, Text: "B again"}}, {ID: "end", Type: NodeEnd}},
		Edges: []Edge{{From: "a", To: "b"}, {From: "a", To: "b", When: "timeout"}, {From: "b", To: "end"}},
	}}
	if _, err := e.SaveFlow(ctx, 0, fl); err != nil {
		t.Fatal(err)
	}
	const num = "919800000104"
	now := time.Now()
	read := func(id string) string {
		t.Helper()
		if err := e.MessageSent(ctx, h.lastRef(num), id); err != nil {
			t.Fatal(err)
		}
		r, err := e.Status(ctx, Status{MessageID: id, Status: "read"}, now)
		if err != nil {
			t.Fatal(err)
		}
		return r.Handled
	}
	in(t, e, "q1", num, "TWO", now)
	if got := read("WA-A"); got != "follow_up" {
		t.Fatalf("A read: %s", got)
	}
	if n, err := e.RunDue(ctx, now.Add(61*time.Minute)); n != 1 || err != nil || h.lastText(num) != "B?" {
		t.Fatalf("time limit: %d %v %q", n, err, h.lastText(num))
	}
	if got := read("WA-B"); got != "follow_up" || timers(t, e, num) != "follow_up:b" {
		t.Errorf("B read: %s, timers %s", got, timers(t, e, num))
	}
}

func TestJSONEscapeKeepsATypedQuote(t *testing.T) {
	for _, s := range []string{`2.5"`, `"`, `"x"`, `a\`, "", "line\nbreak"} {
		var got struct{ V string }
		if err := json.Unmarshal([]byte(`{"V":"`+jsonEscape(s)+`"}`), &got); err != nil || got.V != s {
			t.Errorf("%q: %q %v", s, got.V, err)
		}
	}
}

// Only a few API steps wait on an outside server at a time; one that gets no turn takes the error way.
func TestAPICallsAtOnceAreLimited(t *testing.T) {
	e, h := newEngine(t)
	ctx := context.Background()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		io.WriteString(w, `{}`)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	hosts := []string{u.Host}
	if _, err := e.UpdateSettings(ctx, SettingsInput{APIHosts: &hosts}); err != nil {
		t.Fatal(err)
	}
	fl := FlowInput{Name: "Api", On: true, TriggerCode: "APIS", Graph: Graph{
		Start: "get",
		Nodes: []Node{{ID: "get", Type: NodeAPI, API: &API{Method: "GET", URL: srv.URL, TimeoutSeconds: 1}},
			{ID: "ok", Type: NodeMessage, Text: "Got it."}, {ID: "bad", Type: NodeMessage, Text: "Try later."}, {ID: "end", Type: NodeEnd}},
		Edges: []Edge{{From: "get", To: "ok", When: "ok"}, {From: "get", To: "bad", When: "error"}, {From: "ok", To: "end"}, {From: "bad", To: "end"}},
	}}
	if _, err := e.SaveFlow(ctx, 0, fl); err != nil {
		t.Fatal(err)
	}
	for range maxAPICalls {
		e.slots() <- struct{}{}
	}
	in(t, e, "k1", "919800000105", "APIS", time.Now())
	if h.lastText("919800000105") != "Try later." || calls.Load() != 0 {
		t.Errorf("no turn: %q, %d calls", h.lastText("919800000105"), calls.Load())
	}
	for range maxAPICalls {
		<-e.slots()
	}
	for i := range maxAPICalls + 2 {
		in(t, e, fmt.Sprint("k2", i), "919800000105", "APIS", time.Now())
	}
	if h.lastText("919800000105") != "Got it." || calls.Load() != maxAPICalls+2 {
		t.Errorf("turns given back: %q, %d calls", h.lastText("919800000105"), calls.Load())
	}
}
