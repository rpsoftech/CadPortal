package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/rpsoftech/cad-portal/backend/internal/db"
)

// Message statuses (Keyur, Dec 27): the WhatsApp server reports sent, delivered and read for each message
// the portal sent, by the id its send answer gave. A visitor who read (or got) the chat's question and has
// not answered within the exhibition's wait gets one follow-up.

// StatusUpdate is one status as the WhatsApp server sends it.
type StatusUpdate struct {
	MessageID string `json:"message_id"`
	Status    string `json:"status"`
	// Timestamp is Unix seconds or an RFC 3339 time; either may come as a JSON number or string.
	Timestamp any `json:"timestamp"`
}

// HandleStatus records a status for a message the portal sent. handled is updated, unknown (not one of the
// portal's messages, or a message sent without an id) or follow_up (a follow-up now waits).
func (s *Service) HandleStatus(ctx context.Context, in StatusUpdate, now time.Time) (InboundResult, error) {
	in.MessageID = strings.TrimSpace(in.MessageID)
	if in.MessageID == "" || len(in.MessageID) > 200 {
		return InboundResult{}, invalid("message_id is required")
	}
	st := strings.ToLower(strings.TrimSpace(in.Status))
	switch st {
	case "sent", "server_ack", "ack":
		st = "sent"
	case "delivered", "delivery_ack", "received":
		st = "delivered"
	case "read", "played", "seen":
		st = "read"
	default:
		return InboundResult{}, invalid("status is sent, delivered or read")
	}
	at := now
	if t := inboundTime(in.Timestamp); t.Valid {
		at = t.Time
	}
	out := InboundResult{OK: true, Handled: "updated"}
	err := s.inTx(ctx, func(q *db.Queries) error {
		m, err := q.SetMessageDelivery(ctx, db.SetMessageDeliveryParams{Status: st, At: pgtype.Timestamptz{Time: at, Valid: true}, WaMessageID: in.MessageID})
		if errors.Is(err, pgx.ErrNoRows) {
			out.Handled = "unknown"
			return nil
		} else if err != nil {
			return err
		}
		if m.Kind != "chat" || !m.CustomerID.Valid || !m.ExhibitionID.Valid || st == "sent" {
			return nil
		}
		e, err := q.GetExhibition(ctx, m.ExhibitionID.Int64)
		if err != nil {
			return err
		}
		if !e.FollowupOn || (e.FollowupTrigger == "read" && st != "read") || !s.chatOpen(e, now) {
			return nil
		}
		if _, err := q.GetOpenChat(ctx, m.CustomerID.Int64); errors.Is(err, pgx.ErrNoRows) {
			return nil // answered already
		} else if err != nil {
			return err
		}
		if sent, err := q.FollowUpSent(ctx, db.FollowUpSentParams{CustomerID: m.CustomerID, ExhibitionID: e.ID}); err != nil || sent {
			return err
		}
		due := now.Add(time.Duration(e.FollowupWaitMinutes) * time.Minute)
		out.Handled = "follow_up"
		return q.PlanFollowUp(ctx, db.PlanFollowUpParams{
			ExhibitionID: e.ID, CustomerID: m.CustomerID.Int64,
			Since: pgtype.Timestamptz{Time: now, Valid: true}, DueAt: pgtype.Timestamptz{Time: due, Valid: true},
		})
	})
	return out, err
}

// QueueDueFollowUps queues the follow-ups whose wait is over, for visitors whose chat still waits on an
// answer, who have not written since, have not asked for no messages and have had none from this
// exhibition yet. The send loop calls it before each send.
func (s *Service) QueueDueFollowUps(ctx context.Context, now time.Time) (int, error) {
	n := 0
	err := s.inTx(ctx, func(q *db.Queries) error {
		due, err := q.TakeDueFollowUps(ctx)
		if err != nil {
			return err
		}
		for _, f := range due {
			e, err := q.GetExhibition(ctx, f.ExhibitionID)
			if err != nil {
				return err
			}
			c, err := q.GetCustomer(ctx, f.CustomerID)
			if err != nil {
				return err
			}
			cid := pgtype.Int8{Int64: c.ID, Valid: true}
			if !e.FollowupOn || !s.chatOpen(e, now) || c.WhatsappOptOut {
				continue
			}
			if _, err := q.GetOpenChat(ctx, c.ID); errors.Is(err, pgx.ErrNoRows) {
				continue
			} else if err != nil {
				return err
			}
			wrote, err := q.WroteSince(ctx, db.WroteSinceParams{CustomerID: cid, Since: f.Since})
			if err != nil {
				return err
			}
			sent, err := q.FollowUpSent(ctx, db.FollowUpSentParams{CustomerID: cid, ExhibitionID: e.ID})
			if err != nil {
				return err
			}
			if wrote || sent {
				continue
			}
			text := e.FollowupTemplate
			if text == "" {
				text = builtInFollowUp
			}
			if err := s.queueChatKind(ctx, q, c, e, text, "follow_up"); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, err
}
