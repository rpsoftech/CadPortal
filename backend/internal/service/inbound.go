package service

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/rpsoftech/cad-portal/backend/internal/db"
)

// Incoming WhatsApp messages (Keyur, Dec 27). His number was blocked on Dec 26 because people who got
// messages had not saved it, so the stall turns it round: the visitor scans a chat QR and sends "Hi", the
// WhatsApp server passes the message here, and the portal answers it with the welcome and the contact
// card, then asks only the missing name, shop and city one at a time. Outside an exhibition's chat a
// message nobody answers in time gets an auto-reply, if that is switched on. Every reply goes through
// the send queue with the usual gap.

// ErrInboundOff is answered when no secret for incoming messages is set: they are switched off.
var ErrInboundOff = errors.New("incoming WhatsApp messages are switched off (no secret on the Settings screen)")

// ErrInboundSecret is answered for a missing or wrong secret.
var ErrInboundSecret = errors.New("wrong or missing X-Webhook-Secret")

const (
	inboundVisitorTag = "Visitor" // the name of a new customer whose WhatsApp name is not known
	builtInAutoReply  = "Thank you for your message. We will reply soon."
	autoReplyGap      = 24 * time.Hour // at most one auto-reply a day to a number
)

// chatCodeRE finds an exhibition's chat code (EXH12) in a message: the stall's chat QR puts it in the
// pre-typed text, so each exhibition's QR leads to its own chat.
var chatCodeRE = regexp.MustCompile(`(?i)\bEXH(\d{1,9})\b`)

// ChatCode is the code an exhibition's chat QR puts in the visitor's first message.
func ChatCode(exhibitionID int64) string { return fmt.Sprintf("EXH%d", exhibitionID) }

// ChatHello is the first message an exhibition's chat QR pre-types for the visitor.
func ChatHello(e db.Exhibition) string {
	return fmt.Sprintf("Hi, I visited %s (%s)", e.Name, ChatCode(e.ID))
}

// InboundMessage is one message as the WhatsApp server sends it (see docs/whatsapp-webhook.md). Direction
// comes from the webhook it came to: "in" for a message to the stall number, "out" for one the stall
// number sent by hand; To is the receiver of an outgoing message.
type InboundMessage struct {
	MessageID string `json:"message_id"`
	Direction string `json:"direction"`
	From      string `json:"from"`
	To        string `json:"to"`
	Name      string `json:"name"`
	Text      string `json:"text"`
	// Timestamp is Unix seconds or an RFC 3339 time; either may come as a JSON number or string.
	Timestamp any `json:"timestamp"`
}

// InboundResult says what the portal did: started (welcome queued, questions begun), welcomed (known
// customer, nothing to ask), already_welcomed, answer (a chat answer saved, next question queued), done
// (the last answer), opted_out, ignored (no chat code and no open chat) or duplicate.
type InboundResult struct {
	OK      bool   `json:"ok"`
	Handled string `json:"handled"`
}

// CheckInboundSecret compares the request's secret with the one on the Settings screen.
func (s *Service) CheckInboundSecret(ctx context.Context, got string) error {
	st, err := s.loadSettings(ctx)
	if err != nil {
		return err
	}
	if st.inboundSecret == "" {
		return ErrInboundOff
	}
	if subtle.ConstantTimeCompare([]byte(strings.TrimSpace(got)), []byte(st.inboundSecret)) != 1 {
		return ErrInboundSecret
	}
	return nil
}

// inboundNumber takes "919876543210", "+91 98765 43210" or "919876543210@s.whatsapp.net".
func inboundNumber(raw string) (cc, mobile string, err error) {
	raw, _, _ = strings.Cut(strings.TrimSpace(raw), "@")
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, raw)
	if len(digits) < 8 || len(digits) > 15 {
		return "", "", invalid("from must be the sender's number with its country code, like 919876543210")
	}
	return NormalizePhone("", "+"+digits)
}

func inboundTime(v any) pgtype.Timestamptz {
	switch t := v.(type) {
	case float64:
		if t > 0 {
			return pgtype.Timestamptz{Time: time.Unix(int64(t), 0), Valid: true}
		}
	case string:
		t = strings.TrimSpace(t)
		if n, err := strconv.ParseInt(t, 10, 64); err == nil && n > 0 {
			return pgtype.Timestamptz{Time: time.Unix(n, 0), Valid: true}
		}
		if ts, err := time.Parse(time.RFC3339, t); err == nil {
			return pgtype.Timestamptz{Time: ts, Valid: true}
		}
	}
	return pgtype.Timestamptz{}
}

func isStop(text string) bool {
	switch strings.ToUpper(strings.Trim(strings.TrimSpace(text), ".!")) {
	case "STOP", "UNSUBSCRIBE":
		return true
	}
	return false
}

// inboundExhibition is the exhibition whose chat code the message holds, only while that chat is on and
// within its dates (plus its extra days). A message without a code is ordinary chat (Keyur, Dec 27), so
// an exhibition's name alone does not start the chat.
func (s *Service) inboundExhibition(ctx context.Context, q *db.Queries, text string, now time.Time) (db.Exhibition, bool) {
	if m := chatCodeRE.FindStringSubmatch(text); m != nil {
		if id, err := strconv.ParseInt(m[1], 10, 64); err == nil {
			if e, err := q.GetExhibition(ctx, id); err == nil && s.chatOpen(e, now) {
				return e, true
			}
		}
	}
	return db.Exhibition{}, false
}

// isGroupOrStatus says whether an address is a group chat or a status broadcast, which are left alone.
func isGroupOrStatus(addr string) bool {
	a := strings.ToLower(addr)
	return strings.HasSuffix(a, "@g.us") || strings.Contains(a, "@broadcast") || strings.HasSuffix(a, "@newsletter")
}

// HandleInbound records a message and answers it. A message id seen before is not handled again. An
// outgoing message (someone at the stall answered by hand) cancels a waiting auto-reply.
func (s *Service) HandleInbound(ctx context.Context, in InboundMessage, now time.Time) (InboundResult, error) {
	in.MessageID = strings.TrimSpace(in.MessageID)
	if in.MessageID == "" || len(in.MessageID) > 200 {
		return InboundResult{}, invalid("message_id is required")
	}
	switch strings.ToLower(strings.TrimSpace(in.Direction)) {
	case "", "in", "incoming":
		in.Direction = "in"
	case "out", "outgoing":
		in.Direction = "out"
	default:
		return InboundResult{}, invalid("direction is in or out")
	}
	if isGroupOrStatus(in.From) || isGroupOrStatus(in.To) {
		return InboundResult{OK: true, Handled: "ignored"}, nil // a group or a status update
	}
	if in.Direction == "out" {
		return s.recordOutgoing(ctx, in)
	}
	cc, mobile, err := inboundNumber(in.From)
	if err != nil {
		return InboundResult{}, err
	}
	name := strings.TrimSpace(in.Name)
	if utf8.RuneCountInString(name) > 120 {
		name = string([]rune(name)[:120])
	}
	text := in.Text
	if utf8.RuneCountInString(text) > 4000 {
		text = string([]rune(text)[:4000])
	}
	out := InboundResult{OK: true}
	err = s.inTx(ctx, func(q *db.Queries) error {
		id, err := q.RecordInbound(ctx, db.RecordInboundParams{
			MessageID: in.MessageID, Direction: "in", Number: WhatsAppNumber(cc, mobile), SenderName: name, Body: text, SentAt: inboundTime(in.Timestamp),
		})
		if errors.Is(err, pgx.ErrNoRows) {
			out.Handled = "duplicate"
			return nil
		} else if err != nil {
			return err
		}
		res := db.SetInboundResultParams{ID: id}
		defer func() { _ = q.SetInboundResult(ctx, res) }()

		// The customer: by their own number, or the shop whose other number this is.
		c, err := q.GetCustomerByPhone(ctx, db.GetCustomerByPhoneParams{CountryCode: cc, Mobile: mobile})
		own := err == nil
		if errors.Is(err, pgx.ErrNoRows) {
			if k, kerr := q.GetContactByPhone(ctx, db.GetContactByPhoneParams{CountryCode: cc, Mobile: mobile}); kerr == nil {
				c, err = q.GetCustomer(ctx, k.CustomerID)
			}
		}
		known := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}

		if known { // they wrote: a waiting follow-up is not needed
			if err := q.CancelFollowUps(ctx, c.ID); err != nil {
				return err
			}
		}
		if isStop(text) {
			res.Handled = "opted_out"
			if err := q.CancelAutoReply(ctx, WhatsAppNumber(cc, mobile)); err != nil {
				return err
			}
			if known {
				res.CustomerID = pgtype.Int8{Int64: c.ID, Valid: true}
				_, err := q.SetCustomerOptOut(ctx, db.SetCustomerOptOutParams{ID: c.ID, OptOut: true})
				return err
			}
			return nil
		}

		e, ok := s.inboundExhibition(ctx, q, text, now)
		if !ok {
			// Not a chat QR's first message: an answer to the open chat's question, or ordinary chat.
			ordinary := func() error {
				res.Handled = "ignored"
				if s.planAutoReply(ctx, q, WhatsAppNumber(cc, mobile), known && c.WhatsappOptOut, now) {
					res.Handled = "auto_reply"
				}
				return nil
			}
			if !known {
				return ordinary()
			}
			res.CustomerID = pgtype.Int8{Int64: c.ID, Valid: true}
			chat, err := q.GetOpenChat(ctx, c.ID)
			if errors.Is(err, pgx.ErrNoRows) {
				return ordinary()
			} else if err != nil {
				return err
			}
			res.ExhibitionID = pgtype.Int8{Int64: chat.ExhibitionID, Valid: true}
			ce, err := q.GetExhibition(ctx, chat.ExhibitionID)
			if err != nil {
				return err
			}
			if !s.chatOpen(ce, now) {
				if err := q.EndChat(ctx, c.ID); err != nil {
					return err
				}
				return ordinary()
			}
			res.Handled, err = s.chatAnswer(ctx, q, c, ce, chat, text)
			return err
		}
		res.ExhibitionID = pgtype.Int8{Int64: e.ID, Valid: true}

		if !known {
			n := name
			if n == "" {
				n = inboundVisitorTag
			}
			if c, err = q.CreateCustomer(ctx, db.CreateCustomerParams{
				Name: n, CountryCode: cc, Mobile: mobile, WhatsappConsent: true,
				FirstExhibitionID: pgtype.Int8{Int64: e.ID, Valid: true}, Source: "whatsapp",
			}); err != nil {
				return err
			}
			own = true
		}
		res.CustomerID = pgtype.Int8{Int64: c.ID, Valid: true}
		// They wrote from this number, so it is theirs and on WhatsApp; writing first is their yes to replies.
		if own {
			if err := q.MarkCustomerVerified(ctx, c.ID); err != nil {
				return err
			}
			if !c.WhatsappConsent {
				if err := q.GiveCustomerConsent(ctx, c.ID); err != nil {
					return err
				}
			}
			if c.WhatsappOptOut { // writing again after STOP takes it back
				if _, err = q.SetCustomerOptOut(ctx, db.SetCustomerOptOutParams{ID: c.ID, OptOut: false}); err != nil {
					return err
				}
			}
			if c, err = q.GetCustomer(ctx, c.ID); err != nil {
				return err
			}
		}
		if _, err := q.UpsertVisit(ctx, db.UpsertVisitParams{ExhibitionID: e.ID, CustomerID: c.ID, Source: "whatsapp"}); err != nil {
			return err
		}
		done, err := q.WelcomeQueued(ctx, db.WelcomeQueuedParams{CustomerID: pgtype.Int8{Int64: c.ID, Valid: true}, ExhibitionID: pgtype.Int8{Int64: e.ID, Valid: true}})
		if err != nil {
			return err
		}
		if !done {
			if err := s.queueWelcome(ctx, q, c, e, 0); err != nil {
				return err
			}
		}
		// A saved customer is asked only what is missing (Keyur, Dec 27): often nothing.
		step := nextChatStep(s.effectiveChat(ctx, e), c, "")
		if step == "" {
			if err := q.EndChat(ctx, c.ID); err != nil {
				return err
			}
			res.Handled = map[bool]string{true: "already_welcomed", false: "welcomed"}[done]
			return nil
		}
		res.Handled = "started"
		return s.askChat(ctx, q, c, e, step)
	})
	if err != nil {
		return InboundResult{}, err
	}
	if out.Handled == "" {
		// The deferred result is written inside the transaction; read it back for the answer.
		out.Handled = s.inboundHandled(ctx, in.MessageID)
	}
	return out, nil
}

func (s *Service) inboundHandled(ctx context.Context, messageID string) string {
	var h string
	if err := s.Pool.QueryRow(ctx, `SELECT handled FROM whatsapp_inbound WHERE message_id = $1`, messageID).Scan(&h); err != nil {
		return ""
	}
	return h
}

// missingDetail says whether the customer still lacks the detail a question fills.
func missingDetail(c db.Customer, field string) bool {
	switch field {
	case "name":
		return c.Name == inboundVisitorTag || strings.TrimSpace(c.Name) == ""
	case "shop":
		return strings.TrimSpace(c.ShopName) == ""
	case "city":
		return strings.TrimSpace(c.City) == ""
	}
	return false
}

// nextChatStep is the field of the first question, after the one for after ("" from the start), whose
// detail is still missing; "" when nothing is left to ask.
func nextChatStep(w ChatWording, c db.Customer, after string) string {
	started := after == ""
	for _, q := range w.Questions {
		if !started {
			started = q.Field == after
			continue
		}
		if missingDetail(c, q.Field) {
			return q.Field
		}
	}
	return ""
}

// askChat records the question the chat now waits on and queues it.
func (s *Service) askChat(ctx context.Context, q *db.Queries, c db.Customer, e db.Exhibition, step string) error {
	if err := q.SetChatStep(ctx, db.SetChatStepParams{CustomerID: c.ID, ExhibitionID: e.ID, Step: step}); err != nil {
		return err
	}
	for _, qu := range s.effectiveChat(ctx, e).Questions {
		if qu.Field == step {
			return s.queueChat(ctx, q, c, e, qu.Text)
		}
	}
	return nil
}

func (s *Service) queueChat(ctx context.Context, q *db.Queries, c db.Customer, e db.Exhibition, tmpl string) error {
	return s.queueChatKind(ctx, q, c, e, tmpl, "chat")
}

func (s *Service) queueChatKind(ctx context.Context, q *db.Queries, c db.Customer, e db.Exhibition, tmpl, kind string) error {
	if c.WhatsappOptOut || s.whatsApp(ctx) == nil || strings.TrimSpace(tmpl) == "" {
		return nil
	}
	_, name, nums := s.effectiveTemplates(ctx, e)
	who := c.Name
	if who == inboundVisitorTag {
		who = ""
	}
	body := strings.TrimSpace(s.render(tmpl, messageVars{CustomerName: who, ShopName: c.ShopName, Exhibition: e, VisitTime: time.Now(),
		ContactName: name, ContactNumbers: nums}))
	_, err := q.QueueWhatsapp(ctx, db.QueueWhatsappParams{
		CustomerID: pgtype.Int8{Int64: c.ID, Valid: true}, ExhibitionID: pgtype.Int8{Int64: e.ID, Valid: true},
		Kind: kind, ToNumbers: []string{WhatsAppNumber(c.CountryCode, c.Mobile)}, Body: body,
	})
	return err
}

// chatAnswer saves the visitor's answer to the question the chat waits on, then asks the next missing
// detail or sends the closing line. A message with no text (a picture, a voice note) waits for the answer.
func (s *Service) chatAnswer(ctx context.Context, q *db.Queries, c db.Customer, e db.Exhibition, chat db.WhatsappChat, text string) (string, error) {
	v := strings.Join(strings.Fields(text), " ")
	if v == "" {
		return "ignored", nil
	}
	limit := map[string]int{"name": 120, "shop": 120, "city": 80}[chat.Step]
	if utf8.RuneCountInString(v) > limit {
		v = string([]rune(v)[:limit])
	}
	if chat.Step == "city" {
		v = s.knownCitySpelling(ctx, v)
	}
	c, err := q.SetCustomerChatAnswer(ctx, db.SetCustomerChatAnswerParams{ID: c.ID, Field: chat.Step, Value: v})
	if err != nil {
		return "", err
	}
	w := s.effectiveChat(ctx, e)
	if next := nextChatStep(w, c, chat.Step); next != "" {
		return "answer", s.askChat(ctx, q, c, e, next)
	}
	if err := q.EndChat(ctx, c.ID); err != nil {
		return "", err
	}
	return "done", s.queueChat(ctx, q, c, e, w.Done)
}

// knownCitySpelling gives a typed city the spelling already saved most often for it ("surat" becomes
// "Surat").
func (s *Service) knownCitySpelling(ctx context.Context, typed string) string {
	var city string
	err := s.Pool.QueryRow(ctx, `SELECT btrim(city) FROM customers WHERE lower(btrim(city)) = lower($1)
		GROUP BY btrim(city) ORDER BY count(*) DESC, btrim(city) LIMIT 1`, typed).Scan(&city)
	if err != nil || city == "" {
		return typed
	}
	return city
}

// recordOutgoing keeps a message the stall number sent by hand: the person it went to has an answer, so
// no auto-reply goes to them.
func (s *Service) recordOutgoing(ctx context.Context, in InboundMessage) (InboundResult, error) {
	cc, mobile, err := inboundNumber(in.To)
	if err != nil {
		return InboundResult{}, invalid("to must be the receiver's number with its country code, like 919876543210")
	}
	number := WhatsAppNumber(cc, mobile)
	text := in.Text
	if utf8.RuneCountInString(text) > 4000 {
		text = string([]rune(text)[:4000])
	}
	out := InboundResult{OK: true, Handled: "outgoing"}
	err = s.inTx(ctx, func(q *db.Queries) error {
		if _, err := q.RecordInbound(ctx, db.RecordInboundParams{
			MessageID: in.MessageID, Direction: "out", Number: number, Body: text, SentAt: inboundTime(in.Timestamp),
		}); errors.Is(err, pgx.ErrNoRows) {
			out.Handled = "duplicate"
			return nil
		} else if err != nil {
			return err
		}
		return q.CancelAutoReply(ctx, number)
	})
	return out, err
}

// planAutoReply puts an auto-reply on the list for a number that wrote outside the exhibition chat, to
// go after the Settings wait unless someone at the stall answers first. Off, no sender, or a number
// that asked for no messages: nothing is planned.
func (s *Service) planAutoReply(ctx context.Context, q *db.Queries, number string, optedOut bool, now time.Time) bool {
	st, err := s.loadSettings(ctx)
	if err != nil || !st.autoReplyOn || optedOut || s.whatsApp(ctx) == nil {
		return false
	}
	due := now.Add(time.Duration(st.autoReplyWaitSeconds()) * time.Second)
	return q.PlanAutoReply(ctx, db.PlanAutoReplyParams{
		Number: number, Since: pgtype.Timestamptz{Time: now, Valid: true}, DueAt: pgtype.Timestamptz{Time: due, Valid: true},
	}) == nil
}

// QueueDueAutoReplies queues the auto-replies whose wait is over, for numbers nobody answered since they
// wrote and that got none in the last day. The send loop calls it before each send.
func (s *Service) QueueDueAutoReplies(ctx context.Context, now time.Time) (int, error) {
	st, err := s.loadSettings(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	err = s.inTx(ctx, func(q *db.Queries) error {
		due, err := q.TakeDueAutoReplies(ctx)
		if err != nil || len(due) == 0 || !st.autoReplyOn {
			return err // switched off since: the waiting ones are dropped
		}
		text := st.autoReplyText
		if text == "" {
			text = builtInAutoReply
		}
		for _, a := range due {
			answered, err := q.AnsweredSince(ctx, db.AnsweredSinceParams{Number: a.Number, Since: a.Since})
			if err != nil {
				return err
			}
			recent, err := q.AutoReplySentSince(ctx, db.AutoReplySentSinceParams{Number: a.Number,
				Since: pgtype.Timestamptz{Time: now.Add(-autoReplyGap), Valid: true}})
			if err != nil {
				return err
			}
			if answered || recent {
				continue
			}
			var cid pgtype.Int8
			who := ""
			if cc, m, err := NormalizePhone("", "+"+a.Number); err == nil {
				if c, err := q.GetCustomerByPhone(ctx, db.GetCustomerByPhoneParams{CountryCode: cc, Mobile: m}); err == nil {
					if c.WhatsappOptOut {
						continue
					}
					cid = pgtype.Int8{Int64: c.ID, Valid: true}
					if c.Name != inboundVisitorTag {
						who = c.Name
					}
				}
			}
			body := strings.TrimSpace(s.render(text, messageVars{CustomerName: who, VisitTime: now}))
			if _, err := q.QueueWhatsapp(ctx, db.QueueWhatsappParams{CustomerID: cid, Kind: "auto_reply", ToNumbers: []string{a.Number}, Body: body}); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, err
}
