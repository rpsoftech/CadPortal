package service

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/rpsoftech/cad-portal/backend/chatbot"
	"github.com/rpsoftech/cad-portal/backend/internal/db"
	"github.com/rpsoftech/cad-portal/backend/internal/whatsapp"
)

// idWA is a fake WhatsApp sender whose answer gives each message an id, as the real server's does.
type idWA struct {
	fakeWA
	n    int
	urls []string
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

func (f *idWA) SendMediaURLIDs(_ context.Context, to []string, u, caption string) (whatsapp.Results, whatsapp.IDs, error) {
	f.urls = append(f.urls, u+"|"+caption)
	r, err := f.results(to)
	return r, f.ids(to), err
}

func botService(t *testing.T) (*Service, *idWA, ExhibitionView) {
	t.Helper()
	s := newTestService(t)
	ctx := context.Background()
	wa := &idWA{}
	s.WhatsApp = wa
	s.Bot = &chatbot.Engine{Pool: s.Pool, Host: BotHost{S: s}, Key: []byte("test-key")}
	e, err := s.CreateExhibition(ctx, ExhibitionInput{Name: "GGJS Surat", StartsOn: "2026-12-26", EndsOn: "2026-12-28"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	chat, err := s.MakeExhibitionFlow(ctx, e.ID)
	if err != nil || chat.FlowID == 0 || chat.On || chat.Code != ChatCode(e.ID) {
		t.Fatalf("make flow: %+v %v", chat, err)
	}
	f, _ := s.Bot.GetFlow(ctx, chat.FlowID)
	in := chatbot.FlowInput{Key: f.Key, Name: f.Name, On: true, TriggerCode: f.TriggerCode, StartsOn: f.StartsOn, EndsOn: f.EndsOn, TZ: f.TZ, Graph: f.Graph}
	if _, err := s.Bot.SaveFlow(ctx, f.ID, in); err != nil {
		t.Fatal(err)
	}
	return s, wa, e
}

func drain(t *testing.T, s *Service) {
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

func istAt(day, clock string) time.Time {
	loc, _ := time.LoadLocation("Asia/Kolkata")
	t, _ := time.ParseInLocation("2006-01-02 15:04", day+" "+clock, loc)
	return t
}

// The standard exhibition chat through the portal: a new visitor is saved and counted, welcomed, and
// asked only for the missing details, which land on the customer.
func TestBotExhibitionChatThroughThePortal(t *testing.T) {
	s, wa, e := botService(t)
	ctx := context.Background()
	at := istAt("2026-12-26", "11:00")
	msg := func(id, text string) string {
		r, err := s.Bot.Incoming(ctx, chatbot.Message{MessageID: id, From: "919876500001", Name: "", Text: text}, at)
		if err != nil {
			t.Fatal(err)
		}
		return r.Handled
	}
	if got := msg("m1", ChatHello(db.Exhibition{ID: e.ID, Name: e.Name})); got != "started" {
		t.Fatalf("start: %s", got)
	}
	c, err := s.Q.GetCustomerByPhone(ctx, db.GetCustomerByPhoneParams{CountryCode: "91", Mobile: "9876500001"})
	if err != nil || c.Name != botVisitorName || c.Source != "whatsapp" || !c.WhatsappConsent || !c.WhatsappVerifiedAt.Valid {
		t.Fatalf("customer: %+v %v", c, err)
	}
	vs, _ := s.ListExhibitionVisitors(ctx, e.ID)
	if len(vs) != 1 || !vs[0].DetailsMissing {
		t.Errorf("visitors: %+v", vs)
	}
	msg("m2", "Ravi Mehta")
	msg("m3", "Mehta Jewellers")
	if got := msg("m4", "surat"); got != "done" {
		t.Fatalf("last answer: %s", got)
	}
	c, _ = s.Q.GetCustomer(ctx, c.ID)
	if c.Name != "Ravi Mehta" || c.ShopName != "Mehta Jewellers" || c.City != "surat" {
		t.Errorf("answers: %q %q %q", c.Name, c.ShopName, c.City)
	}
	drain(t, s)
	sent := strings.Join(wa.sent, "\n")
	for _, want := range []string{"May we have your name", "Thank you. What is the name of your shop", "Which city", "Reply STOP"} {
		if !strings.Contains(sent, want) {
			t.Errorf("not sent: %q in\n%s", want, sent)
		}
	}
	// The send gave each message an id; the bot knows its question by it.
	var ids int
	s.Pool.QueryRow(ctx, `SELECT count(*) FROM chatbot_messages WHERE wa_message_id <> ''`).Scan(&ids)
	if ids < 4 {
		t.Errorf("bot messages with an id: %d", ids)
	}
	// A copy of the portal's welcome reported as outgoing is the portal's own, not a person typing.
	var welcomeID, body string
	s.Pool.QueryRow(ctx, `SELECT wa_message_id, body FROM whatsapp_messages WHERE kind = 'greeting' LIMIT 1`).Scan(&welcomeID, &body)
	r, err := s.Bot.Outgoing(ctx, chatbot.Message{MessageID: welcomeID, To: "919876500001", Text: body}, at)
	if err != nil || r.Handled != "own" {
		t.Errorf("welcome echo: %+v %v", r, err)
	}
	// Moving the exhibition moves its chat.
	if _, err := s.UpdateExhibition(ctx, e.ID, ExhibitionInput{Name: e.Name, StartsOn: "2027-01-01", EndsOn: "2027-01-03"}); err != nil {
		t.Fatal(err)
	}
	f, _ := s.Bot.FlowByKey(ctx, ExhibitionFlowKey(e.ID))
	if f.StartsOn != "2027-01-01" || f.EndsOn != "2027-01-03" {
		t.Errorf("chat dates: %s to %s", f.StartsOn, f.EndsOn)
	}
}

// STOP marks the customer, and a hand-off leaves a remark for staff.
func TestBotStopAndHandoffReachThePortal(t *testing.T) {
	s, _, e := botService(t)
	ctx := context.Background()
	at := istAt("2026-12-27", "10:00")
	for i, text := range []string{"Hi " + ChatCode(e.ID), "please call me"} {
		if _, err := s.Bot.Incoming(ctx, chatbot.Message{MessageID: fmt.Sprint("h", i), From: "919876500002", Text: text}, at); err != nil {
			t.Fatal(err)
		}
	}
	c, _ := s.Q.GetCustomerByPhone(ctx, db.GetCustomerByPhoneParams{CountryCode: "91", Mobile: "9876500002"})
	rs, _ := s.Q.ListCustomerRemarks(ctx, c.ID)
	if len(rs) != 1 || !strings.Contains(rs[0].Body, "needs a person") {
		t.Errorf("remarks: %+v", rs)
	}
	if _, err := s.Bot.Incoming(ctx, chatbot.Message{MessageID: "s1", From: "919876500002", Text: "STOP"}, at); err != nil {
		t.Fatal(err)
	}
	c, _ = s.Q.GetCustomer(ctx, c.ID)
	if !c.WhatsappOptOut {
		t.Error("STOP did not mark the customer")
	}
	// The portal's own message to the number counts as an answer for the auto-reply.
	if _, err := s.Q.QueueWhatsapp(ctx, db.QueueWhatsappParams{CustomerID: pgtype.Int8{Int64: c.ID, Valid: true}, Kind: "greeting",
		ToNumbers: []string{"919876500002"}, Body: "hi"}); err != nil {
		t.Fatal(err)
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if got, err := (BotHost{S: s}).AnsweredSince(ctx, tx, "919876500002", time.Now().Add(-time.Minute)); err != nil || !got {
		t.Errorf("portal message as an answer: %v %v", got, err)
	}
}

// Pictures by address go through the queue, the caption with the first.
func TestBotPicturesThroughTheQueue(t *testing.T) {
	s, wa, _ := botService(t)
	ctx := context.Background()
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := (BotHost{S: s}).QueueMedia(ctx, tx, chatbot.Conv{Number: "919876500003"}, []string{"https://img/1.jpg", "https://img/2.jpg"}, "Ganesh designs", "cb:1"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	drain(t, s)
	if len(wa.urls) != 2 || wa.urls[0] != "https://img/1.jpg|Ganesh designs" || wa.urls[1] != "https://img/2.jpg|" {
		t.Errorf("pictures: %v", wa.urls)
	}
}
