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
	res, sendErr := sender.SendDocument(ctx, []string{to}, d.Number+".pdf", slip, msg)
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
		SentBy: pgtype.Int8{Int64: uid, Valid: uid > 0},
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
