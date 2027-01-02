package chatbot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Engine runs flows. Pool is the database the module's tables live in; Host is the program the
// module is part of; Key keeps the API steps' secrets.
type Engine struct {
	Pool *pgxpool.Pool
	Host Host
	Key  []byte
	// HTTP calls API steps; nil uses a client that follows no redirects and reaches only public addresses.
	HTTP *http.Client

	hooksOnce, adminOnce sync.Once
	hooks, admin         http.Handler
	slotsOnce            sync.Once
	apiSlots             chan struct{}
	turns                turns
}

const maxAPICalls = 4 // API steps that may wait on an outside server at the same time

func (e *Engine) slots() chan struct{} {
	e.slotsOnce.Do(func() { e.apiSlots = make(chan struct{}, maxAPICalls) })
	return e.apiSlots
}

func (e *Engine) pool() *pgxpool.Pool { return e.Pool }

func (e *Engine) tx(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := e.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Message is one message as the WhatsApp server sends it to a webhook.
type Message struct {
	MessageID string `json:"message_id"`
	From      string `json:"from"` // the sender of a message to the stall number
	To        string `json:"to"`   // the receiver of a message the stall number sent
	Name      string `json:"name"`
	Text      string `json:"text"`
	// LID is WhatsApp's hidden id of the other person (123...@lid). It is all there is when WhatsApp does
	// not give the phone number: From or To is then empty.
	LID     string `json:"lid"`
	GroupID string `json:"group_id"` // the group it was written in; empty in a chat with one person
	FromMe  bool   `json:"from_me"`  // sent by hand from the stall number
	// Timestamp is Unix seconds or an RFC 3339 time; either may come as a JSON number or string.
	Timestamp any `json:"timestamp"`
}

// Result says what the module did with a webhook call: started, answer, retry, asked, done, handoff,
// paused, opted_out, auto_reply, ignored, no_number, outgoing, own, taken_over, updated, follow_up,
// unknown or duplicate.
type Result struct {
	OK      bool   `json:"ok"`
	Handled string `json:"handled"`
}

// Status is one status of a sent message as the WhatsApp server reports it.
type Status struct {
	MessageID string `json:"message_id"`
	Status    string `json:"status"`
	Timestamp any    `json:"timestamp"`
}

const (
	maxSteps      = 60               // steps one message may run before the flow is stopped as a loop
	chatExpiry    = 72 * time.Hour   // a conversation untouched this long is over
	autoReplyGap  = 24 * time.Hour   // at most one auto-reply a day to a number
	ownEchoWindow = 15 * time.Minute // an outgoing copy of a bot message within this long is the bot's own
	stepRetries   = 2                // wrong answers before a question's invalid edge
)

var stopRE = regexp.MustCompile(`(?i)^\s*(stop|unsubscribe)[.!\s]*$`)

// number takes "919876543210", "+91 98765 43210" or "919876543210@s.whatsapp.net".
func number(raw string) (string, error) {
	raw, _, _ = strings.Cut(deviceRE.ReplaceAllString(strings.TrimSpace(raw), "@"), "@")
	var b strings.Builder
	for _, r := range raw {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	d := strings.TrimLeft(b.String(), "0")
	if len(d) < 8 || len(d) > 15 {
		return "", invalidf("the number needs its country code, like 919876543210")
	}
	return d, nil
}

// deviceRE is the device of a WhatsApp address (919876543210:12@s.whatsapp.net), no part of the number.
var deviceRE = regexp.MustCompile(`:[0-9]+@`)

var lidRE = regexp.MustCompile(`^[0-9]{1,30}@lid$`)

// other finds who a message is with: their number, or only their LID when no number is known. A LID is
// digits too, so it is never read as a number: that could be a stranger's.
func other(ctx context.Context, tx querier, addr, rawLID string) (num, lid string, err error) {
	addr = deviceRE.ReplaceAllString(strings.TrimSpace(addr), "@")
	lid = deviceRE.ReplaceAllString(strings.ToLower(strings.TrimSpace(rawLID)), "@")
	if a := strings.ToLower(addr); strings.HasSuffix(a, "@lid") {
		addr, lid = "", a
	}
	if !lidRE.MatchString(lid) {
		lid = ""
	}
	if addr != "" || lid == "" {
		num, err = number(addr)
		return num, lid, err
	}
	// An earlier message may have carried both.
	err = tx.QueryRow(ctx, `SELECT number FROM chatbot_inbound WHERE lid = $1 AND number <> '' ORDER BY id DESC LIMIT 1`, lid).Scan(&num)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return num, lid, err
}

func isGroup(addr string) bool {
	a := strings.ToLower(addr)
	return strings.HasSuffix(a, "@g.us") || strings.Contains(a, "@broadcast") || strings.HasSuffix(a, "@newsletter")
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

func msgTime(v any) *time.Time {
	var t time.Time
	switch x := v.(type) {
	case float64:
		if x > 0 {
			t = time.Unix(int64(x), 0)
		}
	case string:
		x = strings.TrimSpace(x)
		if n, err := strconv.ParseInt(x, 10, 64); err == nil && n > 0 {
			t = time.Unix(n, 0)
		} else if ts, err := time.Parse(time.RFC3339, x); err == nil {
			t = ts
		}
	}
	if t.IsZero() {
		return nil
	}
	return &t
}

// conversation is a conversation's row, held while one message is handled.
type conversation struct {
	ID           int64
	FlowID       int64
	Number       string
	ContactRef   string
	Status       string
	NodeID       string
	Tries        int
	Vars         map[string]any
	FollowUpSent bool
	Test         bool
	UpdatedAt    time.Time
}

func loadConv(ctx context.Context, tx pgx.Tx, where string, arg any) (*conversation, error) {
	var c conversation
	var vars []byte
	err := tx.QueryRow(ctx, `SELECT id, flow_id, number, contact_ref, status, node_id, tries, vars, followup_sent, test, updated_at
		FROM chatbot_conversations WHERE `+where+` FOR UPDATE`, arg).
		Scan(&c.ID, &c.FlowID, &c.Number, &c.ContactRef, &c.Status, &c.NodeID, &c.Tries, &vars, &c.FollowUpSent, &c.Test, &c.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(vars, &c.Vars); err != nil || c.Vars == nil {
		c.Vars = map[string]any{}
	}
	return &c, nil
}

func (c *conversation) save(ctx context.Context, tx pgx.Tx) error {
	vars, err := json.Marshal(c.Vars)
	if err != nil {
		return fmt.Errorf("the chat's values: %w", err)
	}
	_, err = tx.Exec(ctx, `UPDATE chatbot_conversations SET contact_ref = $2, status = $3, node_id = $4, tries = $5,
		vars = $6, followup_sent = $7, updated_at = now() WHERE id = $1`,
		c.ID, c.ContactRef, c.Status, c.NodeID, c.Tries, vars, c.FollowUpSent)
	return err
}

// activeConv is the number's open conversation (active or handed to staff), or nil. One left untouched
// for three days is closed first.
func activeConv(ctx context.Context, tx pgx.Tx, num string, now time.Time) (*conversation, error) {
	c, err := loadConv(ctx, tx, `number = $1 AND status IN ('active', 'paused')`, num)
	if err != nil || c == nil {
		return c, err
	}
	if now.Sub(c.UpdatedAt) > chatExpiry {
		c.Status = "done"
		if err := c.save(ctx, tx); err != nil {
			return nil, err
		}
		_, err := tx.Exec(ctx, `DELETE FROM chatbot_timers WHERE conversation_id = $1`, c.ID)
		return nil, err
	}
	return c, nil
}

// runnable says whether a flow answers this number now: switched on (or the number is one of its test
// numbers) and within its days in its time zone.
func runnable(f Flow, num string, now time.Time) (ok, test bool) {
	if !f.On {
		for _, t := range f.Graph.Settings.TestNumbers {
			if t == num {
				test = true
			}
		}
		if !test {
			return false, false
		}
	}
	if f.StartsOn == "" {
		return true, test
	}
	loc, err := time.LoadLocation(f.TZ)
	if err != nil {
		loc = time.UTC
	}
	today := now.In(loc).Format(dateLayout)
	end, err := time.Parse(dateLayout, f.EndsOn)
	if err != nil {
		return false, false
	}
	last := end.AddDate(0, 0, f.ExtraDays).Format(dateLayout)
	return today >= f.StartsOn && today <= last, test
}

// way is how a message enters a flow.
type way struct {
	flow    Flow
	node    string
	restart bool
	test    bool
	code    bool // by a flow's code, not a pattern or any message
}

func wordMatch(text, code string) bool {
	if code == "" {
		return false
	}
	re, err := regexp.Compile(`(?i)(^|[^A-Za-z0-9_-])` + regexp.QuoteMeta(code) + `($|[^A-Za-z0-9_-])`)
	return err == nil && re.MatchString(text)
}

// findWay finds the flow a message enters: a code first, then a pattern, then a flow that takes any
// message (only when the number has no open conversation).
func (e *Engine) findWay(ctx context.Context, tx pgx.Tx, num, text string, now time.Time, hasConv bool) (*way, error) {
	rows, err := tx.Query(ctx, `SELECT `+flowCols+` FROM chatbot_flows ORDER BY id`)
	if err != nil {
		return nil, err
	}
	var flows []Flow
	for rows.Next() {
		f, err := scanFlow(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		flows = append(flows, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, pass := range []string{"code", "regex", "any"} {
		if pass == "any" && hasConv {
			break
		}
		for _, f := range flows {
			ok, test := runnable(f, num, now)
			if !ok {
				continue
			}
			match := func(m, v string) bool {
				switch m {
				case "code":
					return wordMatch(text, v)
				case "regex":
					re, err := regexp.Compile(v)
					return v != "" && err == nil && re.MatchString(text)
				case "any":
					return true
				}
				return false
			}
			if pass == "code" && match("code", f.TriggerCode) {
				return &way{flow: f, node: f.Graph.Start, restart: true, test: test, code: true}, nil
			}
			if pass == "regex" && f.TriggerPattern != "" && match("regex", f.TriggerPattern) {
				return &way{flow: f, node: f.Graph.Start, restart: true, test: test}, nil
			}
			for _, en := range f.Graph.Entries {
				if en.Match == pass && match(en.Match, en.Value) {
					return &way{flow: f, node: en.Node, restart: en.Restart, test: test, code: pass == "code"}, nil
				}
			}
		}
	}
	return nil, nil
}

// Incoming handles a message to the stall number.
func (e *Engine) Incoming(ctx context.Context, in Message, now time.Time) (Result, error) {
	in.MessageID = strings.TrimSpace(in.MessageID)
	if in.MessageID == "" || len(in.MessageID) > 200 {
		return Result{}, invalidf("message_id is required")
	}
	if in.GroupID != "" || in.FromMe || isGroup(in.From) {
		return Result{OK: true, Handled: "ignored"}, nil
	}
	text := clip(in.Text, 4000)
	name := clip(strings.TrimSpace(in.Name), 120)
	out := Result{OK: true}
	// An API step is asked outside the transaction, so the number's lock is not held all the way: this
	// turn keeps the next message, and the timers, of the same person waiting until this one is done.
	who, lid, err := other(ctx, e.pool(), in.From, in.LID)
	if errors.Is(err, ErrInvalid) {
		return Result{}, invalidf("from: the sender's number with its country code, like 919876543210, or a lid")
	} else if err != nil {
		return Result{}, err
	}
	if who == "" {
		who = lid
	}
	done, err := e.turns.wait(ctx, who)
	if err != nil {
		return Result{}, err
	}
	defer done()
	err = e.txAPI(ctx, func(tx pgx.Tx, calls *apiCalls) error {
		num, lid, err := other(ctx, tx, in.From, in.LID)
		if err != nil {
			return err
		}
		if err := lockNumber(ctx, tx, num, lid); err != nil {
			return err
		}
		var inID int64
		err = tx.QueryRow(ctx, `INSERT INTO chatbot_inbound (message_id, direction, number, lid, sender_name, body, sent_at)
			VALUES ($1, 'in', $2, $3, $4, $5, $6) ON CONFLICT (message_id) DO NOTHING RETURNING id`,
			in.MessageID, num, lid, name, text, msgTime(in.Timestamp)).Scan(&inID)
		if errors.Is(err, pgx.ErrNoRows) {
			out.Handled = "duplicate"
			return nil
		} else if err != nil {
			return err
		}
		if num == "" {
			// Nobody the bot can answer: it waits on the Chats screen for a person with the stall phone.
			out.Handled = "no_number"
			_, err = tx.Exec(ctx, `UPDATE chatbot_inbound SET handled = $2 WHERE id = $1`, inID, out.Handled)
			return err
		}
		r := &run{e: e, tx: tx, ctx: ctx, now: now, number: num, sender: name, text: text, calls: calls}
		handled, err := r.incoming()
		if err != nil {
			return err
		}
		out.Handled = handled
		var convID *int64
		if r.conv != nil {
			convID = &r.conv.ID
		}
		_, err = tx.Exec(ctx, `UPDATE chatbot_inbound SET handled = $2, conversation_id = $3 WHERE id = $1`, inID, handled, convID)
		return err
	})
	return out, err
}

// lockNumber makes the messages of one number wait for each other, so two sent together (the code, then
// "hello") are handled one after the other in the same chat. The lid counts only when no number is known:
// the same person's messages may come with it or without.
func lockNumber(ctx context.Context, tx pgx.Tx, num, lid string) error {
	if num == "" {
		num = lid
	}
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('chatbot:' || $1, 0))`, num)
	return err
}

// run is the work on one message (or one timer) inside one transaction.
type run struct {
	e        *Engine
	tx       pgx.Tx
	ctx      context.Context
	now      time.Time
	number   string
	sender   string
	text     string
	flow     Flow
	conv     *conversation
	contact  Contact
	optOut   bool
	lastStep int64
	calls    *apiCalls // the answers of API steps asked so far
}

func (r *run) hostConv() Conv {
	c := Conv{Number: r.number, SenderName: r.sender}
	if r.conv != nil {
		c.FlowID, c.ContactRef = r.conv.FlowID, r.conv.ContactRef
		c.Vars = map[string]string{}
		for k, v := range r.conv.Vars {
			if !strings.HasPrefix(k, "_") {
				c.Vars[k] = text(v)
			}
		}
	}
	c.FlowKey = r.flow.Key
	return c
}

func (r *run) loadContact() error {
	if r.e.Host == nil {
		return nil
	}
	c, ok, err := r.e.Host.Contact(r.ctx, r.tx, r.number)
	if err != nil {
		return err
	}
	if !ok {
		c = Contact{Fields: map[string]string{}}
	}
	if c.Fields == nil {
		c.Fields = map[string]string{}
	}
	r.contact = c
	if r.conv != nil && c.Ref != "" && r.conv.ContactRef == "" {
		r.conv.ContactRef = c.Ref
	}
	var optedOut bool
	if err := r.tx.QueryRow(r.ctx, `SELECT EXISTS (SELECT 1 FROM chatbot_optouts WHERE number = $1)`, r.number).Scan(&optedOut); err != nil {
		return err
	}
	r.optOut = optedOut || c.OptedOut
	return nil
}

func (r *run) clearTimers(kinds ...string) error {
	if r.conv == nil {
		return nil
	}
	_, err := r.tx.Exec(r.ctx, `DELETE FROM chatbot_timers WHERE conversation_id = $1 AND kind = ANY($2)`, r.conv.ID, kinds)
	return err
}

func (r *run) setTimer(kind, node string, after time.Duration) error {
	// since is the database's time, the same clock the person's messages are stamped with, so the message
	// that led here never counts as writing after it.
	_, err := r.tx.Exec(r.ctx, `INSERT INTO chatbot_timers (conversation_id, kind, node_id, since, due_at) VALUES ($1, $2, $3, now(), $4)
		ON CONFLICT (conversation_id, kind) DO UPDATE SET node_id = EXCLUDED.node_id, since = EXCLUDED.since, due_at = EXCLUDED.due_at`,
		r.conv.ID, kind, node, r.now.Add(after))
	return err
}

func (r *run) incoming() (string, error) {
	if err := r.loadContact(); err != nil {
		return "", err
	}
	conv, err := activeConv(r.ctx, r.tx, r.number, r.now)
	if err != nil {
		return "", err
	}
	r.conv = conv
	// They wrote: whatever waited on their silence is not needed.
	if err := r.clearTimers("follow_up", "idle", "idle_end"); err != nil {
		return "", err
	}
	if stopRE.MatchString(r.text) {
		return "opted_out", r.stop()
	}
	if conv != nil && conv.Status == "paused" {
		return "paused", r.finish() // staff have this chat; saved, so it counts as in use
	}
	w, err := r.e.findWay(r.ctx, r.tx, r.number, r.text, r.now, conv != nil)
	if err != nil {
		return "", err
	}
	if w != nil && r.optOut && !w.code {
		w = nil // after STOP only a flow's code starts the messages again
	}
	if w != nil && !(conv != nil && conv.FlowID == w.flow.ID && !w.restart) {
		return r.start(*w)
	}
	if conv != nil {
		f, err := r.e.flowIn(r.ctx, r.tx, conv.FlowID)
		if err != nil {
			return "", err
		}
		r.flow = f
		if ok, _ := runnable(f, r.number, r.now); !ok {
			r.conv.Status = "done"
			if err := r.finish(); err != nil {
				return "", err
			}
			r.conv = nil
			return r.ordinary()
		}
		if f.Graph.Settings.wantsHandoff(r.text) {
			return "handoff", r.handoff(f.Graph.Settings.HandoffText, "asked for a person")
		}
		h, err := r.answer()
		if err != nil {
			return "", err
		}
		return h, r.finish()
	}
	return r.ordinary()
}

func (e *Engine) flowIn(ctx context.Context, tx pgx.Tx, id int64) (Flow, error) {
	f, err := scanFlow(tx.QueryRow(ctx, `SELECT `+flowCols+` FROM chatbot_flows WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Flow{}, ErrNotFound
	}
	return f, err
}

// stop records STOP: no more messages to the number until they enter a flow again.
func (r *run) stop() error {
	if _, err := r.tx.Exec(r.ctx, `INSERT INTO chatbot_optouts (number) VALUES ($1) ON CONFLICT (number) DO UPDATE SET at = now()`, r.number); err != nil {
		return err
	}
	if _, err := r.tx.Exec(r.ctx, `DELETE FROM chatbot_autoreply WHERE number = $1`, r.number); err != nil {
		return err
	}
	if r.e.Host != nil {
		if err := r.e.Host.OptOut(r.ctx, r.tx, r.number, true); err != nil {
			return err
		}
	}
	if r.conv != nil {
		r.conv.Status = "stopped"
		return r.finish()
	}
	return nil
}

func (r *run) start(w way) (string, error) {
	if r.conv != nil {
		r.conv.Status = "done"
		if err := r.finish(); err != nil {
			return "", err
		}
	}
	// Writing a flow's code is asking to hear from the stall again.
	if r.optOut {
		if _, err := r.tx.Exec(r.ctx, `DELETE FROM chatbot_optouts WHERE number = $1`, r.number); err != nil {
			return "", err
		}
		if r.e.Host != nil {
			if err := r.e.Host.OptOut(r.ctx, r.tx, r.number, false); err != nil {
				return "", err
			}
		}
		r.optOut = false
	}
	var id int64
	if err := r.tx.QueryRow(r.ctx, `INSERT INTO chatbot_conversations (flow_id, number, contact_ref, test) VALUES ($1, $2, $3, $4) RETURNING id`,
		w.flow.ID, r.number, r.contact.Ref, w.test).Scan(&id); err != nil {
		return "", err
	}
	r.flow = w.flow
	r.conv = &conversation{ID: id, FlowID: w.flow.ID, Number: r.number, ContactRef: r.contact.Ref, Status: "active", Vars: map[string]any{}, Test: w.test}
	if _, err := r.walk(w.node); err != nil {
		return "", err
	}
	return "started", r.finish()
}

// finish saves the conversation and drops the timers of one that ended.
func (r *run) finish() error {
	if r.conv == nil {
		return nil
	}
	if r.conv.Status != "active" && r.conv.Status != "paused" {
		if err := r.clearTimers("follow_up", "timeout", "idle", "idle_end"); err != nil {
			return err
		}
	}
	return r.conv.save(r.ctx, r.tx)
}

// ordinary is a message outside any flow: an auto-reply waits for it, if switched on.
func (r *run) ordinary() (string, error) {
	st, err := loadSettings(r.ctx, r.tx)
	if err != nil {
		return "", err
	}
	if !st.autoOn || r.optOut {
		return "ignored", nil
	}
	// since is the database's time, as the messages it is compared with are stamped.
	_, err = r.tx.Exec(r.ctx, `INSERT INTO chatbot_autoreply (number, since, due_at) VALUES ($1, now(), $2) ON CONFLICT (number) DO NOTHING`,
		r.number, r.now.Add(time.Duration(st.wait())*time.Second))
	return "auto_reply", err
}

// value is what a tag or a rule reads: text, answer.<var>, var.<name>, contact.<field>, item.<key>.
func (r *run) value(key string) string {
	switch {
	case key == "text":
		return r.text
	case strings.HasPrefix(key, "contact."):
		return r.contact.Fields[strings.TrimPrefix(key, "contact.")]
	case r.conv != nil:
		return text(r.conv.Vars[key])
	}
	return ""
}

func (r *run) render(s string) string {
	s = fillOwnTags(s, r.value)
	if r.e.Host != nil {
		s = r.e.Host.Render(r.ctx, r.tx, r.hostConv(), s)
	}
	return strings.TrimSpace(s)
}

// send queues one text through the host, logged for statuses. Nothing goes to a number that sent STOP.
func (r *run) send(kind, node, body string) error {
	body = r.render(body)
	if body == "" || r.optOut || r.e.Host == nil {
		return nil
	}
	ref, err := r.logMessage(kind, node, body)
	if err != nil {
		return err
	}
	return r.e.Host.Queue(r.ctx, r.tx, r.hostConv(), body, ref)
}

func (r *run) logMessage(kind, node, body string) (string, error) {
	var convID *int64
	if r.conv != nil {
		convID = &r.conv.ID
	}
	var id int64
	err := r.tx.QueryRow(r.ctx, `INSERT INTO chatbot_messages (conversation_id, node_id, number, kind, body) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		convID, node, r.number, kind, body).Scan(&id)
	return "cb:" + strconv.FormatInt(id, 10), err
}

// ask sends a question with its menu: as buttons where the host can, else as numbered lines.
func (r *run) ask(kind string, n Node, body string) error {
	if r.optOut || r.e.Host == nil {
		return nil
	}
	if n.Buttons && len(n.Options) > 0 {
		if bs, ok := r.e.Host.(ButtonSender); ok {
			rendered := r.render(body)
			ref, err := r.logMessage(kind, n.ID, rendered)
			if err != nil {
				return err
			}
			opts := make([]Option, len(n.Options))
			for i, o := range n.Options {
				o.Label = r.render(o.Label)
				opts[i] = o
			}
			sent, err := bs.QueueButtons(r.ctx, r.tx, r.hostConv(), rendered, opts, ref)
			if err != nil || sent {
				return err
			}
			// No buttons on this host yet: the same message as numbered lines.
			_, err = r.tx.Exec(r.ctx, `UPDATE chatbot_messages SET body = $2 WHERE id = $1`,
				strings.TrimPrefix(ref, "cb:"), r.render(n.menu(body)))
			if err != nil {
				return err
			}
			return r.e.Host.Queue(r.ctx, r.tx, r.hostConv(), r.render(n.menu(body)), ref)
		}
	}
	return r.send(kind, n.ID, n.menu(body))
}

// walk runs steps from id until one waits for the person, hands the chat to staff, or the flow ends.
func (r *run) walk(id string) (string, error) {
	g := r.flow.Graph
	for step := 0; step < maxSteps; step++ {
		if id == "" {
			r.conv.Status, r.conv.NodeID = "done", ""
			return "done", nil
		}
		n, ok := g.Node(id)
		if !ok {
			r.conv.Status, r.conv.NodeID = "done", ""
			return "done", nil
		}
		if err := r.logStep(n.ID); err != nil {
			return "", err
		}
		switch n.Type {
		case NodeMessage:
			if err := r.send("message", n.ID, n.Text); err != nil {
				return "", err
			}
			id = r.take(n.ID, WhenNext)
		case NodeQuestion:
			if n.SkipIfKnown && strings.TrimSpace(r.contact.Fields[n.SaveTo]) != "" {
				r.conv.Vars["answer."+n.varName()] = r.contact.Fields[n.SaveTo]
				id = r.take(n.ID, "known")
				continue
			}
			r.conv.NodeID, r.conv.Tries, r.conv.Status = n.ID, 0, "active"
			if err := r.ask("question", n, n.Text); err != nil {
				return "", err
			}
			// An earlier question's follow-up must not stand in the way of this one's.
			if err := r.clearTimers("follow_up", "timeout", "idle", "idle_end"); err != nil {
				return "", err
			}
			if err := r.limitTime(n); err != nil {
				return "", err
			}
			if err := r.watchIdle(n); err != nil {
				return "", err
			}
			r.branch("asked", "")
			return "asked", nil
		case NodeCondition:
			when := WhenNext
			for _, rule := range n.Rules {
				if rule.holds(r.value) {
					when = rule.ID
					break
				}
			}
			id = r.take(n.ID, when)
		case NodeCheck:
			outcome, err := r.e.Host.Check(r.ctx, r.tx, r.hostConv(), n.Call, r.args(n.Args))
			if err != nil {
				return "", err
			}
			id = r.take(n.ID, outcome)
		case NodeAction:
			outcome, ref, err := r.e.Host.Action(r.ctx, r.tx, r.hostConv(), n.Call, r.args(n.Args))
			if err != nil {
				return "", err
			}
			if ref != "" {
				r.conv.ContactRef = ref
			}
			if err := r.loadContact(); err != nil {
				return "", err
			}
			id = r.take(n.ID, outcome)
		case NodeAPI:
			outcome := "ok"
			vals, err := r.callAPI(*n.API)
			var ask *needAPI
			if errors.As(err, &ask) {
				return "", err // asked outside the transaction, which then runs again
			} else if err != nil {
				outcome = "error"
				r.conv.Vars["var._error"] = clip(err.Error(), 300)
			}
			for k, v := range vals {
				r.conv.Vars["var."+k] = v
			}
			id = r.take(n.ID, outcome)
		case NodeMedia:
			urls := list(r.conv.Vars[n.Media.List])
			var keep []string
			for _, u := range urls {
				if publicURL(u) {
					keep = append(keep, u)
				}
			}
			if len(keep) > n.Media.max() {
				keep = keep[:n.Media.max()]
			}
			if len(keep) == 0 {
				id = r.take(n.ID, "empty")
				continue
			}
			if !r.optOut && r.e.Host != nil {
				caption := r.render(n.Media.Caption)
				ref, err := r.logMessage("media", n.ID, strings.Join(keep, "\n"))
				if err != nil {
					return "", err
				}
				if err := r.e.Host.QueueMedia(r.ctx, r.tx, r.hostConv(), keep, caption, ref); err != nil {
					return "", err
				}
			}
			id = r.take(n.ID, WhenNext)
		case NodeSet:
			key := "var." + n.SetVar
			if n.Add {
				by, _ := finite(n.Value)
				cur, _ := finite(text(r.conv.Vars[key])) // what is no number counts as 0
				if sum := cur + by; !math.IsInf(sum, 0) {
					r.conv.Vars[key] = sum
				}
			} else {
				r.conv.Vars[key] = fillOwnTags(n.Value, r.value)
			}
			id = r.take(n.ID, WhenNext)
		case NodeHandoff:
			r.branch("handoff", "")
			return "handoff", r.handoff(n.Text, "the flow handed it over at "+n.ID)
		case NodeEnd:
			r.branch("end", "")
			r.conv.Status, r.conv.NodeID = "done", ""
			return "done", nil
		default:
			r.conv.Status = "done"
			return "done", nil
		}
	}
	// A flow that goes round without waiting is stopped, not left to spin.
	r.conv.Status = "done"
	return "done", nil
}

// finite reads a number; NaN and infinity are none (they cannot be saved as JSON).
func finite(s string) (float64, bool) {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

// limitTime starts a question's time limit, if it has one.
func (r *run) limitTime(n Node) error {
	if n.TimeoutSeconds <= 0 {
		return nil
	}
	return r.setTimer("timeout", n.ID, time.Duration(n.TimeoutSeconds)*time.Second)
}

// watchIdle starts the wait for the nudge, if the flow has one: whenever the chat waits on a question,
// also when it goes on waiting on the same one.
func (r *run) watchIdle(n Node) error {
	s := r.flow.Graph.Settings.IdleSeconds
	if s <= 0 {
		return nil
	}
	return r.setTimer("idle", n.ID, time.Duration(s)*time.Second)
}

// logStep records that the conversation reached a step; take and branch record which way it went, for
// the drop-off view and the live view of a flow.
func (r *run) logStep(node string) error {
	return r.tx.QueryRow(r.ctx, `INSERT INTO chatbot_steps (flow_id, conversation_id, node_id, test) VALUES ($1, $2, $3, $4) RETURNING id`,
		r.flow.ID, r.conv.ID, node, r.conv.Test).Scan(&r.lastStep)
}

// take is the next step for when, recorded as the way the last step went.
func (r *run) take(node, when string) string {
	next := r.flow.Graph.next(node, when)
	r.branch(when, next)
	return next
}

func (r *run) branch(when, next string) {
	if r.lastStep == 0 {
		return
	}
	if when == "" {
		when = "next"
	}
	_, _ = r.tx.Exec(r.ctx, `UPDATE chatbot_steps SET branch = $2, next_node = $3 WHERE id = $1`, r.lastStep, when, next)
}

func (r *run) args(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = fillOwnTags(v, r.value)
	}
	return out
}

// handoff pauses the bot for this chat and tells staff.
func (r *run) handoff(text, reason string) error {
	if text != "" {
		if err := r.send("message", r.conv.NodeID, text); err != nil {
			return err
		}
	}
	r.conv.Status = "paused"
	if err := r.clearTimers("follow_up", "timeout", "idle", "idle_end"); err != nil {
		return err
	}
	if r.e.Host != nil {
		if err := r.e.Host.Handoff(r.ctx, r.tx, r.hostConv(), reason); err != nil {
			return err
		}
		// Tell the staff numbers, if any are set.
		st, err := loadSettings(r.ctx, r.tx)
		if err != nil {
			return err
		}
		alert := st.handoffAlert
		if alert == "" {
			alert = builtInHandoffAlert
		}
		name := r.contact.Fields["name"]
		if name == "" {
			name = r.sender
		}
		alert = strings.NewReplacer("{number}", r.number, "{name}", name, "{reason}", reason).Replace(alert)
		for _, staff := range st.handoffNumbers {
			if staff == r.number {
				continue
			}
			ref, err := (&run{e: r.e, tx: r.tx, ctx: r.ctx, now: r.now, number: staff}).logMessage("message", "", alert)
			if err != nil {
				return err
			}
			if err := r.e.Host.Queue(r.ctx, r.tx, Conv{Number: staff}, alert, ref); err != nil {
				return err
			}
		}
	}
	return r.finish()
}

// answer takes the person's message as the answer to the question the conversation waits on.
func (r *run) answer() (string, error) {
	g := r.flow.Graph
	n, ok := g.Node(r.conv.NodeID)
	if !ok || n.Type != NodeQuestion {
		return r.walk(g.next(r.conv.NodeID, WhenNext))
	}
	reply := strings.TrimSpace(r.text)
	if reply == "" {
		return "ignored", r.watchIdle(n) // a picture or a voice note: still waiting
	}
	when, good := WhenNext, true
	kept := reply
	if len(n.Options) > 0 {
		o, found := n.choose(reply)
		good, when = found, o.ID
		// The choice itself is kept, not the "2" that was typed for it.
		if label := strings.TrimSpace(fillOwnTags(o.Label, r.value)); found && label != "" {
			kept = label
		}
	}
	if good && n.Validate != nil {
		re, err := regexp.Compile(n.Validate.Pattern)
		good = err == nil && re.MatchString(reply)
	}
	if !good {
		r.conv.Tries++
		max := stepRetries
		if n.Validate != nil && n.Validate.Tries > 0 {
			max = n.Validate.Tries
		}
		if r.conv.Tries >= max {
			if err := r.clearTimers("timeout"); err != nil {
				return "", err
			}
			next := g.next(n.ID, WhenInvalid)
			if err := r.logStep(n.ID); err != nil {
				return "", err
			}
			r.branch(WhenInvalid, next)
			if next == "" || !hasEdge(g, n.ID, WhenInvalid) {
				// No way out for wrong answers: hand the chat to a person rather than loop.
				return "handoff", r.handoff(g.Settings.HandoffText, "no right answer to "+n.ID)
			}
			return r.walk(next)
		}
		msg := n.Text
		if n.Validate != nil && n.Validate.Error != "" {
			msg = n.Validate.Error + "\n\n" + n.Text
		}
		if err := r.ask("retry", n, msg); err != nil {
			return "", err
		}
		return "retry", r.watchIdle(n)
	}
	r.conv.Vars["answer."+n.varName()] = clip(kept, 1000)
	if n.SaveTo != "" && r.e.Host != nil {
		if err := r.e.Host.SaveField(r.ctx, r.tx, r.hostConv(), n.SaveTo, clip(kept, 1000)); err != nil {
			return "", err
		}
		if err := r.loadContact(); err != nil {
			return "", err
		}
	}
	if err := r.clearTimers("timeout"); err != nil {
		return "", err
	}
	if err := r.logStep(n.ID); err != nil {
		return "", err
	}
	h, err := r.walk(r.take(n.ID, when))
	if h == "asked" {
		h = "answer"
	}
	return h, err
}

func hasEdge(g Graph, from, when string) bool {
	for _, e := range g.Edges {
		if e.From == from && e.When == when {
			return true
		}
	}
	return false
}

// Outgoing handles a message the stall number sent. A person at the stall typing to someone answers
// them: no auto-reply goes, and an open chat is handed to staff. A copy of the module's or the host's
// own message changes nothing.
func (e *Engine) Outgoing(ctx context.Context, in Message, now time.Time) (Result, error) {
	in.MessageID = strings.TrimSpace(in.MessageID)
	if in.MessageID == "" || len(in.MessageID) > 200 {
		return Result{}, invalidf("message_id is required")
	}
	if in.GroupID != "" || isGroup(in.To) {
		return Result{OK: true, Handled: "ignored"}, nil
	}
	text := clip(in.Text, 4000)
	out := Result{OK: true, Handled: "outgoing"}
	err := e.tx(ctx, func(tx pgx.Tx) error {
		num, lid, err := other(ctx, tx, in.To, in.LID)
		if errors.Is(err, ErrInvalid) {
			return invalidf("to: the receiver's number with its country code, like 919876543210, or a lid")
		} else if err != nil {
			return err
		}
		if err := lockNumber(ctx, tx, num, lid); err != nil {
			return err
		}
		var id int64
		err = tx.QueryRow(ctx, `INSERT INTO chatbot_inbound (message_id, direction, number, lid, body, sent_at, handled)
			VALUES ($1, 'out', $2, $3, $4, $5, 'outgoing') ON CONFLICT (message_id) DO NOTHING RETURNING id`,
			in.MessageID, num, lid, text, msgTime(in.Timestamp)).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			out.Handled = "duplicate"
			return nil
		} else if err != nil {
			return err
		}
		if num == "" {
			return nil // nobody the bot was talking to
		}
		if _, err := tx.Exec(ctx, `DELETE FROM chatbot_autoreply WHERE number = $1`, num); err != nil {
			return err
		}
		var convID *int64
		note := func() error {
			_, err := tx.Exec(ctx, `UPDATE chatbot_inbound SET handled = $2, conversation_id = $3 WHERE id = $1`, id, out.Handled, convID)
			return err
		}
		own, err := e.ownMessage(ctx, tx, num, in.MessageID, text, now)
		if err != nil {
			return err
		}
		if own {
			out.Handled = "own"
			return note()
		}
		conv, err := activeConv(ctx, tx, num, now)
		if err != nil {
			return err
		}
		if conv == nil {
			return note()
		}
		convID = &conv.ID
		if conv.Status == "paused" {
			if err := note(); err != nil {
				return err
			}
			return conv.save(ctx, tx) // staff are using it: it is not an untouched chat
		}
		// Someone at the stall took the chat over: the bot steps aside until handed back.
		conv.Status = "paused"
		if _, err := tx.Exec(ctx, `DELETE FROM chatbot_timers WHERE conversation_id = $1`, conv.ID); err != nil {
			return err
		}
		out.Handled = "taken_over"
		if err := note(); err != nil {
			return err
		}
		return conv.save(ctx, tx)
	})
	return out, err
}

func (e *Engine) ownMessage(ctx context.Context, tx pgx.Tx, num, id, body string, now time.Time) (bool, error) {
	var own bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chatbot_messages WHERE number = $1 AND (wa_message_id = $2
		OR (btrim(body) = btrim($3) AND created_at > $4)))`, num, id, body, now.Add(-ownEchoWindow)).Scan(&own)
	if err != nil || own || e.Host == nil {
		return own, err
	}
	return e.Host.IsOwnMessage(ctx, tx, num, id, body)
}

var deliveryRank = map[string]int{"": 0, "failed": 0, "sent": 1, "delivered": 2, "read": 3}

// Status records what the WhatsApp server says of a message the module sent; a question that was read
// (or delivered, or sent, as its follow-up says) waits for its follow-up.
func (e *Engine) Status(ctx context.Context, in Status, now time.Time) (Result, error) {
	in.MessageID = strings.TrimSpace(in.MessageID)
	if in.MessageID == "" || len(in.MessageID) > 200 {
		return Result{}, invalidf("message_id is required")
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
		return Result{}, invalidf("status is sent, delivered or read")
	}
	at := now
	if t := msgTime(in.Timestamp); t != nil {
		at = *t
	}
	out := Result{OK: true, Handled: "updated"}
	err := e.tx(ctx, func(tx pgx.Tx) error {
		var (
			id     int64
			convID *int64
			node   string
			kind   string
			cur    string
		)
		err := tx.QueryRow(ctx, `SELECT id, conversation_id, node_id, kind, delivery FROM chatbot_messages WHERE wa_message_id = $1
			ORDER BY id DESC LIMIT 1 FOR UPDATE`, in.MessageID).Scan(&id, &convID, &node, &kind, &cur)
		if errors.Is(err, pgx.ErrNoRows) {
			out.Handled = "unknown"
			return nil
		} else if err != nil {
			return err
		}
		if deliveryRank[st] > deliveryRank[cur] {
			if _, err := tx.Exec(ctx, `UPDATE chatbot_messages SET delivery = $2,
				delivered_at = CASE WHEN $2 IN ('delivered', 'read') THEN COALESCE(delivered_at, $3) ELSE delivered_at END,
				read_at = CASE WHEN $2 = 'read' THEN COALESCE(read_at, $3) ELSE read_at END WHERE id = $1`, id, st, at); err != nil {
				return err
			}
		}
		if convID == nil || (kind != "question" && kind != "retry") {
			return nil
		}
		conv, err := loadConv(ctx, tx, `id = $1`, *convID)
		if err != nil || conv == nil || conv.Status != "active" || conv.NodeID != node || conv.FollowUpSent {
			return err
		}
		f, err := e.flowIn(ctx, tx, conv.FlowID)
		if err != nil {
			return err
		}
		n, ok := f.Graph.Node(node)
		if !ok || n.FollowUp == nil || deliveryRank[st] < deliveryRank[n.FollowUp.After] {
			return nil
		}
		tag, err := tx.Exec(ctx, `INSERT INTO chatbot_timers (conversation_id, kind, node_id, since, due_at) VALUES ($1, 'follow_up', $2, now(), $3)
			ON CONFLICT (conversation_id, kind) DO NOTHING`, conv.ID, node, now.Add(time.Duration(n.FollowUp.WaitSeconds)*time.Second))
		if err == nil && tag.RowsAffected() > 0 {
			out.Handled = "follow_up"
		}
		return err
	})
	return out, err
}

// MessageSent is the host telling the module WhatsApp's id for a message it queued with ref, once sent,
// so a later status can be matched to it.
func (e *Engine) MessageSent(ctx context.Context, ref, waID string) error {
	id, ok := strings.CutPrefix(ref, "cb:")
	if !ok || strings.TrimSpace(waID) == "" {
		return nil
	}
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return nil
	}
	_, err = e.pool().Exec(ctx, `UPDATE chatbot_messages SET wa_message_id = $2, delivery = CASE WHEN delivery IN ('', 'failed') THEN 'sent' ELSE delivery END
		WHERE id = $1`, n, clip(strings.TrimSpace(waID), 200))
	return err
}

// MessageDone is the host telling the module how the send of a message it queued with ref went, so the
// chat shows it even when the WhatsApp server gives no message id (its version 1).
func (e *Engine) MessageDone(ctx context.Context, ref string, sent bool) error {
	id, ok := strings.CutPrefix(ref, "cb:")
	if !ok {
		return nil
	}
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return nil
	}
	_, err = e.pool().Exec(ctx, `UPDATE chatbot_messages SET delivery = $2 WHERE id = $1 AND delivery = ''`,
		n, map[bool]string{true: "sent", false: "failed"}[sent])
	return err
}

// OptedOut says whether a number sent STOP and has not written a flow's code since. The host asks before
// it sends a message the module queued earlier.
func (e *Engine) OptedOut(ctx context.Context, num string) (bool, error) {
	var out bool
	err := e.pool().QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chatbot_optouts WHERE number = $1)`, num).Scan(&out)
	return out, err
}

// HandBack gives a chat handed to staff back to the bot: it carries on from the question it waited on,
// with that question's time limit and the wait for the nudge started anew.
func (e *Engine) HandBack(ctx context.Context, conversationID int64) error {
	return e.tx(ctx, func(tx pgx.Tx) error {
		c, err := loadConv(ctx, tx, `id = $1`, conversationID)
		if err != nil {
			return err
		}
		if c == nil || c.Status != "paused" {
			return ErrNotFound
		}
		c.Status = "active"
		f, err := e.flowIn(ctx, tx, c.FlowID)
		if err != nil {
			return err
		}
		if n, ok := f.Graph.Node(c.NodeID); ok && n.Type == NodeQuestion {
			r := &run{e: e, tx: tx, ctx: ctx, now: time.Now(), number: c.Number, flow: f, conv: c}
			if err := r.limitTime(n); err != nil {
				return err
			}
			if err := r.watchIdle(n); err != nil {
				return err
			}
		}
		return c.save(ctx, tx)
	})
}

// retryDue is how long a timer or an auto-reply that failed waits before it is tried again.
const retryDue = 5 * time.Minute

// RunDue sends what waited for its time: follow-ups, question time limits, idle nudges and ends, and
// auto-replies. The host calls it every few seconds. Each has its own transaction, so one that fails is
// put off and does not hold up the others.
func (e *Engine) RunDue(ctx context.Context, now time.Time) (int, error) {
	type timer struct {
		conv               int64
		kind, node, number string
	}
	rows, err := e.pool().Query(ctx, `SELECT t.conversation_id, t.kind, t.node_id, c.number FROM chatbot_timers t
		JOIN chatbot_conversations c ON c.id = t.conversation_id WHERE t.due_at <= $1 ORDER BY t.due_at LIMIT 200`, now)
	if err != nil {
		return 0, err
	}
	due, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (timer, error) {
		var t timer
		err := r.Scan(&t.conv, &t.kind, &t.node, &t.number)
		return t, err
	})
	if err != nil {
		return 0, err
	}
	n := 0
	var errs []error
	for _, t := range due {
		free, ok := e.turns.try(t.number)
		if !ok {
			continue // a message of theirs is being handled; the timer, if still wanted, runs next time
		}
		var done bool
		err := e.txAPI(ctx, func(tx pgx.Tx, calls *apiCalls) error {
			// The conversation first, then its timer: the order an incoming message takes them in.
			if _, err := tx.Exec(ctx, `SELECT 1 FROM chatbot_conversations WHERE id = $1 FOR UPDATE`, t.conv); err != nil {
				return err
			}
			var since time.Time
			err := tx.QueryRow(ctx, `DELETE FROM chatbot_timers WHERE conversation_id = $1 AND kind = $2 AND node_id = $3
				AND due_at <= $4 RETURNING since`, t.conv, t.kind, t.node, now).Scan(&since)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil // answered, or run by another instance, meanwhile
			} else if err != nil {
				return err
			}
			done, err = e.fire(ctx, tx, t.conv, t.kind, t.node, since, now, calls)
			return err
		})
		free()
		if err != nil {
			errs = append(errs, fmt.Errorf("chat %d, %s: %w", t.conv, t.kind, err))
			if _, err := e.pool().Exec(ctx, `UPDATE chatbot_timers SET due_at = $4 WHERE conversation_id = $1 AND kind = $2 AND node_id = $3
				AND due_at <= $5`, // not one a message has started anew since
				t.conv, t.kind, t.node, now.Add(retryDue), now); err != nil {
				errs = append(errs, err)
			}
			continue
		}
		if done {
			n++
		}
	}
	m, err := e.dueAutoReplies(ctx, now)
	return n + m, errors.Join(append(errs, err)...)
}

func (e *Engine) fire(ctx context.Context, tx pgx.Tx, convID int64, kind, node string, since, now time.Time, calls *apiCalls) (bool, error) {
	conv, err := loadConv(ctx, tx, `id = $1`, convID)
	if err != nil || conv == nil || conv.Status != "active" || conv.NodeID != node {
		return false, err
	}
	f, err := e.flowIn(ctx, tx, conv.FlowID)
	if err != nil {
		return false, err
	}
	if ok, _ := runnable(f, conv.Number, now); !ok {
		return false, nil
	}
	var wrote bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chatbot_inbound WHERE number = $1 AND direction = 'in' AND received_at > $2)`,
		conv.Number, since).Scan(&wrote); err != nil {
		return false, err
	}
	r := &run{e: e, tx: tx, ctx: ctx, now: now, number: conv.Number, flow: f, conv: conv, calls: calls}
	if err := r.loadContact(); err != nil {
		return false, err
	}
	n, _ := f.Graph.Node(node)
	switch kind {
	case "follow_up":
		if wrote || conv.FollowUpSent || n.FollowUp == nil || r.optOut {
			return false, nil
		}
		if err := r.send("follow_up", node, n.FollowUp.Text); err != nil {
			return false, err
		}
		conv.FollowUpSent = true
	case "timeout":
		if err := r.logStep(node); err != nil {
			return false, err
		}
		if _, err := r.walk(r.take(node, WhenTimeout)); err != nil {
			return false, err
		}
	case "idle":
		if wrote || r.optOut || f.Graph.Settings.IdleSeconds == 0 {
			return false, nil
		}
		if err := r.send("nudge", node, f.Graph.Settings.IdleNudge); err != nil {
			return false, err
		}
		if err := r.setTimer("idle_end", node, time.Duration(f.Graph.Settings.IdleSeconds)*time.Second); err != nil {
			return false, err
		}
	case "idle_end":
		if wrote {
			return false, nil
		}
		if t := f.Graph.Settings.IdleEndText; t != "" {
			if err := r.send("message", node, t); err != nil {
				return false, err
			}
		}
		conv.Status = "done"
	}
	return true, r.finish()
}

func (e *Engine) dueAutoReplies(ctx context.Context, now time.Time) (int, error) {
	rows, err := e.pool().Query(ctx, `SELECT number FROM chatbot_autoreply WHERE due_at <= $1 ORDER BY due_at LIMIT 200`, now)
	if err != nil {
		return 0, err
	}
	nums, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, err
	}
	n := 0
	var errs []error
	for _, num := range nums {
		free, ok := e.turns.try(num)
		if !ok {
			continue
		}
		var sent bool
		err := e.tx(ctx, func(tx pgx.Tx) (err error) {
			sent, err = e.autoReply(ctx, tx, num, now)
			return err
		})
		free()
		if err != nil {
			errs = append(errs, fmt.Errorf("auto-reply: %w", err))
			if _, err := e.pool().Exec(ctx, `UPDATE chatbot_autoreply SET due_at = $2 WHERE number = $1 AND due_at <= $3`, num, now.Add(retryDue), now); err != nil {
				errs = append(errs, err)
			}
			continue
		}
		if sent {
			n++
		}
	}
	return n, errors.Join(errs...)
}

// autoReply sends one waiting auto-reply, unless someone answered, one went in the last day, the person
// sent STOP or the auto-reply was switched off since.
func (e *Engine) autoReply(ctx context.Context, tx pgx.Tx, num string, now time.Time) (bool, error) {
	if err := lockNumber(ctx, tx, num, ""); err != nil {
		return false, err
	}
	var since time.Time
	err := tx.QueryRow(ctx, `DELETE FROM chatbot_autoreply WHERE number = $1 AND due_at <= $2 RETURNING since`, num, now).Scan(&since)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	st, err := loadSettings(ctx, tx)
	if err != nil || !st.autoOn {
		return false, err
	}
	var answered, recent bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chatbot_inbound WHERE number = $1 AND direction = 'out' AND received_at > $2)
		OR EXISTS (SELECT 1 FROM chatbot_messages WHERE number = $1 AND created_at > $2)`, num, since).Scan(&answered); err != nil {
		return false, err
	}
	if !answered && e.Host != nil {
		if answered, err = e.Host.AnsweredSince(ctx, tx, num, since); err != nil {
			return false, err
		}
	}
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chatbot_messages WHERE number = $1 AND kind = 'auto_reply' AND created_at > $2)`,
		num, now.Add(-autoReplyGap)).Scan(&recent); err != nil {
		return false, err
	}
	if answered || recent {
		return false, nil
	}
	r := &run{e: e, tx: tx, ctx: ctx, now: now, number: num}
	if err := r.loadContact(); err != nil {
		return false, err
	}
	if r.optOut {
		return false, nil
	}
	return true, r.send("auto_reply", "", st.replyText())
}

// String names a result for logs.
func (r Result) String() string { return fmt.Sprintf("ok=%v handled=%s", r.OK, r.Handled) }
