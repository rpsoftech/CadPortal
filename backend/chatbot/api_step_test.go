package chatbot

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// apiFlow greets, asks a server twice, says what it got and asks a question.
func apiFlow(t *testing.T, e *Engine, serve http.HandlerFunc) {
	t.Helper()
	ctx := context.Background()
	srv := httptest.NewServer(serve)
	t.Cleanup(srv.Close)
	e.HTTP = srv.Client()
	hosts := []string{"api.test"}
	u, _ := url.Parse(srv.URL)
	e.HTTP.Transport = toServer{u.Host}
	if _, err := e.UpdateSettings(ctx, SettingsInput{APIHosts: &hosts}); err != nil {
		t.Fatal(err)
	}
	api := func(n string) *API {
		return &API{Method: "GET", URL: "http://api.test/" + n, TimeoutSeconds: 5, Map: []APIMap{{Var: n, Path: "v"}}}
	}
	if _, err := e.SaveFlow(ctx, 0, FlowInput{Name: "Api", On: true, TriggerCode: "APIS", Graph: Graph{
		Start: "hi",
		Nodes: []Node{{ID: "hi", Type: NodeMessage, Text: "One moment."}, {ID: "one", Type: NodeAPI, API: api("one")}, {ID: "two", Type: NodeAPI, API: api("two")},
			{ID: "q", Type: NodeQuestion, Text: "{var.one} and {var.two}. Which?"}, {ID: "again", Type: NodeAPI, API: api("one")},
			{ID: "bye", Type: NodeMessage, Text: "Thanks, {answer.q}."}, {ID: "end", Type: NodeEnd}},
		Edges: []Edge{{From: "hi", To: "one"}, {From: "one", To: "two"}, {From: "two", To: "q"}, {From: "q", To: "again"}, {From: "again", To: "bye"}, {From: "bye", To: "end"}},
	}}); err != nil {
		t.Fatal(err)
	}
}

// toServer sends every call to the test server, whatever the name.
type toServer struct{ host string }

func (s toServer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.URL.Host = s.host
	return http.DefaultTransport.RoundTrip(r)
}

// No database connection is held while an outside server is asked, each step is asked once, and what the
// flow said before it is said once.
func TestAPIStepHoldsNoDatabase(t *testing.T) {
	e, h := newEngine(t)
	var asked []string
	held := int32(0)
	apiFlow(t, e, func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		held += e.Pool.Stat().AcquiredConns()
		fmt.Fprintf(w, `{"v": "got %s"}`, r.URL.Path[1:])
	})
	const num = "919800000201"
	if got := in(t, e, "a1", num, "APIS", time.Now()); got != "started" {
		t.Fatal(got)
	}
	if held != 0 {
		t.Errorf("%d connections held during the calls", held)
	}
	if got := strings.Join(asked, " "); got != "/one /two" {
		t.Errorf("asked %s", got)
	}
	if len(h.queued) != 2 || h.lastText(num) != "got one and got two. Which?" {
		t.Errorf("said %q", h.queued)
	}
	var msgs, steps int
	e.Pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM chatbot_messages), (SELECT count(*) FROM chatbot_steps)`).Scan(&msgs, &steps)
	if msgs != 2 || steps != 4 {
		t.Errorf("%d messages, %d steps", msgs, steps)
	}
}

// While a message waits on a server: the person's next message and the timers wait for it, and staff can
// take the chat over, which the bot then leaves alone.
func TestWhileAnAPIStepIsAsked(t *testing.T) {
	e, h := newEngine(t)
	ctx := context.Background()
	inCall, goOn := make(chan string), make(chan bool)
	apiFlow(t, e, func(w http.ResponseWriter, r *http.Request) {
		inCall <- r.URL.Path
		<-goOn
		fmt.Fprint(w, `{"v": "x"}`)
	})
	const num = "919800000202"
	now := time.Now()
	send := func(id, text string) chan string {
		out := make(chan string, 1)
		go func() {
			r, err := e.Incoming(ctx, Message{MessageID: id, From: num, Text: text}, now)
			out <- fmt.Sprint(r.Handled, err)
		}()
		return out
	}
	first := send("w1", "APIS")
	<-inCall
	next := send("w2", "rings")
	select {
	case got := <-next:
		t.Fatalf("the next message did not wait: %s", got)
	case <-time.After(200 * time.Millisecond):
	}
	goOn <- true
	<-inCall
	goOn <- true
	if got := <-first; got != "started<nil>" {
		t.Fatal(got)
	}

	// "rings" is now the answer, and its API step is being asked.
	<-inCall
	if _, err := e.Pool.Exec(ctx, `INSERT INTO chatbot_timers (conversation_id, kind, node_id, since, due_at)
		SELECT id, 'timeout', node_id, now(), now() - interval '1 minute' FROM chatbot_conversations`); err != nil {
		t.Fatal(err)
	}
	if n, err := e.RunDue(ctx, now); n != 0 || err != nil {
		t.Errorf("a timer ran meanwhile: %d %v", n, err)
	}
	said := h.lastText(num)
	if r, err := e.Outgoing(ctx, Message{MessageID: "w3", To: num, Text: "Hello, this is Asha"}, now); err != nil || r.Handled != "taken_over" {
		t.Fatalf("staff: %+v %v", r, err)
	}
	goOn <- true
	if got := <-next; got != "paused<nil>" || h.lastText(num) != said {
		t.Errorf("after staff took over: %s, said %q", got, h.lastText(num))
	}
}

func TestTurnsGoInOrder(t *testing.T) {
	var q turns
	ctx := context.Background()
	done, _ := q.wait(ctx, "a")
	if _, ok := q.try("a"); ok {
		t.Error("taken twice")
	}
	if free, ok := q.try("b"); !ok {
		t.Error("another number waits")
	} else {
		free()
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := q.wait(gone, "a"); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	got := make(chan bool)
	go func() {
		free, _ := q.wait(ctx, "a")
		got <- true
		free()
	}()
	select {
	case <-got:
		t.Error("did not wait behind one that gave up")
	case <-time.After(50 * time.Millisecond):
	}
	done()
	<-got
	for range 100 {
		q.mu.Lock()
		n := len(q.last)
		q.mu.Unlock()
		if n == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Error("numbers are left behind")
}
