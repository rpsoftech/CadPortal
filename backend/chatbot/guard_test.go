package chatbot

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// An API step never reaches this machine or the private network, whatever a name on the allowed list
// turns out to point at.
func TestAPIStepsReachOnlyPublicAddresses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	for _, host := range []string{"127.0.0.1", "localhost"} {
		resp, err := publicOnly.Get("http://" + host + ":" + port)
		if err == nil {
			resp.Body.Close()
			t.Errorf("%s was reached", host)
		} else if !strings.Contains(err.Error(), "not a public address") {
			t.Errorf("%s: %v", host, err)
		}
	}
	for addr, ok := range map[string]bool{
		"8.8.8.8:443": true, "[2606:4700::1111]:443": true,
		"10.0.0.1:80": false, "172.17.0.1:80": false, "192.168.1.5:80": false, "169.254.169.254:80": false,
		"100.64.0.1:80": false, "0.0.0.0:80": false, "224.0.0.1:80": false, "[::1]:80": false, "[fe80::1%eth0]:80": false,
		"[fd00::1]:80": false, "[::ffff:127.0.0.1]:80": false, "[64:ff9b::a00:1]:80": false,
	} {
		if err := refusePrivate("tcp", addr, nil); (err == nil) != ok {
			t.Errorf("%s: %v", addr, err)
		}
	}
}

func TestAllowedHostsArePublicNames(t *testing.T) {
	for h, ok := range map[string]bool{
		"api.example.com": true, "api.example.com:8443": true, "8.8.8.8": true,
		"localhost": false, "localhost:8080": false, "x.localhost": false, "127.0.0.1": false, "10.0.0.1:80": false,
		"169.254.169.254": false, "api.example.com:0": false, "api.example.com:65536": false, "-x.com": false,
	} {
		if got := goodHost(h); got != ok {
			t.Errorf("%s: %v", h, got)
		}
	}
}

// One person has one lock, with or without the hidden id beside the number.
func TestOneLockForANumber(t *testing.T) {
	e, _ := newEngine(t)
	ctx := context.Background()
	const num = "919800000201"
	tx, err := e.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if err := lockNumber(ctx, tx, num, ""); err != nil {
		t.Fatal(err)
	}
	short, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	if r, err := e.Incoming(short, Message{MessageID: "l1", From: num, LID: "77@lid", Text: "hi"}, time.Now()); err == nil {
		t.Errorf("handled beside the other message: %v", r)
	}
}

// The wrong-secret limit believes X-Real-IP only from a proxy beside the program, and a flood of
// addresses does not forgive the ones already stopped.
func TestWrongSecretLimit(t *testing.T) {
	r := httptest.NewRequest("POST", "/", nil)
	r.Header.Set("X-Real-IP", "1.2.3.4")
	r.RemoteAddr = "172.18.0.5:999"
	if got := clientIP(r); got != "1.2.3.4" {
		t.Errorf("behind the proxy: %s", got)
	}
	r.RemoteAddr = "9.9.9.9:999"
	if got := clientIP(r); got != "9.9.9.9" {
		t.Errorf("from outside: %s", got)
	}
	l := &failLimiter{tokens: map[string]*bucket{}}
	now := time.Now()
	for range 11 {
		l.allow("bad", now)
	}
	for i := range maxFailAddrs + 50 {
		l.allow("a"+strconv.Itoa(i), now)
	}
	if l.allow("bad", now) {
		t.Error("the stopped address was forgiven")
	}
	if len(l.tokens) > maxFailAddrs+1 {
		t.Errorf("%d addresses kept", len(l.tokens))
	}
}

// A sum that is no number never reaches the chat's saved values.
func TestAddingKeepsToNumbers(t *testing.T) {
	e, _ := newEngine(t)
	ctx := context.Background()
	flow := func(by string) FlowInput {
		return FlowInput{Name: "Add", On: true, TriggerCode: "ADDS", Graph: Graph{Start: "ask",
			Nodes: []Node{{ID: "ask", Type: NodeQuestion, Text: "How many?"}, {ID: "keep", Type: NodeSet, SetVar: "n", Value: "{answer.ask}"},
				{ID: "add", Type: NodeSet, SetVar: "n", Value: by, Add: true}, {ID: "end", Type: NodeEnd}},
			Edges: []Edge{{From: "ask", To: "keep"}, {From: "keep", To: "add"}, {From: "add", To: "end"}}}}
	}
	for _, by := range []string{"NaN", "Inf", "-inf"} {
		if _, err := e.SaveFlow(ctx, 0, flow(by)); err == nil {
			t.Errorf("adding %s was saved", by)
		}
	}
	if _, err := e.SaveFlow(ctx, 0, flow("1")); err != nil {
		t.Fatal(err)
	}
	for i, typed := range []string{"inf", "NaN", "4"} {
		num := fmt.Sprint("91980000021", i)
		in(t, e, fmt.Sprint("n", i), num, "ADDS", time.Now())
		if got := in(t, e, fmt.Sprint("m", i), num, typed, time.Now()); got != "done" {
			t.Errorf("%s: %s", typed, got)
		}
		var v string
		e.Pool.QueryRow(ctx, `SELECT vars->>'var.n' FROM chatbot_conversations WHERE number = $1`, num).Scan(&v)
		if want := []string{"1", "1", "5"}[i]; v != want {
			t.Errorf("%s + 1 = %s, want %s", typed, v, want)
		}
	}
	if err := (&conversation{Vars: map[string]any{"x": func() {}}}).save(ctx, nil); err == nil {
		t.Error("values that cannot be written were saved")
	}
}

// The WhatsApp server fetches a picture's address, so an address on a private network is not handed to it.
func TestPictureAddresses(t *testing.T) {
	for _, u := range []string{"https://img.example.com/a.jpg", "http://img.example.com:8080/a.jpg?x=1", "https://IMG.Example.COM/a.jpg", "https://8.8.8.8/a.jpg"} {
		if !publicURL(u) {
			t.Errorf("%s refused", u)
		}
	}
	for _, u := range []string{"", "ftp://img.example.com/a", "file:///etc/passwd", "https://", "http://localhost/a", "http://127.0.0.1/a",
		"http://10.0.0.5/a", "http://192.168.1.4:9000/a", "http://169.254.169.254/latest", "http://[::1]/a", "http://minio:9000/a", "http://nas.local/a",
		"http://db.internal/a", "http://127.1/a", "http://2130706433/a", "http://0x7f.0x1/a", "http://img.example.com@10.0.0.5/a", "http://user:pw@img.example.com/a",
		"http://localhost./a"} {
		if publicURL(u) {
			t.Errorf("%s allowed", u)
		}
	}
}
