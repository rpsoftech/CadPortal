package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/rpsoftech/cad-portal/backend/chatbot"
	"github.com/rpsoftech/cad-portal/backend/internal/db"
)

// BotHost connects the chat bot module to the portal (Keyur, Dec 27: the bot is its own module with its
// own tables; this is the one place it meets the portal). The bot asks through it for customers,
// exhibitions, the send queue and the portal's message tags.
type BotHost struct{ S *Service }

var _ chatbot.Host = BotHost{}

// botVisitorName is a new customer's name until the chat asks for it.
const botVisitorName = "Visitor"

// ExhibitionFlowKey is the bot flow key of an exhibition's chat.
func ExhibitionFlowKey(id int64) string { return "exhibition:" + strconv.FormatInt(id, 10) }

// ChatCode is the code an exhibition's chat QR puts in the visitor's first message.
func ChatCode(id int64) string { return "EXH" + strconv.FormatInt(id, 10) }

// ChatHello is the first message an exhibition's chat QR pre-types for the visitor.
func ChatHello(e db.Exhibition) string {
	return fmt.Sprintf("Hi, I visited %s (%s)", e.Name, ChatCode(e.ID))
}

func (BotHost) Catalog() chatbot.Catalog {
	return chatbot.Catalog{
		Fields: []chatbot.Field{{Key: "name", Label: "Name"}, {Key: "shop", Label: "Shop or firm"}, {Key: "city", Label: "City"}},
		Checks: []chatbot.Call{
			{Key: "known_customer", Label: "Is a saved customer", Outcomes: []string{"yes", "no"}},
			{Key: "missing_details", Label: "Name, shop or city still missing", Outcomes: []string{"yes", "no"}},
			{Key: "visited_before", Label: "Visited an earlier exhibition", Outcomes: []string{"yes", "no"}},
		},
		Actions: []chatbot.Call{
			{Key: "start_visit", Label: "Save the customer, count today's visit, send the welcome and card (exhibition flows only)"},
		},
	}
}

// CheckText refuses a tag the portal does not know.
func (BotHost) CheckText(text string) error {
	_, err := checkTemplate("message", text, 4000, false)
	if err != nil {
		return errors.New(strings.TrimPrefix(err.Error(), "invalid input: "))
	}
	return nil
}

func (h BotHost) customer(ctx context.Context, q *db.Queries, number string) (db.Customer, bool, bool, error) {
	cc, mobile, err := NormalizePhone("", "+"+number)
	if err != nil {
		return db.Customer{}, false, false, nil
	}
	c, err := q.GetCustomerByPhone(ctx, db.GetCustomerByPhoneParams{CountryCode: cc, Mobile: mobile})
	if err == nil {
		return c, true, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return db.Customer{}, false, false, err
	}
	k, err := q.GetContactByPhone(ctx, db.GetContactByPhoneParams{CountryCode: cc, Mobile: mobile})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Customer{}, false, false, nil
	} else if err != nil {
		return db.Customer{}, false, false, err
	}
	c, err = q.GetCustomer(ctx, k.CustomerID)
	return c, err == nil, false, err
}

func (h BotHost) Contact(ctx context.Context, tx pgx.Tx, number string) (chatbot.Contact, bool, error) {
	c, ok, _, err := h.customer(ctx, db.New(tx), number)
	if err != nil || !ok {
		return chatbot.Contact{}, false, err
	}
	name := c.Name
	if name == botVisitorName {
		name = ""
	}
	return chatbot.Contact{
		Ref:      strconv.FormatInt(c.ID, 10),
		Fields:   map[string]string{"name": name, "shop": c.ShopName, "city": c.City},
		OptedOut: c.WhatsappOptOut,
	}, true, nil
}

// exhibition is the exhibition an exhibition flow belongs to.
func (h BotHost) exhibition(ctx context.Context, q *db.Queries, key string) (db.Exhibition, bool) {
	id, ok := strings.CutPrefix(key, "exhibition:")
	if !ok {
		return db.Exhibition{}, false
	}
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return db.Exhibition{}, false
	}
	e, err := q.GetExhibition(ctx, n)
	return e, err == nil
}

func (h BotHost) Check(ctx context.Context, tx pgx.Tx, c chatbot.Conv, call string, _ map[string]string) (string, error) {
	q := db.New(tx)
	cust, ok, _, err := h.customer(ctx, q, c.Number)
	if err != nil {
		return "", err
	}
	yes := map[bool]string{true: "yes", false: "no"}
	switch call {
	case "known_customer":
		return yes[ok && cust.Name != botVisitorName], nil
	case "missing_details":
		return yes[!ok || cust.Name == botVisitorName || strings.TrimSpace(cust.Name) == "" || strings.TrimSpace(cust.ShopName) == "" ||
			strings.TrimSpace(cust.City) == ""], nil
	case "visited_before":
		if !ok {
			return "no", nil
		}
		e, _ := h.exhibition(ctx, q, c.FlowKey)
		var before bool
		err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM exhibition_visits WHERE customer_id = $1 AND exhibition_id <> $2)`,
			cust.ID, e.ID).Scan(&before)
		return yes[before], err
	}
	return "", fmt.Errorf("unknown check %q", call)
}

// Action start_visit: the visitor wrote from this number, so it is theirs, on WhatsApp and their yes to
// replies (Keyur, Dec 27). A new number becomes a customer; the visit is counted; the welcome and the
// contact card go once per exhibition.
func (h BotHost) Action(ctx context.Context, tx pgx.Tx, c chatbot.Conv, call string, _ map[string]string) (string, string, error) {
	if call != "start_visit" {
		return "", "", fmt.Errorf("unknown action %q", call)
	}
	q := db.New(tx)
	e, ok := h.exhibition(ctx, q, c.FlowKey)
	if !ok {
		return "", "", nil // not an exhibition's flow: nothing to count
	}
	cust, found, own, err := h.customer(ctx, q, c.Number)
	if err != nil {
		return "", "", err
	}
	if !found {
		cc, mobile, err := NormalizePhone("", "+"+c.Number)
		if err != nil {
			return "", "", err
		}
		name := strings.TrimSpace(c.SenderName)
		if name == "" || utf8.RuneCountInString(name) > 120 {
			name = botVisitorName
		}
		if cust, err = q.CreateCustomer(ctx, db.CreateCustomerParams{
			Name: name, CountryCode: cc, Mobile: mobile, WhatsappConsent: true,
			FirstExhibitionID: pgtype.Int8{Int64: e.ID, Valid: true}, Source: "whatsapp",
		}); err != nil {
			return "", "", err
		}
		own = true
	}
	if own {
		if err := q.MarkCustomerVerified(ctx, cust.ID); err != nil {
			return "", "", err
		}
		if !cust.WhatsappConsent {
			if err := q.GiveCustomerConsent(ctx, cust.ID); err != nil {
				return "", "", err
			}
		}
		if cust.WhatsappOptOut {
			if _, err := q.SetCustomerOptOut(ctx, db.SetCustomerOptOutParams{ID: cust.ID, OptOut: false}); err != nil {
				return "", "", err
			}
		}
		if cust, err = q.GetCustomer(ctx, cust.ID); err != nil {
			return "", "", err
		}
	}
	if _, err := q.UpsertVisit(ctx, db.UpsertVisitParams{ExhibitionID: e.ID, CustomerID: cust.ID, Source: "whatsapp"}); err != nil {
		return "", "", err
	}
	if err := h.S.queueWelcome(ctx, q, cust, e, 0); err != nil {
		return "", "", err
	}
	return "", strconv.FormatInt(cust.ID, 10), nil
}

// SaveField saves a chat answer into the customer; a city takes the spelling saved most often for it.
func (h BotHost) SaveField(ctx context.Context, tx pgx.Tx, c chatbot.Conv, field, value string) error {
	q := db.New(tx)
	cust, ok, _, err := h.customer(ctx, q, c.Number)
	if err != nil || !ok {
		return err
	}
	value = strings.Join(strings.Fields(value), " ")
	limit := map[string]int{"name": 120, "shop": 120, "city": 80}[field]
	if limit == 0 {
		return fmt.Errorf("unknown field %q", field)
	}
	if utf8.RuneCountInString(value) > limit {
		value = string([]rune(value)[:limit])
	}
	if field == "city" {
		var known string
		if err := tx.QueryRow(ctx, `SELECT btrim(city) FROM customers WHERE lower(btrim(city)) = lower($1)
			GROUP BY btrim(city) ORDER BY count(*) DESC, btrim(city) LIMIT 1`, value).Scan(&known); err == nil && known != "" {
			value = known
		}
	}
	_, err = q.SetCustomerChatField(ctx, db.SetCustomerChatFieldParams{ID: cust.ID, Field: field, Value: value})
	return err
}

// Render fills the portal's tags: customer, shop, exhibition, contact card name and numbers.
func (h BotHost) Render(ctx context.Context, tx pgx.Tx, c chatbot.Conv, text string) string {
	q := db.New(tx)
	var v messageVars
	if e, ok := h.exhibition(ctx, q, c.FlowKey); ok {
		_, name, nums := h.S.effectiveTemplates(ctx, e)
		v.Exhibition, v.ContactName, v.ContactNumbers = e, name, nums
	}
	if cust, ok, _, err := h.customer(ctx, q, c.Number); err == nil && ok {
		if cust.Name != botVisitorName {
			v.CustomerName = cust.Name
		}
		v.ShopName = cust.ShopName
	}
	v.VisitTime = time.Now()
	return h.S.render(text, v)
}

func (h BotHost) ids(ctx context.Context, q *db.Queries, c chatbot.Conv) (pgtype.Int8, pgtype.Int8) {
	var cust, ex pgtype.Int8
	if n, err := strconv.ParseInt(c.ContactRef, 10, 64); err == nil {
		cust = pgtype.Int8{Int64: n, Valid: true}
	} else if k, ok, _, err := h.customer(ctx, q, c.Number); err == nil && ok {
		cust = pgtype.Int8{Int64: k.ID, Valid: true}
	}
	if e, ok := h.exhibition(ctx, q, c.FlowKey); ok {
		ex = pgtype.Int8{Int64: e.ID, Valid: true}
	}
	return cust, ex
}

// Queue sends a bot message through the portal's send queue, with its gap between messages.
func (h BotHost) Queue(ctx context.Context, tx pgx.Tx, c chatbot.Conv, text, ref string) error {
	q := db.New(tx)
	cust, ex := h.ids(ctx, q, c)
	_, err := q.QueueBotMessage(ctx, db.QueueBotMessageParams{CustomerID: cust, ExhibitionID: ex, ToNumber: c.Number, Body: text,
		BotRef: ref, MediaUrls: []string{}})
	return err
}

// QueueMedia sends pictures by their addresses through the send queue as one message.
func (h BotHost) QueueMedia(ctx context.Context, tx pgx.Tx, c chatbot.Conv, urls []string, caption, ref string) error {
	q := db.New(tx)
	cust, ex := h.ids(ctx, q, c)
	_, err := q.QueueBotMessage(ctx, db.QueueBotMessageParams{CustomerID: cust, ExhibitionID: ex, ToNumber: c.Number, Body: caption,
		BotRef: ref, MediaUrls: urls})
	return err
}

// QueueButtons: Keyur's WhatsApp server has no button call yet (Dec 27), so the bot sends the choices
// as numbered lines. When the server adds one, send them here and answer true.
func (BotHost) QueueButtons(context.Context, pgx.Tx, chatbot.Conv, string, []chatbot.Option, string) (bool, error) {
	return false, nil
}

// OptOut marks the customer with this number as asking for no messages, or takes it back.
func (h BotHost) OptOut(ctx context.Context, tx pgx.Tx, number string, out bool) error {
	q := db.New(tx)
	cust, ok, own, err := h.customer(ctx, q, number)
	if err != nil || !ok || !own {
		return err
	}
	_, err = q.SetCustomerOptOut(ctx, db.SetCustomerOptOutParams{ID: cust.ID, OptOut: out})
	return err
}

// Handoff leaves a remark on the customer, so staff see why the chat waits for them.
func (h BotHost) Handoff(ctx context.Context, tx pgx.Tx, c chatbot.Conv, reason string) error {
	q := db.New(tx)
	cust, ok, _, err := h.customer(ctx, q, c.Number)
	if err != nil || !ok {
		return err
	}
	_, ex := h.ids(ctx, q, c)
	_, err = q.AddCustomerRemark(ctx, db.AddCustomerRemarkParams{CustomerID: cust.ID, ExhibitionID: ex,
		Body: "WhatsApp chat needs a person: " + reason})
	return err
}

func (BotHost) IsOwnMessage(ctx context.Context, tx pgx.Tx, number, messageID, text string) (bool, error) {
	return db.New(tx).PortalOwnMessage(ctx, db.PortalOwnMessageParams{WaMessageID: messageID, Number: number, Body: text})
}

func (BotHost) AnsweredSince(ctx context.Context, tx pgx.Tx, number string, since time.Time) (bool, error) {
	return db.New(tx).PortalSentTo(ctx, db.PortalSentToParams{Number: number, Since: pgtype.Timestamptz{Time: since, Valid: true}})
}
