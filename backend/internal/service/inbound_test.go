package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/rpsoftech/cad-portal/backend/internal/db"
	"github.com/rpsoftech/cad-portal/backend/internal/whatsapp"
)

// inboundSetup makes an exhibition on Dec 26 to 28 with its chat on, a fake WhatsApp sender and a secret.
func inboundSetup(t *testing.T) (*Service, ExhibitionView) {
	t.Helper()
	s := newTestService(t)
	ctx := context.Background()
	s.SettingsKey = []byte("test-jwt-secret-0123456789abcdef")
	s.WhatsApp = &fakeWA{}
	sec := "a-long-test-secret-1234"
	if _, err := s.UpdateSettings(ctx, SettingsInput{InboundSecret: &sec}, 0); err != nil {
		t.Fatal(err)
	}
	e, err := s.CreateExhibition(ctx, ExhibitionInput{Name: "GGJS Surat", StartsOn: "2026-12-26", EndsOn: "2026-12-28"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	setChat(t, s, e.ID, true, 0, nil)
	return s, e
}

func setChat(t *testing.T, s *Service, id int64, on bool, extra int32, w *ChatWording) {
	t.Helper()
	ctx := context.Background()
	m, err := s.GetExhibitionMessages(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateExhibitionMessages(ctx, id, ExhibitionMessagesInput{
		OTPTemplate: m.OTPTemplate, WelcomeTemplate: m.WelcomeTemplate, ContactName: m.ContactName, ContactNumbers: m.ContactNumbers,
		ChatOn: &on, ChatExtraDays: &extra, Chat: w,
	}); err != nil {
		t.Fatal(err)
	}
}

// ist is a wall-clock time in India, where the stall's days are counted.
func ist(day, clock string) time.Time {
	loc, _ := time.LoadLocation("Asia/Kolkata")
	t, err := time.ParseInLocation("2006-01-02 15:04", day+" "+clock, loc)
	if err != nil {
		panic(err)
	}
	return t
}

func outboxKinds(t *testing.T, s *Service, customerID int64) []string {
	t.Helper()
	rows, err := s.Q.ListCustomerOutbox(context.Background(), pgtype.Int8{Int64: customerID, Valid: true})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for i := len(rows) - 1; i >= 0; i-- {
		out = append(out, rows[i].Kind+":"+rows[i].Body)
	}
	return out
}

func handle(t *testing.T, s *Service, id, from, name, text string, now time.Time) string {
	t.Helper()
	r, err := s.HandleInbound(context.Background(), InboundMessage{MessageID: id, From: from, Name: name, Text: text}, now)
	if err != nil {
		t.Fatalf("%s: %v", id, err)
	}
	return r.Handled
}

// A new visitor scans the chat QR: welcomed, counted as a visitor, then asked name, shop and city one at
// a time; each answer saves into the customer.
func TestInboundChatNewVisitor(t *testing.T) {
	s, e := inboundSetup(t)
	ctx := context.Background()
	now := ist("2026-12-26", "11:00")
	if got := handle(t, s, "m1", "919876500001@s.whatsapp.net", "", "Hi, I visited GGJS Surat ("+ChatCode(e.ID)+")", now); got != "started" {
		t.Fatalf("first message: %s", got)
	}
	if got := handle(t, s, "m1", "919876500001", "", "Hi "+ChatCode(e.ID), now); got != "duplicate" {
		t.Errorf("same message id again: %s", got)
	}
	c, err := s.Q.GetCustomerByPhone(ctx, db.GetCustomerByPhoneParams{CountryCode: "91", Mobile: "9876500001"})
	if err != nil || c.Name != inboundVisitorTag || c.Source != "whatsapp" || !c.WhatsappConsent || !c.WhatsappVerifiedAt.Valid {
		t.Fatalf("customer: %+v %v", c, err)
	}
	vs, _ := s.ListExhibitionVisitors(ctx, e.ID)
	if len(vs) != 1 || !vs[0].DetailsMissing {
		t.Errorf("visitor list: %+v", vs)
	}
	for i, ans := range []string{"  Ravi   Mehta ", "Mehta Jewellers", "surat"} {
		want := "answer"
		if i == 2 {
			want = "done"
		}
		if got := handle(t, s, "a"+ans, "919876500001", "", ans, now.Add(time.Duration(i+1)*time.Minute)); got != want {
			t.Fatalf("answer %d: %s, want %s", i, got, want)
		}
	}
	c, _ = s.Q.GetCustomer(ctx, c.ID)
	if c.Name != "Ravi Mehta" || c.ShopName != "Mehta Jewellers" || c.City != "surat" {
		t.Errorf("saved answers: %q %q %q", c.Name, c.ShopName, c.City)
	}
	kinds := outboxKinds(t, s, c.ID)
	if len(kinds) < 5 || !strings.HasPrefix(kinds[0], "greeting:") || !strings.Contains(kinds[len(kinds)-1], "Reply STOP") {
		t.Errorf("messages queued: %q", kinds)
	}
	vs, _ = s.ListExhibitionVisitors(ctx, e.ID)
	if vs[0].DetailsMissing {
		t.Error("details still marked missing after the chat")
	}
	if got := handle(t, s, "after", "919876500001", "", "thanks", now.Add(time.Hour)); got == "answer" || got == "done" {
		t.Errorf("a message after the chat ended must not be taken as an answer: %s", got)
	}
}

// A saved customer gets the welcome only, counted as today's visitor; nothing is asked. A half-saved one
// is asked only what is missing, in the exhibition's own order.
func TestInboundChatKnownCustomer(t *testing.T) {
	s, e := inboundSetup(t)
	ctx := context.Background()
	now := ist("2026-12-27", "10:00")
	full, err := s.AddCustomer(ctx, 0, CustomerInput{Name: "Shah Gold", Mobile: "9876500002", City: "Rajkot", ShopName: "Shah"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := handle(t, s, "k1", "919876500002", "Shah", "hi "+strings.ToLower(ChatCode(e.ID)), now); got != "welcomed" {
		t.Fatalf("known customer: %s", got)
	}
	if got := handle(t, s, "k2", "919876500002", "Shah", "Hi "+ChatCode(e.ID), now); got != "already_welcomed" {
		t.Errorf("second scan: %s", got)
	}
	if k := outboxKinds(t, s, full.ID); len(k) == 0 || !strings.HasPrefix(k[0], "greeting:") {
		t.Errorf("welcome: %q", k)
	}

	setChat(t, s, e.ID, true, 0, &ChatWording{Questions: []ChatQuestion{
		{Field: "city", Text: "Your city?"}, {Field: "shop", Text: "Your shop?"}, {Field: "name", Text: "Your name?"},
	}, Done: "Thanks {customer_name}"})
	half, err := s.AddCustomer(ctx, 0, CustomerInput{Name: "Patel", Mobile: "9876500003"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	handle(t, s, "h1", "919876500003", "", "Hi "+ChatCode(e.ID), now)
	handle(t, s, "h2", "919876500003", "", "Vadodara", now)
	if got := handle(t, s, "h3", "919876500003", "", "Patel Ornaments", now); got != "done" {
		t.Fatalf("last missing answer: %s", got)
	}
	k := outboxKinds(t, s, half.ID)
	joined := strings.Join(k, "|")
	if strings.Contains(joined, "Your name?") || !strings.Contains(joined, "chat:Your city?") || !strings.HasSuffix(joined, "chat:Thanks Patel") {
		t.Errorf("asked: %q", k)
	}
}

// The chat answers only messages with an exhibition's code, only while it is on, and only from 00:00 on
// its first day to 23:59 on its last day (India time) plus its extra days.
func TestInboundChatWindow(t *testing.T) {
	s, e := inboundSetup(t)
	code := ChatCode(e.ID)
	cases := []struct {
		at   time.Time
		want string
	}{
		{ist("2026-12-25", "23:59"), "ignored"},
		{ist("2026-12-26", "00:00"), "started"},
		{ist("2026-12-28", "23:59"), "started"},
		{ist("2026-12-29", "00:01"), "ignored"},
	}
	for i, c := range cases {
		from := fmt.Sprintf("91987651001%d", i)
		if got := handle(t, s, "w"+from, from, "", "Hi "+code, c.at); got != c.want {
			t.Errorf("%s: %s, want %s", c.at, got, c.want)
		}
	}
	if got := handle(t, s, "nocode", "919876510099", "", "Hi, I visited GGJS Surat", ist("2026-12-27", "12:00")); got != "ignored" {
		t.Errorf("no code, name only: %s", got)
	}
	if got := handle(t, s, "other", "919876510098", "", "Hi EXH999999", ist("2026-12-27", "12:00")); got != "ignored" {
		t.Errorf("unknown code: %s", got)
	}

	setChat(t, s, e.ID, true, 2, nil)
	if got := handle(t, s, "late", "919876510097", "", "Hi "+code, ist("2026-12-30", "20:00")); got != "started" {
		t.Errorf("within the extra days: %s", got)
	}
	setChat(t, s, e.ID, false, 2, nil)
	if got := handle(t, s, "off", "919876510096", "", "Hi "+code, ist("2026-12-27", "12:00")); got != "ignored" {
		t.Errorf("chat switched off: %s", got)
	}
	if got := handle(t, s, "offans", "919876510097", "", "Ravi", ist("2026-12-27", "12:05")); got == "answer" {
		t.Error("an open chat must stop answering once switched off")
	}
}

// STOP opts the number out and sends nothing more; a group's message is left alone.
func TestInboundStopAndGroups(t *testing.T) {
	s, e := inboundSetup(t)
	ctx := context.Background()
	now := ist("2026-12-27", "10:00")
	handle(t, s, "s1", "919876520001", "", "Hi "+ChatCode(e.ID), now)
	if got := handle(t, s, "s2", "919876520001", "", " stop. ", now); got != "opted_out" {
		t.Fatalf("STOP: %s", got)
	}
	c, _ := s.Q.GetCustomerByPhone(ctx, db.GetCustomerByPhoneParams{CountryCode: "91", Mobile: "9876520001"})
	if !c.WhatsappOptOut {
		t.Error("not opted out")
	}
	before := len(outboxKinds(t, s, c.ID))
	handle(t, s, "s3", "919876520001", "", "Ravi", now)
	if after := len(outboxKinds(t, s, c.ID)); after != before {
		t.Errorf("messages after STOP: %d, want %d", after, before)
	}
	if got := handle(t, s, "g1", "120363012345678901@g.us", "", "Hi "+ChatCode(e.ID), now); got != "ignored" {
		t.Errorf("group: %s", got)
	}
	if _, err := s.HandleInbound(ctx, InboundMessage{MessageID: "bad", From: "12", Text: "hi"}, now); !errors.Is(err, ErrInvalid) {
		t.Errorf("short number: %v", err)
	}
	if _, err := s.HandleInbound(ctx, InboundMessage{MessageID: "", From: "919876520002"}, now); !errors.Is(err, ErrInvalid) {
		t.Errorf("no message id: %v", err)
	}
}

// Outside the chat, a message nobody answers within the wait gets one auto-reply; an answer by hand, or
// the switch off, means none; at most one a day per number.
func TestInboundAutoReply(t *testing.T) {
	s, _ := inboundSetup(t)
	ctx := context.Background()
	on, wait, text := true, 60, "Namaste {customer_name}, we will call you back."
	if _, err := s.UpdateSettings(ctx, SettingsInput{AutoReplyOn: &on, AutoReplyWaitSeconds: &wait, AutoReplyTemplate: &text}, 0); err != nil {
		t.Fatal(err)
	}
	known, err := s.AddCustomer(ctx, 0, CustomerInput{Name: "Desai", Mobile: "9876530001"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if got := handle(t, s, "r1", "919876530001", "", "Do you have the Ganesh idol?", now); got != "auto_reply" {
		t.Fatalf("plain message: %s", got)
	}
	handle(t, s, "r2", "919876530001", "", "Price?", now.Add(10*time.Second)) // waits with the first
	if n, _ := s.QueueDueAutoReplies(ctx, now.Add(30*time.Second)); n != 0 {
		t.Errorf("before the wait: %d queued", n)
	}
	time.Sleep(10 * time.Millisecond)
	// The wait has not passed in the database's clock: push the due time back as if a minute went by.
	if _, err := s.Pool.Exec(ctx, `UPDATE whatsapp_autoreply SET due_at = now() - interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	if n, err := s.QueueDueAutoReplies(ctx, now.Add(61*time.Second)); err != nil || n != 1 {
		t.Fatalf("after the wait: %d %v", n, err)
	}
	if k := outboxKinds(t, s, known.ID); len(k) != 1 || k[0] != "auto_reply:Namaste Desai, we will call you back." {
		t.Errorf("auto-reply: %q", k)
	}
	// Same day again: no second auto-reply.
	handle(t, s, "r3", "919876530001", "", "Hello?", now.Add(2*time.Minute))
	s.Pool.Exec(ctx, `UPDATE whatsapp_autoreply SET due_at = now() - interval '1 second'`)
	if n, _ := s.QueueDueAutoReplies(ctx, now.Add(4*time.Minute)); n != 0 {
		t.Errorf("second auto-reply the same day: %d", n)
	}

	// Someone at the stall answers by hand before the wait ends: nothing goes.
	handle(t, s, "u1", "919876530002", "", "hello", now)
	if r, err := s.HandleInbound(ctx, InboundMessage{MessageID: "o1", Direction: "outgoing", To: "919876530002", Text: "Yes, tell me"}, now.Add(20*time.Second)); err != nil || r.Handled != "outgoing" {
		t.Fatalf("outgoing: %+v %v", r, err)
	}
	s.Pool.Exec(ctx, `UPDATE whatsapp_autoreply SET due_at = now() - interval '1 second'`)
	if n, _ := s.QueueDueAutoReplies(ctx, now.Add(2*time.Minute)); n != 0 {
		t.Errorf("answered by hand, still auto-replied: %d", n)
	}
	if _, err := s.HandleInbound(ctx, InboundMessage{MessageID: "o2", Direction: "sideways", To: "919876530002"}, now); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad direction: %v", err)
	}

	// Switched off: nothing is planned.
	off := false
	s.UpdateSettings(ctx, SettingsInput{AutoReplyOn: &off}, 0)
	if got := handle(t, s, "x1", "919876530003", "", "hi", now); got != "ignored" {
		t.Errorf("off: %s", got)
	}
	bad := 5
	if _, err := s.UpdateSettings(ctx, SettingsInput{AutoReplyWaitSeconds: &bad}, 0); !errors.Is(err, ErrInvalid) {
		t.Errorf("a 5 second wait: %v", err)
	}
	if v, _ := s.GetSettings(ctx); v.AutoReplyWaitSeconds != 60 {
		t.Errorf("wait: %d", v.AutoReplyWaitSeconds)
	}
}

// The question list: each detail once, known details only, wording required.
func TestChatWordingChecks(t *testing.T) {
	for name, w := range map[string]ChatWording{
		"twice":   {Questions: []ChatQuestion{{Field: "name", Text: "a"}, {Field: "Name", Text: "b"}}},
		"unknown": {Questions: []ChatQuestion{{Field: "email", Text: "a"}}},
		"empty":   {Questions: []ChatQuestion{{Field: "city", Text: "  "}}},
	} {
		if _, err := checkChatWording(w); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	w, err := checkChatWording(ChatWording{Questions: []ChatQuestion{{Field: " CITY ", Text: "Which city?"}}})
	if err != nil || w.Questions[0].Field != "city" {
		t.Errorf("clean: %+v %v", w, err)
	}
}

// The secret: off when none is set, wrong one refused.
func TestInboundSecret(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	if err := s.CheckInboundSecret(ctx, "x"); !errors.Is(err, ErrInboundOff) {
		t.Errorf("no secret: %v", err)
	}
	s.SettingsKey = []byte("test-jwt-secret-0123456789abcdef")
	sec := "a-long-test-secret-1234"
	if _, err := s.UpdateSettings(ctx, SettingsInput{InboundSecret: &sec}, 0); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckInboundSecret(ctx, "wrong"); !errors.Is(err, ErrInboundSecret) {
		t.Errorf("wrong: %v", err)
	}
	if err := s.CheckInboundSecret(ctx, sec); err != nil {
		t.Errorf("right: %v", err)
	}
	if v, _ := s.GetSettings(ctx); !v.InboundSecretSet {
		t.Error("secret not shown as set")
	}
}

// idWA is the fake sender whose answer gives each message an id, as the WhatsApp server's will.
type idWA struct {
	fakeWA
	n int
}

func (f *idWA) ids(to []string) whatsapp.IDs {
	out := whatsapp.IDs{}
	for _, n := range to {
		f.n++
		out[whatsapp.Digits(n)] = fmt.Sprintf("WAID-%d", f.n)
	}
	return out
}

func (f *idWA) SendTextIDs(ctx context.Context, to []string, msg string) (whatsapp.Results, whatsapp.IDs, error) {
	r, err := f.SendText(ctx, to, msg)
	return r, f.ids(to), err
}

func (f *idWA) SendDocumentIDs(ctx context.Context, to []string, name string, data []byte, caption string) (whatsapp.Results, whatsapp.IDs, error) {
	r, err := f.SendDocument(ctx, to, name, data, caption)
	return r, f.ids(to), err
}

func drainQueue(t *testing.T, s *Service) {
	t.Helper()
	for i := 0; i < 50; i++ {
		sent, err := s.SendNextQueued(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if !sent {
			return
		}
	}
}

// lastChatID is the id the fake gave the newest chat question sent to a number.
func lastChatID(t *testing.T, s *Service, number string) string {
	t.Helper()
	var id string
	if err := s.Pool.QueryRow(context.Background(), `SELECT wa_message_id FROM whatsapp_messages WHERE to_number = $1 AND kind = 'chat'
		ORDER BY id DESC LIMIT 1`, number).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// A visitor who read the chat's question and did not answer gets one follow-up after the wait; a status
// never goes back; a visitor who answers gets none.
func TestStatusAndFollowUp(t *testing.T) {
	s, e := inboundSetup(t)
	ctx := context.Background()
	wa := &idWA{}
	s.WhatsApp = wa
	m, _ := s.GetExhibitionMessages(ctx, e.ID)
	fu := FollowUp{On: true, Trigger: "read", WaitMinutes: 20, Template: "Hello {customer_name}, any reply?"}
	if _, err := s.UpdateExhibitionMessages(ctx, e.ID, ExhibitionMessagesInput{OTPTemplate: m.OTPTemplate, WelcomeTemplate: m.WelcomeTemplate,
		ContactName: m.ContactName, ContactNumbers: m.ContactNumbers, FollowUp: &fu}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	// The chat must be open today for a follow-up: move the exhibition onto today.
	today := s.ExhibitionDay(now)
	if _, err := s.Pool.Exec(ctx, `UPDATE exhibitions SET starts_on = $1, ends_on = $1 WHERE id = $2`, today, e.ID); err != nil {
		t.Fatal(err)
	}
	handle(t, s, "f1", "919876540001", "", "Hi "+ChatCode(e.ID), now)
	drainQueue(t, s)
	qid := lastChatID(t, s, "919876540001")
	if qid == "" {
		t.Fatal("the question was logged without its message id")
	}
	status := func(id, st string) string {
		t.Helper()
		// Statuses come after the messages they are about: the real clock, as the database's.
		r, err := s.HandleStatus(ctx, StatusUpdate{MessageID: id, Status: st}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return r.Handled
	}
	if got := status(qid, "delivered"); got != "updated" {
		t.Errorf("delivered with the read trigger: %s", got)
	}
	if got := status(qid, "read"); got != "follow_up" {
		t.Fatalf("read: %s", got)
	}
	status(qid, "delivered") // late, must not go back
	var delivery string
	s.Pool.QueryRow(ctx, `SELECT delivery FROM whatsapp_messages WHERE wa_message_id = $1`, qid).Scan(&delivery)
	if delivery != "read" {
		t.Errorf("delivery went back to %q", delivery)
	}
	if got := status("WAID-none", "read"); got != "unknown" {
		t.Errorf("unknown id: %s", got)
	}
	if n, _ := s.QueueDueFollowUps(ctx, now); n != 0 {
		t.Errorf("before the wait: %d", n)
	}
	s.Pool.Exec(ctx, `UPDATE whatsapp_followups SET due_at = now() - interval '1 second'`)
	if n, err := s.QueueDueFollowUps(ctx, now.Add(21*time.Minute)); err != nil || n != 1 {
		t.Fatalf("after the wait: %d %v", n, err)
	}
	c, _ := s.Q.GetCustomerByPhone(ctx, db.GetCustomerByPhoneParams{CountryCode: "91", Mobile: "9876540001"})
	if k := outboxKinds(t, s, c.ID); !strings.HasSuffix(strings.Join(k, "|"), "follow_up:Hello , any reply?") {
		t.Errorf("follow-up: %q", k)
	}
	// Once per chat: reading the question again plans nothing.
	if got := status(qid, "read"); got == "follow_up" {
		t.Error("a second follow-up was planned")
	}

	// Another visitor reads the question and then answers: no follow-up.
	handle(t, s, "f2", "919876540002", "", "Hi "+ChatCode(e.ID), now)
	drainQueue(t, s)
	status(lastChatID(t, s, "919876540002"), "read")
	handle(t, s, "f3", "919876540002", "", "Ravi", now.Add(time.Minute))
	s.Pool.Exec(ctx, `UPDATE whatsapp_followups SET due_at = now() - interval '1 second'`)
	if n, _ := s.QueueDueFollowUps(ctx, now.Add(30*time.Minute)); n != 0 {
		t.Errorf("answered, still followed up: %d", n)
	}
	if _, err := s.HandleStatus(ctx, StatusUpdate{MessageID: qid, Status: "lost"}, now); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad status: %v", err)
	}
	bad := FollowUp{On: true, WaitMinutes: 2}
	if _, err := s.UpdateExhibitionMessages(ctx, e.ID, ExhibitionMessagesInput{OTPTemplate: m.OTPTemplate, WelcomeTemplate: m.WelcomeTemplate,
		ContactName: m.ContactName, ContactNumbers: m.ContactNumbers, FollowUp: &bad}); !errors.Is(err, ErrInvalid) {
		t.Errorf("a 2 minute wait: %v", err)
	}
}
