package chatbot

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// ConversationView is one conversation as the admin screen lists it.
type ConversationView struct {
	ID        int64          `json:"id"`
	FlowID    int64          `json:"flow_id"`
	FlowName  string         `json:"flow_name"`
	Number    string         `json:"number"`
	Name      string         `json:"name"` // the WhatsApp name of the latest message that gave one
	Status    string         `json:"status"`
	NodeID    string         `json:"node_id"`
	Test      bool           `json:"test"`
	Vars      map[string]any `json:"vars"`
	LastText  string         `json:"last_text"` // the latest message either way
	StartedAt time.Time      `json:"started_at"`
	UpdatedAt time.Time      `json:"updated_at"`
}

// ChatLine is one message of a chat. From is visitor, bot or staff (typed on the stall phone).
type ChatLine struct {
	From string    `json:"from"`
	Kind string    `json:"kind"` // the bot's kind of message: question, retry, media and so on
	Text string    `json:"text"` // empty for a visitor's picture or voice note
	At   time.Time `json:"at"`
	// Delivery is the bot's message only: empty while it waits to be sent, then failed, sent, delivered
	// or read.
	Delivery string `json:"delivery"`
}

// ConversationDetail is one conversation with its messages, oldest first.
type ConversationDetail struct {
	ConversationView
	Lines []ChatLine `json:"lines"`
}

const maxChatLines = 500 // the newest messages of one chat that are shown

// A copy of the host's own message reported back by the WhatsApp server (handled own) is not a line of
// the chat: the bot's messages are listed once, from chatbot_messages.
const convSelect = `SELECT c.id, c.flow_id, f.name, c.number, COALESCE(n.sender_name, ''), c.status, c.node_id, c.test, c.vars,
		COALESCE(l.body, ''), c.started_at, c.updated_at
	FROM chatbot_conversations c
	JOIN chatbot_flows f ON f.id = c.flow_id
	LEFT JOIN LATERAL (SELECT sender_name FROM chatbot_inbound WHERE number = c.number AND direction = 'in' AND sender_name <> ''
		ORDER BY received_at DESC LIMIT 1) n ON true
	LEFT JOIN LATERAL (SELECT body FROM (
			(SELECT body, received_at AS at, 0 AS side FROM chatbot_inbound WHERE conversation_id = c.id AND handled <> 'own' ORDER BY id DESC LIMIT 1)
			UNION ALL
			(SELECT body, created_at, 1 FROM chatbot_messages WHERE conversation_id = c.id ORDER BY id DESC LIMIT 1)
		) m ORDER BY at DESC, side DESC LIMIT 1) l ON true `

func scanConversation(r pgx.Row) (ConversationView, error) {
	var c ConversationView
	var vars []byte
	if err := r.Scan(&c.ID, &c.FlowID, &c.FlowName, &c.Number, &c.Name, &c.Status, &c.NodeID, &c.Test, &vars, &c.LastText,
		&c.StartedAt, &c.UpdatedAt); err != nil {
		return c, err
	}
	_ = json.Unmarshal(vars, &c.Vars)
	c.LastText = clip(c.LastText, 200)
	return c, nil
}

// ListConversations answers the latest 100 conversations of a flow (flowID 0: of every flow), only those
// with the status given, if any (paused lists the chats waiting for a person).
func (e *Engine) ListConversations(ctx context.Context, flowID int64, status string) ([]ConversationView, error) {
	rows, err := e.pool().Query(ctx, convSelect+`WHERE ($1 = 0 OR c.flow_id = $1) AND ($2 = '' OR c.status = $2)
		ORDER BY c.updated_at DESC, c.id DESC LIMIT 100`, flowID, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ConversationView{}
	for rows.Next() {
		c, err := scanConversation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetConversation answers one conversation with its messages.
func (e *Engine) GetConversation(ctx context.Context, id int64) (ConversationDetail, error) {
	c, err := scanConversation(e.pool().QueryRow(ctx, convSelect+`WHERE c.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return ConversationDetail{}, ErrNotFound
	} else if err != nil {
		return ConversationDetail{}, err
	}
	// Messages of one webhook call share its time: what the visitor wrote comes before the bot's answer.
	rows, err := e.pool().Query(ctx, `SELECT who, kind, body, at, delivery FROM (
			SELECT CASE direction WHEN 'in' THEN 'visitor' ELSE 'staff' END AS who, '' AS kind, body, received_at AS at, '' AS delivery,
				0 AS side, id FROM chatbot_inbound WHERE conversation_id = $1 AND handled <> 'own'
			UNION ALL
			SELECT 'bot', kind, body, created_at, delivery, 1, id FROM chatbot_messages WHERE conversation_id = $1
			ORDER BY at DESC, side DESC, id DESC LIMIT $2
		) m ORDER BY at, side, id`, id, maxChatLines)
	if err != nil {
		return ConversationDetail{}, err
	}
	defer rows.Close()
	out := ConversationDetail{ConversationView: c, Lines: []ChatLine{}}
	for rows.Next() {
		var l ChatLine
		if err := rows.Scan(&l.From, &l.Kind, &l.Text, &l.At, &l.Delivery); err != nil {
			return ConversationDetail{}, err
		}
		out.Lines = append(out.Lines, l)
	}
	return out, rows.Err()
}

// HiddenSender is someone who wrote while WhatsApp gives only a hidden id for them, no phone number: the
// bot cannot answer, so a person does from the stall phone.
type HiddenSender struct {
	LID  string    `json:"lid"`
	Name string    `json:"name"`
	Text string    `json:"text"` // their latest message
	At   time.Time `json:"at"`
}

// HiddenSenders answers those of the last 7 days who still have no number and were not answered from the
// stall phone since they wrote, newest first.
func (e *Engine) HiddenSenders(ctx context.Context) ([]HiddenSender, error) {
	rows, err := e.pool().Query(ctx, `SELECT lid, sender_name, body, received_at FROM (
			SELECT DISTINCT ON (lid) lid, sender_name, body, received_at, direction FROM chatbot_inbound i
			WHERE number = '' AND received_at > now() - interval '7 days'
				AND NOT EXISTS (SELECT 1 FROM chatbot_inbound k WHERE k.lid = i.lid AND k.number <> '')
			ORDER BY lid, id DESC
		) m WHERE direction = 'in' ORDER BY received_at DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[HiddenSender])
	if out == nil {
		out = []HiddenSender{}
	}
	return out, err
}
