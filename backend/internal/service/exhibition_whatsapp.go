package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/rpsoftech/cad-portal/backend/internal/db"
	"github.com/rpsoftech/cad-portal/backend/internal/whatsapp"
)

// WhatsAppSender sends one message to one or more numbers in a single call (each number is the
// country code and number as digits, no +), and says per number whether it was sent. The production
// sender is internal/whatsapp (the owner's WhatsApp HTTP API 2); tests use a fake.
type WhatsAppSender interface {
	SendText(ctx context.Context, to []string, msg string) (whatsapp.Results, error)
	SendDocument(ctx context.Context, to []string, fileName string, data []byte, caption string) (whatsapp.Results, error)
}

// sentTo turns a send to one number into one error: the call's, or that number's result.
func sentTo(num string, res whatsapp.Results, err error) error {
	if err != nil {
		return err
	}
	if e, ok := res[whatsapp.Digits(num)]; ok {
		return e
	}
	return fmt.Errorf("WhatsApp server gave no result for %s", num)
}

// ErrWhatsAppOff is returned when no WhatsApp server is configured.
var ErrWhatsAppOff = fmt.Errorf("%w: WhatsApp sending is not set up: an admin enters the WhatsApp server address and token on the Settings screen", ErrConflict)

// WhatsAppEnabled reports whether messages can be sent at all.
func (s *Service) WhatsAppEnabled(ctx context.Context) bool { return s.whatsApp(ctx) != nil }

// ExOrderMessage is the text sent to the customer with their order slip: the design numbers, pieces
// and purity, in the order they were taken. It carries no prices.
func ExOrderMessage(d ExOrderDetail) string {
	var b strings.Builder
	name := strings.TrimSpace(d.Customer.Name)
	if name != "" {
		fmt.Fprintf(&b, "Dear %s,\n", name)
	}
	fmt.Fprintf(&b, "Thank you for visiting us at %s. Your order %s:\n", d.ExhibitionName, d.Number)
	for _, l := range d.Lines {
		size := ""
		if l.Size != "" {
			size = " - size " + l.Size
		}
		fmt.Fprintf(&b, "%d. %s%s - %d pc - %s\n", l.Position, l.DesignCode, size, l.Pieces, l.Purity)
	}
	fmt.Fprintf(&b, "Total: %d pc.\n", d.Pieces)
	b.WriteString("We will contact you to confirm the order.")
	return b.String()
}

// SendExhibitionOrder sends the order slip (a PDF, made by the caller) with the order text to the
// customer's mobile number, and logs the attempt either way. An order already sent is refused unless
// again is set, so a double tap never sends twice. A dropped order is never sent.
func (s *Service) SendExhibitionOrder(ctx context.Context, id, uid int64, slip []byte, again bool) (ExOrderDetail, error) {
	sender := s.whatsApp(ctx)
	if sender == nil {
		return ExOrderDetail{}, ErrWhatsAppOff
	}
	d, err := s.GetExhibitionOrder(ctx, id)
	if err != nil {
		return d, err
	}
	if d.Status == ExOrderDropped {
		return d, invalid("%s is dropped; it is not sent", d.Number)
	}
	// Claim the send: only one request can move an unsent order to sent, so two taps send once.
	if !again {
		tag, err := s.Pool.Exec(ctx, `UPDATE exhibition_orders SET whatsapp_sent_at = now() WHERE id = $1 AND whatsapp_sent_at IS NULL`, id)
		if err != nil {
			return d, mapErr(err)
		}
		if tag.RowsAffected() == 0 {
			return d, conflictf("%s was already sent on WhatsApp; send it again only if the customer asks", d.Number)
		}
	}
	msg := ExOrderMessage(d)
	to := WhatsAppNumber(d.Customer.CountryCode, d.Customer.Mobile)
	res, waID, sendErr := sendDocumentID(ctx, sender, to, d.Number+".pdf", slip, msg)
	sendErr = sentTo(to, res, sendErr)
	status, errText := "sent", ""
	if sendErr != nil {
		status, errText = "failed", sendErr.Error()
		if !again { // hand the claim back, so the order can be sent once the problem is fixed
			if _, err := s.Pool.Exec(ctx, `UPDATE exhibition_orders SET whatsapp_sent_at = NULL WHERE id = $1`, id); err != nil {
				return d, mapErr(err)
			}
		}
	} else if again {
		if err := s.Q.MarkExhibitionOrderSent(ctx, id); err != nil {
			return d, mapErr(err)
		}
	}
	if _, err := s.Q.LogWhatsappMessage(ctx, db.LogWhatsappMessageParams{
		CustomerID: pgtype.Int8{Int64: d.Customer.ID, Valid: true}, ExhibitionOrderID: pgtype.Int8{Int64: id, Valid: true},
		Kind: "order", ToNumber: WhatsAppNumber(d.Customer.CountryCode, d.Customer.Mobile), Body: msg, Status: status, Error: errText,
		SentBy: pgtype.Int8{Int64: uid, Valid: uid > 0}, WaMessageID: waID,
	}); err != nil {
		return d, mapErr(err)
	}
	out, err := s.GetExhibitionOrder(ctx, id)
	if err != nil {
		return out, err
	}
	if sendErr != nil {
		return out, fmt.Errorf("%w: not sent: %s", ErrConflict, sendErr.Error())
	}
	return out, nil
}

// OrderAutoSend says whether a new order's slip can go to the customer on WhatsApp right away (Keyur,
// Dec 26: every order is sent its slip when it is made), and when not, why, in words for staff.
func (s *Service) OrderAutoSend(ctx context.Context, d ExOrderDetail) (bool, string) {
	switch {
	case s.whatsApp(ctx) == nil:
		return false, "WhatsApp sending is not set up, so the slip was not sent"
	case d.Status == ExOrderDropped:
		return false, "the order is dropped, so the slip was not sent"
	case strings.TrimSpace(d.Customer.Mobile) == "":
		return false, "the customer has no mobile number, so the slip was not sent"
	case d.Customer.WhatsappOptOut:
		return false, "the customer asked for no WhatsApp messages, so the slip was not sent"
	case d.WhatsappSentAt != nil:
		return false, "the slip was already sent"
	}
	return true, ""
}

// WhatsAppLog lists recent WhatsApp sends for the admin, newest first: codes (masked), welcomes,
// contact cards, order slips and design lists, each with the WhatsApp server's reason when it failed.
func (s *Service) WhatsAppLog(ctx context.Context, failedOnly bool, kind string, limit int) ([]db.ListWhatsappLogRow, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.Q.ListWhatsappLog(ctx, db.ListWhatsappLogParams{FailedOnly: failedOnly, Kind: strings.TrimSpace(kind), RowLimit: int32(limit)})
	if err != nil {
		return nil, mapErr(err)
	}
	if rows == nil {
		rows = []db.ListWhatsappLogRow{}
	}
	return rows, nil
}

// WhatsAppTest is the result of a test message from the Settings screen.
type WhatsAppTest struct {
	To     string `json:"to"`
	Sent   bool   `json:"sent"`
	Error  string `json:"error,omitempty"`
	Server string `json:"server"` // the address the portal called, without the token
}

// SendWhatsAppTest sends one short message with the saved WhatsApp settings, so an admin can check
// the address and token in one go. A failure is answered, not returned as an error, so the screen
// can show the WhatsApp server's own reason.
func (s *Service) SendWhatsAppTest(ctx context.Context, in OTPInput) (WhatsAppTest, error) {
	return s.sendWhatsAppTest(ctx, in, false)
}

// SendWhatsAppTestCard sends the Settings screen's contact card (.vcf, as a document through
// send_media_64) to one number, so an admin can see how it opens on a phone.
func (s *Service) SendWhatsAppTestCard(ctx context.Context, in OTPInput) (WhatsAppTest, error) {
	return s.sendWhatsAppTest(ctx, in, true)
}

func (s *Service) sendWhatsAppTest(ctx context.Context, in OTPInput, card bool) (WhatsAppTest, error) {
	cc, mobile, err := NormalizePhone(in.CountryCode, in.Mobile)
	if err != nil {
		return WhatsAppTest{}, err
	}
	to := WhatsAppNumber(cc, mobile)
	out := WhatsAppTest{To: to}
	sender := s.whatsApp(ctx)
	if sender == nil {
		out.Error = "WhatsApp sending is not set up: save the server address and token first"
		return out, nil
	}
	path := "/v1/send_message"
	var res whatsapp.Results
	if card {
		st, err := s.loadSettings(ctx)
		if err != nil {
			return out, err
		}
		if st.contactName == "" || st.contactNum == "" {
			out.Error = "no contact card is set: save a contact card name and numbers first"
			return out, nil
		}
		path = "/v1/send_media_64"
		res, err = sender.SendDocument(ctx, []string{to}, safeFileName(st.contactName)+".vcf", ContactCard(st.contactName, st.contactNum), "")
		if c, ok := sender.(*whatsapp.Client); ok {
			out.Server = c.BaseURL + path
		}
		return finishTest(out, to, res, err), nil
	}
	if c, ok := sender.(*whatsapp.Client); ok {
		out.Server = c.BaseURL + path
	}
	res, err = sender.SendText(ctx, []string{to}, "Test message from the CAD portal. WhatsApp sending works.")
	return finishTest(out, to, res, err), nil
}

func finishTest(out WhatsAppTest, to string, res whatsapp.Results, err error) WhatsAppTest {
	if err = sentTo(to, res, err); err != nil {
		out.Error = err.Error()
		return out
	}
	out.Sent = true
	return out
}
