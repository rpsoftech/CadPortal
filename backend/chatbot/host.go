package chatbot

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Conv is what the host is told about the conversation a call is for. Every call gets the module's
// transaction, so the host's own writes commit or roll back with the module's.
type Conv struct {
	FlowID     int64
	FlowKey    string // the host's own name for what the flow belongs to, such as exhibition:12
	Number     string // digits with the country code
	SenderName string // the WhatsApp name of the latest incoming message, if any
	ContactRef string // the host's id for the person, once known
	Vars       map[string]string
}

// Contact is what the host knows of a number: its own id for the person, the fields a question can
// fill (empty when unknown) and whether they asked for no messages.
type Contact struct {
	Ref      string
	Fields   map[string]string
	OptedOut bool
}

// Host is everything the module needs from the program it is part of. The module never reads or
// writes the host's tables itself.
type Host interface {
	// Catalog lists the fields, checks, actions and picture sources flows can use.
	Catalog() Catalog
	// CheckText reports a tag in a text the host does not know.
	CheckText(text string) error
	// Contact finds the person a number belongs to.
	Contact(ctx context.Context, tx pgx.Tx, number string) (Contact, bool, error)
	// Check answers a named check, such as known_customer, with one of its outcomes.
	Check(ctx context.Context, tx pgx.Tx, c Conv, call string, args map[string]string) (string, error)
	// Action does something named, such as start_visit, and answers one of its outcomes and, when it
	// makes or finds the person, their id.
	Action(ctx context.Context, tx pgx.Tx, c Conv, call string, args map[string]string) (outcome, contactRef string, err error)
	// SaveField saves an answer into the person's field.
	SaveField(ctx context.Context, tx pgx.Tx, c Conv, field, value string) error
	// Render fills the host's own tags in a text.
	Render(ctx context.Context, tx pgx.Tx, c Conv, text string) string
	// Queue sends a text through the host's send queue. After sending, the host calls
	// Engine.MessageSent with ref and WhatsApp's id for the message.
	Queue(ctx context.Context, tx pgx.Tx, c Conv, text, ref string) error
	// QueueMedia sends pictures by their web addresses, the caption with the first, through the host's
	// send queue, like Queue.
	QueueMedia(ctx context.Context, tx pgx.Tx, c Conv, urls []string, caption, ref string) error
	// OptOut records that the number asked for no messages, or takes it back.
	OptOut(ctx context.Context, tx pgx.Tx, number string, out bool) error
	// Handoff tells staff that a chat needs a person (reason says why); the bot stays quiet in it until
	// Engine.HandBack.
	Handoff(ctx context.Context, tx pgx.Tx, c Conv, reason string) error
	// IsOwnMessage says whether an outgoing message the WhatsApp server reports was sent by the host
	// itself (a welcome, an order slip), not typed by a person at the stall.
	IsOwnMessage(ctx context.Context, tx pgx.Tx, number, messageID, text string) (bool, error)
	// AnsweredSince says whether the host itself sent the number anything since the given time.
	AnsweredSince(ctx context.Context, tx pgx.Tx, number string, since time.Time) (bool, error)
}

// ButtonSender is a host that can send a question's choices as WhatsApp buttons. A host without it, or
// whose QueueButtons answers false, gets the choices as numbered lines. A tap comes back as an incoming
// message holding the choice's label or id.
type ButtonSender interface {
	QueueButtons(ctx context.Context, tx pgx.Tx, c Conv, text string, options []Option, ref string) (sent bool, err error)
}
