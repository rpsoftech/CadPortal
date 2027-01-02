package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rpsoftech/cad-portal/backend/chatbot"
	"github.com/rpsoftech/cad-portal/backend/internal/db"
)

func botSays(t *testing.T, s *Service, id, from, text string) string {
	t.Helper()
	r, err := s.Bot.Incoming(context.Background(), chatbot.Message{MessageID: id, From: from, Name: "WA name", Text: text}, istAt("2026-12-27", "12:00"))
	if err != nil {
		t.Fatalf("%s: %v", id, err)
	}
	return r.Handled
}

// queuedTo counts the queued messages of a kind to a number.
func queuedTo(t *testing.T, s *Service, kind, num string) int {
	t.Helper()
	var n int
	if err := s.Pool.QueryRow(context.Background(), `SELECT count(*) FROM whatsapp_outbox WHERE kind = $1 AND $2 = ANY (to_numbers)`, kind, num).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A shop's other contact writes: the welcome goes to them and not to the owner, their name is saved on
// the contact, the owner's record stays as it was, and STOP is theirs alone.
func TestBotWithAShopsOtherContact(t *testing.T) {
	s, _, e := botService(t)
	ctx := context.Background()
	const owner, manager = "919876500010", "919876500011"
	c, err := s.Q.CreateCustomer(ctx, db.CreateCustomerParams{Name: "Ravi Mehta", ShopName: "Mehta Jewellers", CountryCode: "91", Mobile: owner[2:], Source: "staff"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddContacts(ctx, c.ID, []ContactInput{{Mobile: manager[2:]}}, false, 0); err != nil {
		t.Fatal(err)
	}
	if got := botSays(t, s, "k1", manager, "Hi "+ChatCode(e.ID)); got != "started" {
		t.Fatalf("start: %s", got)
	}
	if a, b := queuedTo(t, s, "greeting", manager), queuedTo(t, s, "greeting", owner); a != 1 || b != 0 {
		t.Errorf("welcomes: %d to the writer, %d to the owner", a, b)
	}
	botSays(t, s, "k2", manager, "Suresh")
	botSays(t, s, "k3", manager, "Another Shop") // the answer to the city: the shop is known and not asked
	c, _ = s.Q.GetCustomer(ctx, c.ID)
	k, _ := s.Q.GetContactByPhone(ctx, db.GetContactByPhoneParams{CountryCode: "91", Mobile: manager[2:]})
	if c.Name != "Ravi Mehta" || c.ShopName != "Mehta Jewellers" || c.City != "Another Shop" || k.Name != "Suresh" {
		t.Errorf("customer %q, %q, %q; contact %q", c.Name, c.ShopName, c.City, k.Name)
	}
	if err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		return BotHost{S: s}.SaveField(ctx, tx, chatbot.Conv{Number: manager}, "city", "Pune")
	}); err != nil {
		t.Fatal(err)
	}
	if c, _ = s.Q.GetCustomer(ctx, c.ID); c.City != "Another Shop" {
		t.Errorf("a contact changed the shop's city to %q", c.City)
	}
	// The owner has their own welcome.
	botSays(t, s, "k4", owner, "Hi "+ChatCode(e.ID))
	if n := queuedTo(t, s, "greeting", owner); n != 1 {
		t.Errorf("the owner's welcomes: %d", n)
	}

	botSays(t, s, "k5", manager, "STOP")
	out, err := s.Q.OptedOutNumbers(ctx, []string{owner, manager})
	if err != nil || len(out) != 1 || out[0] != manager {
		t.Errorf("opted out: %v %v", out, err)
	}
	botSays(t, s, "k6", manager, ChatCode(e.ID))
	if out, _ = s.Q.OptedOutNumbers(ctx, []string{owner, manager}); len(out) != 0 {
		t.Errorf("after the code: %v", out)
	}
	// The owner's STOP does not hold back what the bot says to the contact.
	drain(t, s)
	botSays(t, s, "k7", owner, "STOP")
	if err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		return BotHost{S: s}.Queue(ctx, tx, chatbot.Conv{Number: manager}, "Hello Suresh", "")
	}); err != nil {
		t.Fatal(err)
	}
	drain(t, s)
	var st string
	s.Pool.QueryRow(ctx, `SELECT status FROM whatsapp_outbox WHERE body = 'Hello Suresh'`).Scan(&st)
	if st != "sent" {
		t.Errorf("to the contact after the owner's STOP: %s", st)
	}
}

// A visitor whose country code the portal does not list is answered; one staff saved with that code is known.
func TestBotAnswersAnUnlistedCountryCode(t *testing.T) {
	s, wa, e := botService(t)
	ctx := context.Background()
	const num = "4915112345678"
	if got := botSays(t, s, "f1", num, "Hi "+ChatCode(e.ID)); got != "started" {
		t.Fatalf("start: %s", got)
	}
	for i, text := range []string{"Hans", "Hans Schmuck", "Berlin"} {
		botSays(t, s, fmt.Sprint("f2", i), num, text)
	}
	drain(t, s)
	if sent := strings.Join(wa.sent, "\n"); !strings.Contains(sent, "May we have your name") || !strings.Contains(sent, "Thank you! We will keep you posted") {
		t.Errorf("sent:\n%s", sent)
	}
	c, err := s.Q.CreateCustomer(ctx, db.CreateCustomerParams{Name: "Greta", CountryCode: "49", Mobile: "15199999999", Source: "staff"})
	if err != nil {
		t.Fatal(err)
	}
	botSays(t, s, "f3", "4915199999999", "Hi "+ChatCode(e.ID))
	vs, _ := s.ListExhibitionVisitors(ctx, e.ID)
	if len(vs) != 1 || queuedTo(t, s, "greeting", "4915199999999") != 1 {
		t.Errorf("saved with the code 49 (customer %d): visitors %+v", c.ID, vs)
	}
}

// STOP from a number that is no saved customer stops what was already queued to it.
func TestBotStopHoldsBackQueuedMessages(t *testing.T) {
	s, wa, _ := botService(t)
	ctx := context.Background()
	const num = "919876500020"
	if err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		h := BotHost{S: s}
		if err := h.Queue(ctx, tx, chatbot.Conv{Number: num}, "First", ""); err != nil {
			return err
		}
		return h.QueueMedia(ctx, tx, chatbot.Conv{Number: num}, []string{"https://img/1.jpg", "https://img/2.jpg"}, "", "")
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SendNextQueued(ctx); err != nil {
		t.Fatal(err)
	}
	botSays(t, s, "q1", num, "STOP")
	drain(t, s)
	var skipped int
	s.Pool.QueryRow(ctx, `SELECT count(*) FROM whatsapp_outbox WHERE status = 'skipped'`).Scan(&skipped)
	if len(wa.sent) != 1 || len(wa.urls) != 0 || skipped != 2 {
		t.Errorf("after STOP: texts %v, pictures %v, skipped %d", wa.sent, wa.urls, skipped)
	}
}

// Each picture is a send of its own; other visitors' texts go in between, the same visitor's text after.
func TestBotPicturesGoOneAtATime(t *testing.T) {
	s, wa, _ := botService(t)
	ctx := context.Background()
	const a, b = "919876500030", "919876500031"
	if err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		h := BotHost{S: s}
		if err := h.QueueMedia(ctx, tx, chatbot.Conv{Number: a}, []string{"https://img/1.jpg", "https://img/2.jpg"}, "Look", ""); err != nil {
			return err
		}
		if err := h.Queue(ctx, tx, chatbot.Conv{Number: a}, "More?", ""); err != nil {
			return err
		}
		return h.Queue(ctx, tx, chatbot.Conv{Number: b}, "Your name?", "")
	}); err != nil {
		t.Fatal(err)
	}
	var steps []string
	for range 4 {
		if sent, err := s.SendNextQueued(ctx); err != nil || !sent {
			t.Fatal(sent, err)
		}
		steps = append(steps, fmt.Sprintf("%d texts %d pictures", len(wa.sent), len(wa.urls)))
	}
	if got := strings.Join(steps, ", "); got != "1 texts 0 pictures, 1 texts 1 pictures, 1 texts 2 pictures, 2 texts 2 pictures" {
		t.Errorf("order: %s", got)
	}
	if !strings.Contains(wa.sent[0], "Your name?") || !strings.Contains(wa.sent[1], "More?") {
		t.Errorf("texts: %v", wa.sent)
	}
}

// A code or an order slip the WhatsApp server reports back is the portal's own, by its id or its text.
func TestBotKnowsThePortalsDirectSends(t *testing.T) {
	s, wa, e := botService(t)
	ctx := context.Background()
	const num = "919876500040"
	botSays(t, s, "d1", num, "Hi "+ChatCode(e.ID))
	if _, err := s.SendOTP(ctx, OTPPurposeStaff, 0, "", OTPInput{Mobile: num[2:]}, "", 0); err != nil {
		t.Fatal(err)
	}
	var id string
	if err := s.Pool.QueryRow(ctx, `SELECT wa_message_id FROM whatsapp_messages WHERE kind = 'otp'`).Scan(&id); err != nil || id == "" {
		t.Fatalf("the code's id: %q %v", id, err)
	}
	code := OTPMessage(lastCode(t, &wa.fakeWA), "")
	if _, err := s.Pool.Exec(ctx, `INSERT INTO whatsapp_messages (kind, to_number, body, status) VALUES ('order', $1, 'Your order ORD-1', 'sent')`, num); err != nil {
		t.Fatal(err)
	}
	for _, m := range []chatbot.Message{{MessageID: id, Text: "x"}, {MessageID: "e1", Text: code}, {MessageID: "e2", Text: "Your order ORD-1"}} {
		m.To = num
		if r, err := s.Bot.Outgoing(ctx, m, time.Now()); err != nil || r.Handled != "own" {
			t.Errorf("%s %q: %+v %v", m.MessageID, m.Text, r, err)
		}
	}
}

func TestChatFlowNameFits(t *testing.T) {
	if got := chatFlowName("GGJS"); got != "GGJS chat" {
		t.Error(got)
	}
	s, _, _ := botService(t)
	ctx := context.Background()
	e, err := s.CreateExhibition(ctx, ExhibitionInput{Name: strings.Repeat("प", 118), StartsOn: "2026-12-26", EndsOn: "2026-12-28"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if chat, err := s.MakeExhibitionFlow(ctx, e.ID); err != nil || chat.FlowID == 0 {
		t.Errorf("a long name: %+v %v", chat, err)
	}
}

// What counts as the portal's own copy: a text it queued or sent, not one that failed (staff may type it
// again by hand), and a picture without a caption only while one is still going out.
func TestOwnCopyOfAPortalMessage(t *testing.T) {
	s, _, _ := botService(t)
	ctx := context.Background()
	const num = "919876500020"
	own := func(text string) bool {
		t.Helper()
		out, err := s.Q.PortalOwnMessage(ctx, db.PortalOwnMessageParams{WaMessageID: "X", Number: num, Body: text})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	queue := func(status, body string, media []string) {
		t.Helper()
		if _, err := s.Pool.Exec(ctx, `DELETE FROM whatsapp_outbox`); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Pool.Exec(ctx, `INSERT INTO whatsapp_outbox (kind, to_numbers, body, media_urls, status) VALUES ('chat', ARRAY[$1], $2, $3, $4)`,
			num, body, media, status); err != nil {
			t.Fatal(err)
		}
	}
	pic := []string{"https://img.example.com/a.jpg"}
	for _, c := range []struct {
		status, body string
		media        []string
		typed        string
		want         bool
	}{
		{"queued", "Hello", []string{}, "Hello", true}, {"sent", "Hello", []string{}, " Hello ", true},
		{"failed", "Hello", []string{}, "Hello", false}, {"skipped", "Hello", []string{}, "Hello", false},
		{"queued", "", pic, "", true}, {"sent", "", pic, "", false}, {"failed", "", pic, "", false},
		{"queued", "Hello", []string{}, "", false},
	} {
		queue(c.status, c.body, c.media)
		if got := own(c.typed); got != c.want {
			t.Errorf("%s %q with %d pictures, typed %q: own %v", c.status, c.body, len(c.media), c.typed, got)
		}
	}
}

// With the chat bot module off no flow is made, as its own screens refuse one too.
func TestNoExhibitionFlowWithTheModuleOff(t *testing.T) {
	s, _, e := botService(t)
	ctx := context.Background()
	if _, err := s.UpdateSettings(ctx, SettingsInput{Modules: map[string]bool{ModuleChatbot: false}}, 0); err != nil {
		t.Fatal(err)
	}
	e2, err := s.CreateExhibition(ctx, ExhibitionInput{Name: "Second", StartsOn: "2026-12-26", EndsOn: "2026-12-28"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{e.ID, e2.ID} {
		if _, err := s.MakeExhibitionFlow(ctx, id); !errors.Is(err, ErrInvalid) {
			t.Errorf("exhibition %d: %v", id, err)
		}
	}
	if chat, err := s.GetExhibitionChat(ctx, e2.ID); err != nil || chat.FlowID != 0 || chat.BotOn {
		t.Errorf("made anyway: %+v %v", chat, err)
	}
}

// A message to several numbers keeps its place behind one of them's earlier picture.
func TestQueueKeepsOrderAcrossSharedNumbers(t *testing.T) {
	s, wa, _ := botService(t)
	ctx := context.Background()
	if _, err := s.Q.QueueBotMessage(ctx, db.QueueBotMessageParams{ToNumber: "919876500031", Body: "first",
		MediaUrls: []string{"https://img.example.com/a.jpg"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Q.QueueWhatsapp(ctx, db.QueueWhatsappParams{Kind: "greeting", ToNumbers: []string{"919876500031", "919876500032"}, Body: "second"}); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.SendNextQueued(ctx); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if len(wa.urls) != 1 {
		t.Error("the later text went before the picture")
	}
}

// An order slip goes at once and is only in the log: it counts as an answer to the person, a code does not.
// A code's own copy is known by its masked text, whatever other digits stand before it.
func TestPortalMessagesKnownFromTheLog(t *testing.T) {
	s, _, _ := botService(t)
	ctx := context.Background()
	const num = "919876500040"
	since := time.Now().Add(-time.Minute)
	log := func(kind, body string) {
		t.Helper()
		if _, err := s.Pool.Exec(ctx, `INSERT INTO whatsapp_messages (kind, to_number, body, status) VALUES ($1, $2, $3, 'sent')`, kind, num, body); err != nil {
			t.Fatal(err)
		}
	}
	check := func(what string, want bool, ask func(pgx.Tx) (bool, error)) {
		t.Helper()
		if err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
			got, err := ask(tx)
			if got != want {
				t.Errorf("%s: %v", what, got)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	answered := func(tx pgx.Tx) (bool, error) { return BotHost{S: s}.AnsweredSince(ctx, tx, num, since) }
	own := func(text string) func(pgx.Tx) (bool, error) {
		return func(tx pgx.Tx) (bool, error) { return BotHost{S: s}.IsOwnMessage(ctx, tx, num, "x", text) }
	}
	log("otp", "100% sure? Call 9876543210. Code: ••••••")
	check("a code as an answer", false, answered)
	check("the code's copy", true, own("100% sure? Call 9876543210. Code: 123456"))
	check("another text", false, own("100 is sure? Call 9876543210. Code: 123456"))
	log("order", "Your order")
	check("an order slip as an answer", true, answered)
}
