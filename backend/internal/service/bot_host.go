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
			{Key: "save_customer", Label: "Save the customer (any flow; counts no visit, sends no welcome)"},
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

// botPerson is who writes from a number: a customer, or a shop's other contact number.
type botPerson struct {
	cust    db.Customer
	contact *db.GetContactByPhoneRow // set when the number is a contact's, not the customer's own
}

// name is the writer's own name, empty until known.
func (p botPerson) name() string {
	n := p.cust.Name
	if p.contact != nil {
		n = p.contact.Name
	}
	if n = strings.TrimSpace(n); n == botVisitorName {
		return ""
	}
	return n
}

func (h BotHost) person(ctx context.Context, q *db.Queries, number string) (botPerson, bool, error) {
	cc, mobile, err := NormalizePhone("", "+"+number)
	if err != nil {
		// A country code the portal does not list: known only if staff saved the number with its code.
		saved, err := q.SplitSavedNumber(ctx, number)
		if errors.Is(err, pgx.ErrNoRows) {
			return botPerson{}, false, nil
		} else if err != nil {
			return botPerson{}, false, err
		}
		cc, mobile = saved.CountryCode, saved.Mobile
	}
	c, err := q.GetCustomerByPhone(ctx, db.GetCustomerByPhoneParams{CountryCode: cc, Mobile: mobile})
	if err == nil {
		return botPerson{cust: c}, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return botPerson{}, false, err
	}
	k, err := q.GetContactByPhone(ctx, db.GetContactByPhoneParams{CountryCode: cc, Mobile: mobile})
	if errors.Is(err, pgx.ErrNoRows) {
		return botPerson{}, false, nil
	} else if err != nil {
		return botPerson{}, false, err
	}
	c, err = q.GetCustomer(ctx, k.CustomerID)
	return botPerson{cust: c, contact: &k}, err == nil, err
}

func (h BotHost) Contact(ctx context.Context, tx pgx.Tx, number string) (chatbot.Contact, bool, error) {
	p, ok, err := h.person(ctx, db.New(tx), number)
	if err != nil || !ok {
		return chatbot.Contact{}, false, err
	}
	out := p.cust.WhatsappOptOut
	if p.contact != nil {
		out = p.contact.OptedOut
	}
	return chatbot.Contact{
		Ref:      strconv.FormatInt(p.cust.ID, 10),
		Fields:   map[string]string{"name": p.name(), "shop": p.cust.ShopName, "city": p.cust.City},
		OptedOut: out,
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
	p, ok, err := h.person(ctx, q, c.Number)
	if err != nil {
		return "", err
	}
	yes := map[bool]string{true: "yes", false: "no"}
	switch call {
	case "known_customer":
		return yes[ok && (p.contact != nil || p.name() != "")], nil
	case "missing_details":
		return yes[!ok || p.name() == "" || strings.TrimSpace(p.cust.ShopName) == "" || strings.TrimSpace(p.cust.City) == ""], nil
	case "visited_before":
		if !ok {
			return "no", nil
		}
		e, _ := h.exhibition(ctx, q, c.FlowKey)
		var before bool
		err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM exhibition_visits WHERE customer_id = $1 AND exhibition_id <> $2)`,
			p.cust.ID, e.ID).Scan(&before)
		return yes[before], err
	}
	return "", fmt.Errorf("unknown check %q", call)
}

// Action runs start_visit or save_customer. Both save who wrote (see saveWriter); save_customer stops there,
// so a flow without an exhibition can save customers too. start_visit also counts the visit and sends the
// welcome and the contact card once per exhibition, to the number that wrote. A shop's other contact counts
// as the shop's visit and changes nothing on the shop's own number.
func (h BotHost) Action(ctx context.Context, tx pgx.Tx, c chatbot.Conv, call string, _ map[string]string) (string, string, error) {
	q := db.New(tx)
	switch call {
	case "save_customer":
		p, ok, err := h.saveWriter(ctx, q, c, pgtype.Int8{})
		if err != nil || !ok {
			return "", "", err
		}
		return "", strconv.FormatInt(p.cust.ID, 10), nil
	case "start_visit":
	default:
		return "", "", fmt.Errorf("unknown action %q", call)
	}
	e, ok := h.exhibition(ctx, q, c.FlowKey)
	if !ok {
		return "", "", nil // not an exhibition's flow: nothing to count
	}
	p, ok, err := h.saveWriter(ctx, q, c, pgtype.Int8{Int64: e.ID, Valid: true})
	if err != nil || !ok {
		return "", "", err
	}
	cust := p.cust
	if _, err := q.UpsertVisit(ctx, db.UpsertVisitParams{ExhibitionID: e.ID, CustomerID: cust.ID, Source: "whatsapp"}); err != nil {
		return "", "", err
	}
	to := cust
	if k := p.contact; k != nil {
		to.CountryCode, to.Mobile, to.Name, to.WhatsappOptOut = k.CountryCode, k.Mobile, p.name(), k.OptedOut
		if to.Name == "" {
			to.Name = botVisitorName
		}
	}
	if err := h.S.queueWelcome(ctx, q, to, e, 0); err != nil {
		return "", "", err
	}
	return "", strconv.FormatInt(cust.ID, 10), nil
}

// saveWriter saves who writes as a customer: they wrote from this number, so it is theirs, on WhatsApp and
// their yes to replies (Keyur, Dec 27). A new number becomes a customer, first met at the exhibition if one
// is given; a known one keeps its details. A shop's other contact changes nothing on the shop. It answers
// false for a number that cannot be saved.
func (h BotHost) saveWriter(ctx context.Context, q *db.Queries, c chatbot.Conv, exhibition pgtype.Int8) (botPerson, bool, error) {
	p, found, err := h.person(ctx, q, c.Number)
	if err != nil {
		return botPerson{}, false, err
	}
	if !found {
		cc, mobile, err := NormalizePhone("", "+"+c.Number)
		if err != nil {
			// A country code the portal does not list: it cannot be saved as a customer, but the chat goes
			// on, and staff find it under Chats.
			return botPerson{}, false, nil
		}
		name := strings.TrimSpace(c.SenderName)
		if name == "" || utf8.RuneCountInString(name) > 120 {
			name = botVisitorName
		}
		if p.cust, err = q.CreateCustomer(ctx, db.CreateCustomerParams{
			Name: name, CountryCode: cc, Mobile: mobile, WhatsappConsent: true,
			FirstExhibitionID: exhibition, Source: "whatsapp",
		}); err != nil {
			return botPerson{}, false, err
		}
	}
	if p.contact != nil {
		return p, true, nil
	}
	if err := q.MarkCustomerVerified(ctx, p.cust.ID); err != nil {
		return botPerson{}, false, err
	}
	if !p.cust.WhatsappConsent {
		if err := q.GiveCustomerConsent(ctx, p.cust.ID); err != nil {
			return botPerson{}, false, err
		}
	}
	p.cust, err = q.GetCustomer(ctx, p.cust.ID)
	return p, err == nil, err
}

// SaveField saves a chat answer into the customer; a city takes the spelling saved most often for it.
// From a shop's other contact the name is the contact's own, and the shop and city only fill what the
// customer has empty.
func (h BotHost) SaveField(ctx context.Context, tx pgx.Tx, c chatbot.Conv, field, value string) error {
	q := db.New(tx)
	p, ok, err := h.person(ctx, q, c.Number)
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
	if p.contact != nil {
		if field == "name" {
			return q.SetContactName(ctx, db.SetContactNameParams{ID: p.contact.ID, Name: value})
		}
		if strings.TrimSpace(map[string]string{"shop": p.cust.ShopName, "city": p.cust.City}[field]) != "" {
			return nil
		}
	}
	_, err = q.SetCustomerChatField(ctx, db.SetCustomerChatFieldParams{ID: p.cust.ID, Field: field, Value: value})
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
	if p, ok, err := h.person(ctx, q, c.Number); err == nil && ok {
		v.CustomerName, v.ShopName = p.name(), p.cust.ShopName
	}
	v.VisitTime = time.Now()
	return h.S.render(text, v)
}

func (h BotHost) ids(ctx context.Context, q *db.Queries, c chatbot.Conv) (pgtype.Int8, pgtype.Int8) {
	var cust, ex pgtype.Int8
	if n, err := strconv.ParseInt(c.ContactRef, 10, 64); err == nil {
		cust = pgtype.Int8{Int64: n, Valid: true}
	} else if p, ok, err := h.person(ctx, q, c.Number); err == nil && ok {
		cust = pgtype.Int8{Int64: p.cust.ID, Valid: true}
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

// QueueMedia sends pictures by their addresses through the send queue, each as a message of its own so the
// pause between messages holds for them too. The caption and the bot's reference go with the first.
func (h BotHost) QueueMedia(ctx context.Context, tx pgx.Tx, c chatbot.Conv, urls []string, caption, ref string) error {
	q := db.New(tx)
	cust, ex := h.ids(ctx, q, c)
	for _, u := range urls {
		if _, err := q.QueueBotMessage(ctx, db.QueueBotMessageParams{CustomerID: cust, ExhibitionID: ex, ToNumber: c.Number, Body: caption,
			BotRef: ref, MediaUrls: []string{u}}); err != nil {
			return err
		}
		caption, ref = "", ""
	}
	return nil
}

// QueueButtons: Keyur's WhatsApp server has no button call yet (Dec 27), so the bot sends the choices
// as numbered lines. When the server adds one, send them here and answer true.
func (BotHost) QueueButtons(context.Context, pgx.Tx, chatbot.Conv, string, []chatbot.Option, string) (bool, error) {
	return false, nil
}

// OptOut marks the customer or the shop's contact with this number as asking for no messages, or takes
// it back.
func (h BotHost) OptOut(ctx context.Context, tx pgx.Tx, number string, out bool) error {
	q := db.New(tx)
	p, ok, err := h.person(ctx, q, number)
	if err != nil || !ok {
		return err
	}
	if p.contact != nil {
		return q.SetContactOptOut(ctx, db.SetContactOptOutParams{ID: p.contact.ID, OptOut: out})
	}
	_, err = q.SetCustomerOptOut(ctx, db.SetCustomerOptOutParams{ID: p.cust.ID, OptOut: out})
	return err
}

// Handoff leaves a remark on the customer, so staff see why the chat waits for them.
func (h BotHost) Handoff(ctx context.Context, tx pgx.Tx, c chatbot.Conv, reason string) error {
	q := db.New(tx)
	p, ok, err := h.person(ctx, q, c.Number)
	if err != nil || !ok {
		return err
	}
	_, ex := h.ids(ctx, q, c)
	_, err = q.AddCustomerRemark(ctx, db.AddCustomerRemarkParams{CustomerID: p.cust.ID, ExhibitionID: ex,
		Body: "WhatsApp chat needs a person: " + reason})
	return err
}

func (BotHost) IsOwnMessage(ctx context.Context, tx pgx.Tx, number, messageID, text string) (bool, error) {
	return db.New(tx).PortalOwnMessage(ctx, db.PortalOwnMessageParams{WaMessageID: messageID, Number: number, Body: text})
}

func (BotHost) AnsweredSince(ctx context.Context, tx pgx.Tx, number string, since time.Time) (bool, error) {
	return db.New(tx).PortalSentTo(ctx, db.PortalSentToParams{Number: number, Since: pgtype.Timestamptz{Time: since, Valid: true}})
}
