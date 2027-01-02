package chatbot

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// fakeHost is a host program kept in memory.
type fakeHost struct {
	contacts map[string]*Contact
	queued   []string // number|text|ref
	media    []string
	mediaRef []string
	handoffs []string
	optOuts  map[string]bool
	visits   int
	buttons  bool
}

func newFakeHost() *fakeHost {
	return &fakeHost{contacts: map[string]*Contact{}, optOuts: map[string]bool{}}
}

func (h *fakeHost) Catalog() Catalog {
	return Catalog{
		Fields:  []Field{{Key: "name", Label: "Name"}, {Key: "shop", Label: "Shop"}, {Key: "city", Label: "City"}},
		Checks:  []Call{{Key: "missing_details", Label: "Details missing", Outcomes: []string{"yes", "no"}}},
		Actions: []Call{{Key: "start_visit", Label: "Count the visit"}},
	}
}

func (h *fakeHost) CheckText(t string) error {
	if strings.Contains(t, "{bad}") {
		return fmt.Errorf("unknown tag {bad}")
	}
	return nil
}

func (h *fakeHost) Contact(_ context.Context, _ pgx.Tx, num string) (Contact, bool, error) {
	c, ok := h.contacts[num]
	if !ok {
		return Contact{}, false, nil
	}
	cc := *c
	cc.OptedOut = h.optOuts[num]
	return cc, true, nil
}

func (h *fakeHost) Check(_ context.Context, _ pgx.Tx, c Conv, call string, _ map[string]string) (string, error) {
	ct := h.contacts[c.Number]
	if ct == nil || ct.Fields["name"] == "" || ct.Fields["shop"] == "" || ct.Fields["city"] == "" {
		return "yes", nil
	}
	return "no", nil
}

func (h *fakeHost) Action(_ context.Context, _ pgx.Tx, c Conv, call string, _ map[string]string) (string, string, error) {
	h.visits++
	if h.contacts[c.Number] == nil {
		h.contacts[c.Number] = &Contact{Ref: "c-" + c.Number, Fields: map[string]string{"name": c.SenderName}}
	}
	return "", h.contacts[c.Number].Ref, nil
}

func (h *fakeHost) SaveField(_ context.Context, _ pgx.Tx, c Conv, field, value string) error {
	h.contacts[c.Number].Fields[field] = value
	return nil
}

func (h *fakeHost) Render(_ context.Context, _ pgx.Tx, c Conv, t string) string {
	name := ""
	if ct := h.contacts[c.Number]; ct != nil {
		name = ct.Fields["name"]
	}
	return strings.ReplaceAll(t, "{customer_name}", name)
}

// dropUndone forgets what was queued in a transaction that was taken back, as a real host's tables do.
func (h *fakeHost) dropUndone(ctx context.Context, tx pgx.Tx) {
	kept := func(ref string) bool {
		var ok bool
		err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chatbot_messages WHERE 'cb:' || id = $1)`, ref).Scan(&ok)
		return err != nil || ok
	}
	h.queued = slices.DeleteFunc(h.queued, func(q string) bool { return !kept(q[strings.LastIndex(q, "|")+1:]) })
	for i := len(h.media) - 1; i >= 0; i-- {
		if !kept(h.mediaRef[i]) {
			h.media, h.mediaRef = slices.Delete(h.media, i, i+1), slices.Delete(h.mediaRef, i, i+1)
		}
	}
}

func (h *fakeHost) Queue(ctx context.Context, tx pgx.Tx, c Conv, t, ref string) error {
	h.dropUndone(ctx, tx)
	h.queued = append(h.queued, c.Number+"|"+t+"|"+ref)
	return nil
}

func (h *fakeHost) QueueMedia(ctx context.Context, tx pgx.Tx, c Conv, urls []string, caption, ref string) error {
	h.dropUndone(ctx, tx)
	h.mediaRef = append(h.mediaRef, ref)
	h.media = append(h.media, strings.Join(urls, ","))
	return nil
}

func (h *fakeHost) OptOut(_ context.Context, _ pgx.Tx, num string, out bool) error {
	h.optOuts[num] = out
	return nil
}

func (h *fakeHost) Handoff(_ context.Context, _ pgx.Tx, c Conv, reason string) error {
	h.handoffs = append(h.handoffs, c.Number+": "+reason)
	return nil
}

func (h *fakeHost) IsOwnMessage(context.Context, pgx.Tx, string, string, string) (bool, error) {
	return false, nil
}

func (h *fakeHost) AnsweredSince(context.Context, pgx.Tx, string, time.Time) (bool, error) {
	return false, nil
}

// lastText is the text of the newest message queued to a number.
func (h *fakeHost) lastText(num string) string {
	for i := len(h.queued) - 1; i >= 0; i-- {
		if p := strings.SplitN(h.queued[i], "|", 3); p[0] == num {
			return p[1]
		}
	}
	return ""
}

func (h *fakeHost) lastRef(num string) string {
	for i := len(h.queued) - 1; i >= 0; i-- {
		if p := strings.SplitN(h.queued[i], "|", 3); p[0] == num {
			return p[2]
		}
	}
	return ""
}

// testPool is a fresh copy of the module's tables in a database of its own (the module cannot use the
// host's test helpers: they import it).
func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		base = "postgres://cad:cad@localhost:5433/cad_portal_test?sslmode=disable"
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("test database unavailable in CI: %v", err)
		}
		t.Skipf("test database unavailable: %v", err)
	}
	defer admin.Close(ctx)
	const name = "cad_portal_chatbot_test"
	if _, err := admin.Exec(ctx, "SELECT pg_advisory_lock(7301203)"); err != nil {
		t.Fatal(err)
	}
	var exists bool
	admin.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", name).Scan(&exists)
	if !exists {
		if _, err := admin.Exec(ctx, `CREATE DATABASE "`+name+`"`); err != nil {
			t.Fatal(err)
		}
	}
	admin.Exec(ctx, "SELECT pg_advisory_unlock(7301203)")
	u, _ := url.Parse(base)
	u.Path = "/" + name
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, "DROP SCHEMA public CASCADE; CREATE SCHEMA public"); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(u.String()); err != nil {
		t.Fatal(err)
	}
	return pool
}

func newEngine(t *testing.T) (*Engine, *fakeHost) {
	t.Helper()
	pool := testPool(t)
	h := newFakeHost()
	return &Engine{Pool: pool, Host: h, Key: []byte("test-key-0123456789")}, h
}

// apiAt makes the engine reach srv as api.example.com, and answers that address: an API step does not
// call this machine.
func apiAt(e *Engine, srv *httptest.Server) string {
	e.HTTP = &http.Client{CheckRedirect: noRedirect, Transport: &http.Transport{
		TLSClientConfig: srv.Client().Transport.(*http.Transport).TLSClientConfig,
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, network, srv.Listener.Addr().String())
		}}}
	if srv.TLS != nil {
		return "https://api.example.com"
	}
	return "http://api.example.com"
}

// The exhibition chat as a flow: count the visit, then ask only what is missing.
func exhibitionFlow() FlowInput {
	return FlowInput{
		Name: "GGJS", On: true, TriggerCode: "EXH1", StartsOn: "2026-12-26", EndsOn: "2026-12-28",
		Graph: Graph{
			Start: "visit",
			Nodes: []Node{
				{ID: "visit", Type: NodeAction, Call: "start_visit"},
				{ID: "missing", Type: NodeCheck, Call: "missing_details"},
				{ID: "name", Type: NodeQuestion, Text: "Your name?", SaveTo: "name", SkipIfKnown: true,
					Validate: &Validate{Pattern: `\pL{2,}`, Error: "Please type your name."}},
				{ID: "shop", Type: NodeQuestion, Text: "Your shop, {answer.name}?", SaveTo: "shop", SkipIfKnown: true,
					FollowUp: &FollowUp{After: "read", WaitSeconds: 1200, Text: "Still there?"}},
				{ID: "city", Type: NodeQuestion, Text: "Your city?", SaveTo: "city", SkipIfKnown: true},
				{ID: "thanks", Type: NodeMessage, Text: "Thank you {customer_name}!"},
				{ID: "end", Type: NodeEnd},
			},
			Edges: []Edge{
				{From: "visit", To: "missing"}, {From: "missing", To: "name", When: "yes"}, {From: "missing", To: "end", When: "no"},
				{From: "name", To: "shop"}, {From: "shop", To: "city"}, {From: "city", To: "thanks"}, {From: "thanks", To: "end"},
			},
			Settings: FlowSettings{HandoffPattern: `(?i)talk to a person`, HandoffText: "Someone will reply soon.",
				TestNumbers: []string{"919000000001"}},
		},
	}
}

func ist(day, clock string) time.Time {
	loc, _ := time.LoadLocation("Asia/Kolkata")
	t, _ := time.ParseInLocation("2006-01-02 15:04", day+" "+clock, loc)
	return t
}

func in(t *testing.T, e *Engine, id, from, text string, at time.Time) string {
	t.Helper()
	r, err := e.Incoming(context.Background(), Message{MessageID: id, From: from, Text: text}, at)
	if err != nil {
		t.Fatalf("%s: %v", id, err)
	}
	return r.Handled
}

func TestExhibitionFlow(t *testing.T) {
	e, h := newEngine(t)
	ctx := context.Background()
	f, err := e.SaveFlow(ctx, 0, exhibitionFlow())
	if err != nil {
		t.Fatal(err)
	}
	at := ist("2026-12-26", "00:00")
	if got := in(t, e, "m1", "919800000001@s.whatsapp.net", "Hi, I visited GGJS (exh1)", at); got != "started" {
		t.Fatalf("start: %s", got)
	}
	if got := in(t, e, "m1", "919800000001", "again", at); got != "duplicate" {
		t.Errorf("same id: %s", got)
	}
	if h.lastText("919800000001") != "Your name?" || h.visits != 1 {
		t.Fatalf("asked %q, visits %d", h.lastText("919800000001"), h.visits)
	}
	if got := in(t, e, "m2", "919800000001", "1", at); got != "retry" || !strings.HasPrefix(h.lastText("919800000001"), "Please type your name.") {
		t.Fatalf("bad answer: %s %q", got, h.lastText("919800000001"))
	}
	in(t, e, "m3", "919800000001", "Ravi", at)
	if h.lastText("919800000001") != "Your shop, Ravi?" {
		t.Fatalf("shop question: %q", h.lastText("919800000001"))
	}
	in(t, e, "m4", "919800000001", "Mehta Jewellers", at)
	if got := in(t, e, "m5", "919800000001", "Surat", ist("2026-12-28", "23:59")); got != "done" {
		t.Fatalf("last answer: %s", got)
	}
	if h.lastText("919800000001") != "Thank you Ravi!" || h.contacts["919800000001"].Fields["city"] != "Surat" {
		t.Errorf("end: %q %+v", h.lastText("919800000001"), h.contacts["919800000001"])
	}
	// A saved customer: counted, nothing asked.
	before := len(h.queued)
	if got := in(t, e, "m6", "919800000001", "hi EXH1", at); got != "started" || len(h.queued) != before || h.visits != 2 {
		t.Errorf("known customer: %s, %d new messages, visits %d", got, len(h.queued)-before, h.visits)
	}
	// Outside the days, no code, or another code: ordinary chat.
	for id, c := range map[string]struct {
		text string
		at   time.Time
	}{"o1": {"Hi EXH1", ist("2026-12-25", "23:59")}, "o2": {"Hi EXH1", ist("2026-12-29", "00:00")}, "o3": {"Hi GGJS", at}, "o4": {"EXH12", at}} {
		if got := in(t, e, id, "919800000002", c.text, c.at); got != "ignored" {
			t.Errorf("%s: %s", id, got)
		}
	}
	// A test number runs the flow while it is off.
	off := exhibitionFlow()
	off.On = false
	if _, err := e.SaveFlow(ctx, f.ID, off); err != nil {
		t.Fatal(err)
	}
	if got := in(t, e, "t1", "919000000001", "EXH1", at); got != "started" {
		t.Errorf("test number: %s", got)
	}
	if got := in(t, e, "t2", "919800000003", "EXH1", at); got != "ignored" {
		t.Errorf("flow off: %s", got)
	}
	// The drop-off view can read which way each step went.
	var branch string
	if err := e.Pool.QueryRow(ctx, `SELECT branch FROM chatbot_steps WHERE node_id = 'missing' ORDER BY id LIMIT 1`).Scan(&branch); err != nil || branch != "yes" {
		t.Errorf("step log: %q %v", branch, err)
	}
}

func TestStopHandoffAndTakeOver(t *testing.T) {
	e, h := newEngine(t)
	ctx := context.Background()
	if _, err := e.SaveFlow(ctx, 0, exhibitionFlow()); err != nil {
		t.Fatal(err)
	}
	at := ist("2026-12-27", "10:00")
	in(t, e, "a1", "919800000010", "EXH1", at)
	if got := in(t, e, "a2", "919800000010", "I want to talk to a person", at); got != "handoff" || len(h.handoffs) != 1 {
		t.Fatalf("handoff: %s %v", got, h.handoffs)
	}
	n := len(h.queued)
	if got := in(t, e, "a3", "919800000010", "Ravi", at); got != "paused" || len(h.queued) != n {
		t.Errorf("while with staff: %s", got)
	}
	var convID int64
	e.Pool.QueryRow(ctx, `SELECT id FROM chatbot_conversations WHERE number = '919800000010' AND status = 'paused'`).Scan(&convID)
	if err := e.HandBack(ctx, convID); err != nil {
		t.Fatal(err)
	}
	in(t, e, "a4", "919800000010", "Ravi", at)
	if h.lastText("919800000010") != "Your shop, Ravi?" {
		t.Errorf("after hand-back: %q", h.lastText("919800000010"))
	}
	// Someone at the stall types: the bot steps aside.
	if r, err := e.Outgoing(ctx, Message{MessageID: "out1", To: "919800000010", Text: "Hello Ravi, I am Keyur"}, at); err != nil || r.Handled != "taken_over" {
		t.Fatalf("outgoing: %+v %v", r, err)
	}
	// A copy of the bot's own question is not a person typing.
	in(t, e, "b1", "919800000011", "EXH1", at)
	if r, _ := e.Outgoing(ctx, Message{MessageID: "out2", To: "919800000011", Text: "Your name?"}, at); r.Handled != "own" {
		t.Errorf("echo of the bot: %s", r.Handled)
	}
	// STOP: opted out, nothing more; the code again takes it back.
	if got := in(t, e, "b2", "919800000011", "Stop.", at); got != "opted_out" || !h.optOuts["919800000011"] {
		t.Fatalf("stop: %s", got)
	}
	n = len(h.queued)
	in(t, e, "b3", "919800000011", "hello", at)
	if len(h.queued) != n {
		t.Error("a message went after STOP")
	}
	if got := in(t, e, "b4", "919800000011", "EXH1", at); got != "started" || h.optOuts["919800000011"] {
		t.Errorf("code after STOP: %s", got)
	}
	// Two wrong answers and no invalid link: a person takes over rather than a loop.
	in(t, e, "c1", "919800000012", "EXH1", at)
	in(t, e, "c2", "919800000012", "1", at)
	if got := in(t, e, "c3", "919800000012", "2", at); got != "handoff" {
		t.Errorf("stuck: %s", got)
	}
}

func TestFollowUpIdleAndAutoReply(t *testing.T) {
	e, h := newEngine(t)
	ctx := context.Background()
	fl := exhibitionFlow()
	fl.StartsOn, fl.EndsOn = "", ""
	fl.Graph.Settings.IdleSeconds, fl.Graph.Settings.IdleNudge, fl.Graph.Settings.IdleEndText = 3600, "Are you there?", "Bye for now."
	if _, err := e.SaveFlow(ctx, 0, fl); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	in(t, e, "f1", "919800000020", "EXH1", now)
	in(t, e, "f2", "919800000020", "Ravi", now)
	ref := h.lastRef("919800000020")
	if err := e.MessageSent(ctx, ref, "WA-1"); err != nil {
		t.Fatal(err)
	}
	if r, _ := e.Status(ctx, Status{MessageID: "WA-1", Status: "delivered"}, time.Now()); r.Handled != "updated" {
		t.Errorf("delivered: %s", r.Handled)
	}
	if r, _ := e.Status(ctx, Status{MessageID: "WA-1", Status: "read"}, time.Now()); r.Handled != "follow_up" {
		t.Fatalf("read: %s", r.Handled)
	}
	e.Status(ctx, Status{MessageID: "WA-1", Status: "delivered"}, time.Now())
	var d string
	e.Pool.QueryRow(ctx, `SELECT delivery FROM chatbot_messages WHERE wa_message_id = 'WA-1'`).Scan(&d)
	if d != "read" {
		t.Errorf("status went back to %s", d)
	}
	if n, _ := e.RunDue(ctx, time.Now()); n != 0 {
		t.Errorf("before the wait: %d", n)
	}
	if n, err := e.RunDue(ctx, time.Now().Add(21*time.Minute)); err != nil || n != 1 || h.lastText("919800000020") != "Still there?" {
		t.Fatalf("follow-up: %d %v %q", n, err, h.lastText("919800000020"))
	}
	// Idle: one nudge, then the chat ends.
	if n, _ := e.RunDue(ctx, time.Now().Add(61*time.Minute)); n != 1 || h.lastText("919800000020") != "Are you there?" {
		t.Fatalf("nudge: %d %q", n, h.lastText("919800000020"))
	}
	if n, _ := e.RunDue(ctx, time.Now().Add(122*time.Minute)); n != 1 || h.lastText("919800000020") != "Bye for now." {
		t.Fatalf("idle end: %d %q", n, h.lastText("919800000020"))
	}
	var st string
	e.Pool.QueryRow(ctx, `SELECT status FROM chatbot_conversations WHERE number = '919800000020' ORDER BY id DESC LIMIT 1`).Scan(&st)
	if st != "done" {
		t.Errorf("after idle: %s", st)
	}

	// Auto-reply outside any flow: once after the wait, unless someone answers first.
	on, wait, txt := true, 60, "We will reply soon, {customer_name}."
	if _, err := e.UpdateSettings(ctx, SettingsInput{AutoReplyOn: &on, AutoReplyWaitSeconds: &wait, AutoReplyText: &txt}); err != nil {
		t.Fatal(err)
	}
	if got := in(t, e, "r1", "919800000030", "Do you have Ganesh idols?", time.Now()); got != "auto_reply" {
		t.Fatalf("plain: %s", got)
	}
	if n, _ := e.RunDue(ctx, time.Now().Add(2*time.Minute)); n != 1 || h.lastText("919800000030") != "We will reply soon, ." {
		t.Fatalf("auto-reply: %d %q", n, h.lastText("919800000030"))
	}
	in(t, e, "r2", "919800000030", "Hello?", time.Now())
	if n, _ := e.RunDue(ctx, time.Now().Add(4*time.Minute)); n != 0 {
		t.Errorf("second auto-reply in a day: %d", n)
	}
	in(t, e, "r3", "919800000031", "hi", time.Now())
	e.Outgoing(ctx, Message{MessageID: "o1", To: "919800000031", Text: "Yes?"}, time.Now())
	if n, _ := e.RunDue(ctx, time.Now().Add(2*time.Minute)); n != 0 {
		t.Errorf("answered by hand, still auto-replied: %d", n)
	}
}

// A picture catalogue: fetch a page of photos from an API, send them, offer more or stop.
func TestAPIAndPictures(t *testing.T) {
	e, h := newEngine(t)
	ctx := context.Background()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Key") != "s3cret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		page := r.URL.Query().Get("page")
		if page == "3" {
			json.NewEncoder(w).Encode(map[string]any{"items": []any{}})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"category": r.URL.Query().Get("cat"), "items": []any{
			map[string]any{"url": "https://img.example.com/" + page + "a.jpg"}, map[string]any{"url": "http://169.254.169.254/x.jpg"}, map[string]any{"url": "https://img.example.com/" + page + "b.jpg"}}})
	}))
	defer srv.Close()
	api := apiAt(e, srv)
	hosts := []string{"api.example.com"}
	if _, err := e.UpdateSettings(ctx, SettingsInput{APIHosts: &hosts}); err != nil {
		t.Fatal(err)
	}
	if err := e.SetAPISecret(ctx, "shop_key", "s3cret"); err != nil {
		t.Fatal(err)
	}
	fl := FlowInput{Name: "Photos", On: true, TriggerCode: "PHOTOS", Graph: Graph{
		Start: "cat",
		Nodes: []Node{
			{ID: "cat", Type: NodeQuestion, Text: "Which category?", Var: "cat"},
			{ID: "page1", Type: NodeSet, SetVar: "page", Value: "1"},
			{ID: "fetch", Type: NodeAPI, API: &API{Method: "GET", URL: api + "/photos?cat={answer.cat}&page={var.page}",
				Header: "X-Key", Secret: "shop_key", Map: []APIMap{{Var: "photos", Path: "items[*].url"}, {Var: "cat", Path: "category"}}}},
			{ID: "send", Type: NodeMedia, Media: &Media{List: "var.photos", Caption: "{var.cat} designs"}},
			{ID: "more", Type: NodeQuestion, Text: "What next?", Options: []Option{{ID: "more", Label: "More images"},
				{ID: "stock", Label: "Ready stock"}, {ID: "stop", Label: "Stop", Match: `(?i)^(no|bas)$`}}, Buttons: true},
			{ID: "next", Type: NodeSet, SetVar: "page", Value: "1", Add: true},
			{ID: "none", Type: NodeMessage, Text: "No more pictures."},
			{ID: "fail", Type: NodeMessage, Text: "Sorry, try later."},
			{ID: "end", Type: NodeEnd},
		},
		Edges: []Edge{
			{From: "cat", To: "page1"}, {From: "page1", To: "fetch"}, {From: "fetch", To: "send", When: "ok"}, {From: "fetch", To: "fail", When: "error"},
			{From: "send", To: "more"}, {From: "send", To: "none", When: "empty"},
			{From: "more", To: "next", When: "more"}, {From: "more", To: "end", When: "stop"}, {From: "more", To: "end", When: "stock"},
			{From: "next", To: "fetch"}, {From: "none", To: "end"}, {From: "fail", To: "end"},
		},
	}}
	if _, err := e.SaveFlow(ctx, 0, fl); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	in(t, e, "p1", "919800000040", "photos please", now)
	in(t, e, "p2", "919800000040", "Ganesh & Laxmi", now)
	if len(h.media) != 1 || h.media[0] != "https://img.example.com/1a.jpg,https://img.example.com/1b.jpg" {
		t.Fatalf("page 1: %v", h.media)
	}
	if !strings.Contains(h.lastText("919800000040"), "1. More images\n2. Ready stock\n3. Stop") {
		t.Errorf("menu without buttons: %q", h.lastText("919800000040"))
	}
	in(t, e, "p3", "919800000040", "1", now)
	if len(h.media) != 2 || !strings.Contains(h.media[1], "2a.jpg") {
		t.Fatalf("page 2: %v", h.media)
	}
	if got := in(t, e, "p4", "919800000040", "More images", now); got != "done" || h.lastText("919800000040") != "No more pictures." {
		t.Errorf("no more: %s %q", got, h.lastText("919800000040"))
	}
	// A wrong secret: the error edge.
	e.SetAPISecret(ctx, "shop_key", "wrong")
	in(t, e, "p5", "919800000041", "PHOTOS", now)
	in(t, e, "p6", "919800000041", "Kada", now)
	if h.lastText("919800000041") != "Sorry, try later." {
		t.Errorf("api error: %q", h.lastText("919800000041"))
	}
	// A host off the allowed list is never called.
	bad := fl
	bad.TriggerCode = "OTHER"
	bad.Graph.Nodes = append([]Node(nil), fl.Graph.Nodes...)
	bad.Graph.Nodes[2].API = &API{Method: "GET", URL: "https://example.org/x"}
	if _, err := e.SaveFlow(ctx, 0, bad); err != nil {
		t.Fatal(err)
	}
	in(t, e, "p7", "919800000042", "OTHER", now)
	in(t, e, "p8", "919800000042", "Kada", now)
	if h.lastText("919800000042") != "Sorry, try later." {
		t.Errorf("host not allowed: %q", h.lastText("919800000042"))
	}
}

func TestGraphChecks(t *testing.T) {
	cat := newFakeHost().Catalog()
	good := exhibitionFlow().Graph
	if err := good.Check(cat, nil); err != nil {
		t.Fatalf("good flow: %v", err)
	}
	cases := map[string]func(g *Graph){
		"unknown start":    func(g *Graph) { g.Start = "nope" },
		"unreachable":      func(g *Graph) { g.Nodes = append(g.Nodes, Node{ID: "lost", Type: NodeEnd}) },
		"bad pattern":      func(g *Graph) { g.Nodes[2].Validate = &Validate{Pattern: "("} },
		"unknown check":    func(g *Graph) { g.Nodes[1].Call = "no_such" },
		"unknown field":    func(g *Graph) { g.Nodes[2].SaveTo = "email" },
		"bad edge outcome": func(g *Graph) { g.Edges[1].When = "maybe" },
		"two default":      func(g *Graph) { g.Edges = append(g.Edges, Edge{From: "name", To: "end"}) },
		"end leads on":     func(g *Graph) { g.Edges = append(g.Edges, Edge{From: "end", To: "name", When: "x"}) },
		"bad text tag":     func(g *Graph) { g.Nodes[5].Text = "Hi {bad}" },
		"idle no nudge":    func(g *Graph) { g.Settings.IdleSeconds = 600 },
		"test number":      func(g *Graph) { g.Settings.TestNumbers = []string{"12"} },
	}
	for name, change := range cases {
		g := exhibitionFlow().Graph
		g.Nodes = append([]Node(nil), g.Nodes...)
		g.Edges = append([]Edge(nil), g.Edges...)
		change(&g)
		if err := g.Check(cat, newFakeHost().CheckText); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestWebhookSecret(t *testing.T) {
	e, _ := newEngine(t)
	ctx := context.Background()
	if err := e.CheckSecret(ctx, "x"); err != ErrOff {
		t.Errorf("no secret: %v", err)
	}
	sec := "a-long-test-secret-1234"
	if _, err := e.UpdateSettings(ctx, SettingsInput{Secret: &sec}); err != nil {
		t.Fatal(err)
	}
	if err := e.CheckSecret(ctx, "wrong"); err != ErrSecret {
		t.Errorf("wrong: %v", err)
	}
	if err := e.CheckSecret(ctx, sec); err != nil {
		t.Errorf("right: %v", err)
	}
	st, _ := e.GetSettings(ctx)
	if !st.SecretSet || st.SecretLast4 != "1234" {
		t.Errorf("settings: %+v", st)
	}
}
