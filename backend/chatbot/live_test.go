package chatbot

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// A chat is listed with its latest message and opened with every line in the order it was said: the
// visitor's, the bot's with how far each got, and what staff typed on the stall phone.
func TestLiveChat(t *testing.T) {
	e, h := newEngine(t)
	ctx := context.Background()
	fl := exhibitionFlow()
	fl.StartsOn, fl.EndsOn = "", ""
	if _, err := e.SaveFlow(ctx, 0, fl); err != nil {
		t.Fatal(err)
	}
	const num = "919800000050"
	now := time.Now()
	if _, err := e.Incoming(ctx, Message{MessageID: "l1", From: num, Name: "Ravi", Text: "Hi (EXH1)"}, now); err != nil {
		t.Fatal(err)
	}
	in(t, e, "l2", num, "", now) // a picture
	in(t, e, "l3", num, "Mehta Jewellers", now)
	ref := h.lastRef(num)
	if err := e.MessageDone(ctx, ref, true); err != nil {
		t.Fatal(err)
	}
	if err := e.MessageSent(ctx, ref, "WA-L"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Status(ctx, Status{MessageID: "WA-L", Status: "read"}, now); err != nil {
		t.Fatal(err)
	}
	// The server's copy of the bot's own message is not a second line; a typed one is.
	if r, _ := e.Outgoing(ctx, Message{MessageID: "WA-L", To: num, Text: h.lastText(num)}, now); r.Handled != "own" {
		t.Fatalf("own echo: %s", r.Handled)
	}
	e.Outgoing(ctx, Message{MessageID: "l4", To: num, Text: "This is the stall"}, now)
	e.Outgoing(ctx, Message{MessageID: "l5", To: num, Text: "One minute"}, now)

	list, err := e.ListConversations(ctx, 0, "paused")
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %+v %v", list, err)
	}
	c := list[0]
	if c.Name != "Ravi" || c.FlowName != "GGJS" || c.LastText != "One minute" {
		t.Errorf("row: %+v", c)
	}
	d, err := e.GetConversation(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, l := range d.Lines {
		got = append(got, l.From+":"+l.Text+":"+l.Delivery)
	}
	want := []string{"visitor:Hi (EXH1):", "bot:Your shop, Ravi?:", "visitor::", "visitor:Mehta Jewellers:", "bot:Your city?:read",
		"staff:This is the stall:", "staff:One minute:"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("lines:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if _, err := e.GetConversation(ctx, c.ID+99); !errors.Is(err, ErrNotFound) {
		t.Errorf("no such chat: %v", err)
	}
	// A send that failed says so.
	in(t, e, "l6", "919800000051", "EXH1", now)
	if err := e.MessageDone(ctx, h.lastRef("919800000051"), false); err != nil {
		t.Fatal(err)
	}
	list, _ = e.ListConversations(ctx, 0, "active")
	if d, _ = e.GetConversation(ctx, list[0].ID); d.Lines[len(d.Lines)-1].Delivery != "failed" {
		t.Errorf("failed send: %+v", d.Lines)
	}
}

// brokenHost cannot queue to one number.
type brokenHost struct {
	*fakeHost
	bad string
}

func (h brokenHost) Queue(ctx context.Context, tx pgx.Tx, c Conv, text, ref string) error {
	if c.Number == h.bad {
		return errors.New("queue is broken")
	}
	return h.fakeHost.Queue(ctx, tx, c, text, ref)
}

// A timer that fails is put off; the others still run.
func TestOneBadTimerDoesNotStopTheRest(t *testing.T) {
	e, h := newEngine(t)
	ctx := context.Background()
	fl := exhibitionFlow()
	fl.StartsOn, fl.EndsOn = "", ""
	fl.Graph.Settings.IdleSeconds, fl.Graph.Settings.IdleNudge = 3600, "Are you there?"
	if _, err := e.SaveFlow(ctx, 0, fl); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	in(t, e, "b1", "919800000060", "EXH1", now)
	in(t, e, "b2", "919800000061", "EXH1", now)
	e.Host = brokenHost{h, "919800000060"}
	later := now.Add(61 * time.Minute)
	n, err := e.RunDue(ctx, later)
	if n != 1 || err == nil || h.lastText("919800000061") != "Are you there?" {
		t.Fatalf("ran %d, %v, last %q", n, err, h.lastText("919800000061"))
	}
	if n, err := e.RunDue(ctx, later.Add(time.Minute)); n != 0 || err != nil {
		t.Errorf("tried again at once: %d %v", n, err)
	}
	e.Host = h
	if n, err := e.RunDue(ctx, later.Add(retryDue)); n != 1 || err != nil || h.lastText("919800000060") != "Are you there?" {
		t.Errorf("second try: %d %v %q", n, err, h.lastText("919800000060"))
	}
}

// Two messages of one new visitor at the same moment make one chat, neither an error.
func TestTwoMessagesAtOnce(t *testing.T) {
	e, _ := newEngine(t)
	ctx := context.Background()
	fl := exhibitionFlow()
	fl.StartsOn, fl.EndsOn = "", ""
	if _, err := e.SaveFlow(ctx, 0, fl); err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		go func() {
			_, err := e.Incoming(ctx, Message{MessageID: fmt.Sprint("t", i), From: "919800000070", Text: "EXH1"}, time.Now())
			errs <- err
		}()
	}
	for i := 0; i < 8; i++ {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	var open int
	if err := e.Pool.QueryRow(ctx, `SELECT count(*) FROM chatbot_conversations WHERE status = 'active'`).Scan(&open); err != nil || open != 1 {
		t.Errorf("open chats: %d %v", open, err)
	}
}

// The newer WhatsApp server's bodies (rpsoftech/GolangServers PR 299): a person whose number WhatsApp
// hides, a group, and the stall's own message.
func TestHiddenNumbersAndGroups(t *testing.T) {
	e, h := newEngine(t)
	ctx := context.Background()
	fl := exhibitionFlow()
	fl.StartsOn, fl.EndsOn = "", ""
	if _, err := e.SaveFlow(ctx, 0, fl); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	take := func(m Message) string {
		t.Helper()
		r, err := e.Incoming(ctx, m, now)
		if err != nil {
			t.Fatalf("%+v: %v", m, err)
		}
		return r.Handled
	}
	const lid, num = "919876543210123@lid", "919800000080"
	if got := take(Message{MessageID: "g1", From: num, GroupID: "120363012345678901@g.us", Text: "EXH1"}); got != "ignored" {
		t.Errorf("a group message: %s", got)
	}
	if got := take(Message{MessageID: "g2", From: num, FromMe: true, Text: "EXH1"}); got != "ignored" {
		t.Errorf("the stall's own message: %s", got)
	}
	// Only a LID, in its own field or in place of the number: kept, never answered as if it were a number.
	if got := take(Message{MessageID: "h1", LID: lid, Name: "Hidden", Text: "Hi (EXH1)"}); got != "no_number" {
		t.Errorf("only a lid: %s", got)
	}
	if got := take(Message{MessageID: "h2", From: lid, Name: "Hidden", Text: "Hello?"}); got != "no_number" {
		t.Errorf("a lid as from: %s", got)
	}
	if len(h.queued) != 0 {
		t.Fatalf("answered: %v", h.queued)
	}
	hidden, err := e.HiddenSenders(ctx)
	if err != nil || len(hidden) != 1 || hidden[0].Text != "Hello?" || hidden[0].Name != "Hidden" {
		t.Errorf("hidden senders: %+v %v", hidden, err)
	}
	if r, err := e.Outgoing(ctx, Message{MessageID: "h3", LID: lid, FromMe: true, Text: "Yes?"}, now); err != nil || r.Handled != "outgoing" {
		t.Errorf("answered by hand: %+v %v", r, err)
	}
	if hidden, _ = e.HiddenSenders(ctx); len(hidden) != 0 {
		t.Errorf("still waiting: %+v", hidden)
	}
	// Once a message has both, one with only the LID is the same person's.
	if got := take(Message{MessageID: "h4", From: num, LID: lid, Text: "EXH1"}); got != "started" {
		t.Errorf("with a number: %s", got)
	}
	if got := take(Message{MessageID: "h5", LID: lid, Text: "Ravi"}); got != "answer" {
		t.Errorf("the lid of a known number: %s", got)
	}
	if r, _ := e.Outgoing(ctx, Message{MessageID: "h6", LID: lid, FromMe: true, Text: "I am here"}, now); r.Handled != "taken_over" {
		t.Errorf("typed to the lid of a known number: %s", r.Handled)
	}
	if _, err := e.Incoming(ctx, Message{MessageID: "h7", Text: "who?"}, now); !errors.Is(err, ErrInvalid) {
		t.Errorf("neither a number nor a lid: %v", err)
	}
}
