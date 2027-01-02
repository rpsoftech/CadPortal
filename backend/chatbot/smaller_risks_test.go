package chatbot

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestFillURL(t *testing.T) {
	for _, c := range []struct{ typed, want string }{
		{"Ram Shah", "https://x.test/c/Ram%20Shah/v?q=Ram+Shah"},
		{"a/b?c&d", "https://x.test/c/a%2Fb%3Fc&d/v?q=a%2Fb%3Fc%26d"},
		{"..", ""}, {".", ""},
	} {
		got, err := fillURL("https://x.test/c/{answer.a}/v?q={answer.a}", func(string) string { return c.typed })
		if got != c.want || (err != nil) != (c.want == "") {
			t.Errorf("%q: %q %v", c.typed, got, err)
		}
	}
}

func TestAPIStepChecks(t *testing.T) {
	for _, c := range []struct {
		a  API
		ok bool
	}{
		{API{URL: "https://x.test/a/{answer.a}", Header: "X-Api-Key", Secret: "k"}, true},
		{API{URL: "http://x.test/a"}, true},
		{API{URL: "http://x.test/a", Header: "X-Api-Key", Secret: "k"}, false},
		{API{URL: "https://x.test/a", Header: "Host", Secret: "k"}, false},
		{API{URL: "https://x.test/a", Header: "content-type", Secret: "k"}, false},
		{API{URL: "https://{answer.a}/a"}, false},
		{API{URL: "https://x.test{answer.a}?b"}, false},
	} {
		c.a.Method = "GET"
		if err := c.a.check(nil); (err == nil) != c.ok {
			t.Errorf("%+v: %v", c.a, err)
		}
	}
	g := Graph{Start: "q", Nodes: []Node{{ID: "q", Type: NodeQuestion, Text: "Name?", Var: "my name"}}}
	if err := g.Check(Catalog{}, nil); err == nil {
		t.Error("an answer no tag can read was accepted")
	}
}

func TestNumberWithADevice(t *testing.T) {
	for raw, want := range map[string]string{
		"919876543210:12@s.whatsapp.net": "919876543210", "919876543210@s.whatsapp.net": "919876543210", "+91 98765 43210": "919876543210",
	} {
		if got, err := number(raw); got != want || err != nil {
			t.Errorf("%s: %s %v", raw, got, err)
		}
	}
	e, _ := newEngine(t)
	r, err := e.Incoming(context.Background(), Message{MessageID: "d1", From: "555:7@lid", Text: "hi"}, time.Now())
	if err != nil || r.Handled != "no_number" {
		t.Errorf("lid with a device: %+v %v", r, err)
	}
}

// A loop of API steps that never waits for the person stops asking and takes the error way.
func TestAPIStepsOfOneMessageAreLimited(t *testing.T) {
	e, h := newEngine(t)
	asked := 0
	apiFlow(t, e, func(w http.ResponseWriter, r *http.Request) { asked++; fmt.Fprint(w, `{"v": 1}`) })
	api := &API{Method: "GET", URL: "http://api.test/{var.n}"}
	if _, err := e.SaveFlow(context.Background(), 0, FlowInput{Name: "Loop", On: true, TriggerCode: "LOOP", Graph: Graph{
		Start: "n",
		Nodes: []Node{{ID: "n", Type: NodeSet, SetVar: "n", Value: "1", Add: true}, {ID: "get", Type: NodeAPI, API: api},
			{ID: "sorry", Type: NodeMessage, Text: "Sorry."}, {ID: "end", Type: NodeEnd}},
		Edges: []Edge{{From: "n", To: "get"}, {From: "get", To: "n", When: "ok"}, {From: "get", To: "sorry", When: "error"}, {From: "sorry", To: "end"}},
	}}); err != nil {
		t.Fatal(err)
	}
	const num = "919800000301"
	in(t, e, "p1", num, "LOOP", time.Now())
	if asked != maxAPISteps || h.lastText(num) != "Sorry." {
		t.Errorf("asked %d times, said %q", asked, h.lastText(num))
	}
}

// Staff saving the visitor at the same moment does not lose the visitor's message.
func TestASecondTryAfterASameNewRecord(t *testing.T) {
	e, _ := newEngine(t)
	runs := 0
	clash := &pgconn.PgError{Code: "23505"}
	if err := e.txAPI(context.Background(), func(pgx.Tx, *apiCalls) error {
		if runs++; runs == 1 {
			return fmt.Errorf("save: %w", clash)
		}
		return nil
	}); err != nil || runs != 2 {
		t.Errorf("%d runs, %v", runs, err)
	}
	runs = 0
	if err := e.txAPI(context.Background(), func(pgx.Tx, *apiCalls) error { runs++; return clash }); err == nil || runs != 2 {
		t.Errorf("one that stays: %d runs, %v", runs, err)
	}
}

func TestStaffNumbersOnce(t *testing.T) {
	e, _ := newEngine(t)
	nums := []string{"+91 98765 43210", "919876543210", "919876543211"}
	st, err := e.UpdateSettings(context.Background(), SettingsInput{HandoffNumbers: &nums})
	if err != nil || strings.Join(st.HandoffNumbers, " ") != "919876543210 919876543211" {
		t.Errorf("%v %v", st.HandoffNumbers, err)
	}
}
