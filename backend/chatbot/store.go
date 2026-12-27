package chatbot

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Settings is the module's own settings as the admin screen shows them. The webhook secret is never
// shown, only whether one is set and its last 4 characters.
type Settings struct {
	SecretSet            bool     `json:"secret_set"`
	SecretLast4          string   `json:"secret_last4"`
	AutoReplyOn          bool     `json:"auto_reply_on"`
	AutoReplyWaitSeconds int      `json:"auto_reply_wait_seconds"`
	AutoReplyText        string   `json:"auto_reply_text"`
	BuiltInAutoReply     string   `json:"built_in_auto_reply"`
	APIHosts             []string `json:"api_hosts"`
	Secrets              []string `json:"secrets"` // names only
	// Staff numbers told when a chat is handed to a person, and what they are told ({number}, {name}
	// and {reason} are filled in).
	HandoffNumbers      []string `json:"handoff_numbers"`
	HandoffAlert        string   `json:"handoff_alert"`
	BuiltInHandoffAlert string   `json:"built_in_handoff_alert"`
}

// SettingsInput changes settings; nil leaves one as it is. An empty Secret turns the webhooks off.
type SettingsInput struct {
	Secret               *string   `json:"secret"`
	AutoReplyOn          *bool     `json:"auto_reply_on"`
	AutoReplyWaitSeconds *int      `json:"auto_reply_wait_seconds"`
	AutoReplyText        *string   `json:"auto_reply_text"`
	APIHosts             *[]string `json:"api_hosts"`
	HandoffNumbers       *[]string `json:"handoff_numbers"`
	HandoffAlert         *string   `json:"handoff_alert"`
}

const (
	builtInHandoffAlert  = "A WhatsApp chat needs a person: +{number} {name}. {reason}"
	builtInAutoReply     = "Thank you for your message. We will reply soon."
	defaultAutoReplyWait = 300 // Keyur, Dec 27: 60 minutes is too long; changeable
	minAutoReplyWait     = 10
	maxAutoReplyWait     = 24 * 60 * 60
)

// ErrOff is answered when no webhook secret is set; ErrSecret for a wrong or missing one.
var (
	ErrOff    = errors.New("the chat bot's webhooks are off (no secret is set)")
	ErrSecret = errors.New("wrong or missing X-Webhook-Secret")
)

type settingsRow struct {
	secretHash, secretLast4 string
	autoOn                  bool
	autoWait                int
	autoText                string
	hosts                   []string
	handoffNumbers          []string
	handoffAlert            string
}

func loadSettings(ctx context.Context, q querier) (settingsRow, error) {
	rows, err := q.Query(ctx, `SELECT key, value FROM chatbot_settings`)
	if err != nil {
		return settingsRow{}, err
	}
	defer rows.Close()
	var st settingsRow
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return settingsRow{}, err
		}
		switch k {
		case "secret_hash":
			st.secretHash = v
		case "secret_last4":
			st.secretLast4 = v
		case "auto_reply_on":
			st.autoOn = v == "true"
		case "auto_reply_wait_seconds":
			st.autoWait, _ = strconv.Atoi(v)
		case "auto_reply_text":
			st.autoText = v
		case "api_hosts":
			_ = json.Unmarshal([]byte(v), &st.hosts)
		case "handoff_numbers":
			_ = json.Unmarshal([]byte(v), &st.handoffNumbers)
		case "handoff_alert":
			st.handoffAlert = v
		}
	}
	return st, rows.Err()
}

func (st settingsRow) wait() int {
	if st.autoWait < minAutoReplyWait || st.autoWait > maxAutoReplyWait {
		return defaultAutoReplyWait
	}
	return st.autoWait
}

func (st settingsRow) replyText() string {
	if strings.TrimSpace(st.autoText) == "" {
		return builtInAutoReply
	}
	return st.autoText
}

// querier is a pool or a transaction.
type querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func putSetting(ctx context.Context, q pgx.Tx, key, value string) error {
	if value == "" {
		_, err := q.Exec(ctx, `DELETE FROM chatbot_settings WHERE key = $1`, key)
		return err
	}
	_, err := q.Exec(ctx, `INSERT INTO chatbot_settings (key, value) VALUES ($1, $2)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, key, value)
	return err
}

// GetSettings answers the module's settings.
func (e *Engine) GetSettings(ctx context.Context) (Settings, error) {
	st, err := loadSettings(ctx, e.pool())
	if err != nil {
		return Settings{}, err
	}
	names, err := e.secretNames(ctx)
	if err != nil {
		return Settings{}, err
	}
	hosts := st.hosts
	if hosts == nil {
		hosts = []string{}
	}
	staff := st.handoffNumbers
	if staff == nil {
		staff = []string{}
	}
	return Settings{
		SecretSet: st.secretHash != "", SecretLast4: st.secretLast4, AutoReplyOn: st.autoOn,
		AutoReplyWaitSeconds: st.wait(), AutoReplyText: st.autoText, BuiltInAutoReply: builtInAutoReply,
		APIHosts: hosts, Secrets: names, HandoffNumbers: staff, HandoffAlert: st.handoffAlert, BuiltInHandoffAlert: builtInHandoffAlert,
	}, nil
}

var hostRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*(:[0-9]{1,5})?$`)

// UpdateSettings changes the settings that are given.
func (e *Engine) UpdateSettings(ctx context.Context, in SettingsInput) (Settings, error) {
	err := e.tx(ctx, func(tx pgx.Tx) error {
		if in.Secret != nil {
			sec := strings.TrimSpace(*in.Secret)
			if sec != "" && (len(sec) < 16 || len(sec) > 200) {
				return invalidf("the webhook secret is 16 to 200 characters")
			}
			hash, last := "", ""
			if sec != "" {
				sum := sha256.Sum256([]byte(sec))
				hash, last = hex.EncodeToString(sum[:]), sec[len(sec)-4:]
			}
			if err := putSetting(ctx, tx, "secret_hash", hash); err != nil {
				return err
			}
			if err := putSetting(ctx, tx, "secret_last4", last); err != nil {
				return err
			}
		}
		if in.AutoReplyOn != nil {
			if err := putSetting(ctx, tx, "auto_reply_on", map[bool]string{true: "true"}[*in.AutoReplyOn]); err != nil {
				return err
			}
		}
		if in.AutoReplyWaitSeconds != nil {
			n := *in.AutoReplyWaitSeconds
			if n != 0 && (n < minAutoReplyWait || n > maxAutoReplyWait) {
				return invalidf("the auto-reply waits 10 seconds to 24 hours")
			}
			v := ""
			if n != 0 && n != defaultAutoReplyWait {
				v = strconv.Itoa(n)
			}
			if err := putSetting(ctx, tx, "auto_reply_wait_seconds", v); err != nil {
				return err
			}
		}
		if in.AutoReplyText != nil {
			t := strings.TrimSpace(*in.AutoReplyText)
			if len([]rune(t)) > maxText {
				return invalidf("the auto-reply is at most %d characters", maxText)
			}
			if t != "" && e.Host != nil {
				if err := e.Host.CheckText(stripOwnTags(t)); err != nil {
					return invalidf("auto-reply: %v", err)
				}
			}
			if err := putSetting(ctx, tx, "auto_reply_text", t); err != nil {
				return err
			}
		}
		if in.HandoffNumbers != nil {
			var nums []string
			for _, n := range *in.HandoffNumbers {
				if strings.TrimSpace(n) == "" {
					continue
				}
				d, err := number(n)
				if err != nil {
					return invalidf("staff number %q: digits with the country code, such as 919876543210", n)
				}
				nums = append(nums, d)
			}
			if len(nums) > 5 {
				return invalidf("at most 5 staff numbers")
			}
			v := ""
			if len(nums) > 0 {
				b, _ := json.Marshal(nums)
				v = string(b)
			}
			if err := putSetting(ctx, tx, "handoff_numbers", v); err != nil {
				return err
			}
		}
		if in.HandoffAlert != nil {
			t := strings.TrimSpace(*in.HandoffAlert)
			if len([]rune(t)) > maxText {
				return invalidf("the alert is at most %d characters", maxText)
			}
			if err := putSetting(ctx, tx, "handoff_alert", t); err != nil {
				return err
			}
		}
		if in.APIHosts != nil {
			var hosts []string
			seen := map[string]bool{}
			for _, h := range *in.APIHosts {
				h = strings.ToLower(strings.TrimSpace(h))
				if h == "" || seen[h] {
					continue
				}
				if !hostRE.MatchString(h) || len(h) > 253 {
					return invalidf("%q is not a host name, such as api.example.com", h)
				}
				seen[h] = true
				hosts = append(hosts, h)
			}
			if len(hosts) > 50 {
				return invalidf("at most 50 allowed hosts")
			}
			v := ""
			if len(hosts) > 0 {
				b, _ := json.Marshal(hosts)
				v = string(b)
			}
			if err := putSetting(ctx, tx, "api_hosts", v); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return Settings{}, err
	}
	return e.GetSettings(ctx)
}

// CheckSecret compares a webhook request's secret with the saved one, in constant time.
func (e *Engine) CheckSecret(ctx context.Context, got string) error {
	st, err := loadSettings(ctx, e.pool())
	if err != nil {
		return err
	}
	if st.secretHash == "" {
		return ErrOff
	}
	sum := sha256.Sum256([]byte(strings.TrimSpace(got)))
	if subtle.ConstantTimeCompare([]byte(hex.EncodeToString(sum[:])), []byte(st.secretHash)) != 1 {
		return ErrSecret
	}
	return nil
}

// ---------- secrets an API step sends ----------

func (e *Engine) gcm() (cipher.AEAD, error) {
	if len(e.Key) == 0 {
		return nil, errors.New("the chat bot has no key to keep secrets with")
	}
	k := sha256.Sum256(append([]byte("chatbot secrets:"), e.Key...))
	block, err := aes.NewCipher(k[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// SetAPISecret saves (or with an empty value, removes) a secret an API step can send. It is never
// shown again.
func (e *Engine) SetAPISecret(ctx context.Context, name, value string) error {
	if !idRE.MatchString(name) {
		return invalidf("a secret's name is 1 to 40 letters, digits, - or _")
	}
	if value == "" {
		_, err := e.pool().Exec(ctx, `DELETE FROM chatbot_secrets WHERE name = $1`, name)
		return err
	}
	if len(value) > 2000 {
		return invalidf("a secret is at most 2000 characters")
	}
	g, err := e.gcm()
	if err != nil {
		return err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	sealed := base64.StdEncoding.EncodeToString(g.Seal(nonce, nonce, []byte(value), []byte(name)))
	_, err = e.pool().Exec(ctx, `INSERT INTO chatbot_secrets (name, sealed) VALUES ($1, $2)
		ON CONFLICT (name) DO UPDATE SET sealed = EXCLUDED.sealed, updated_at = now()`, name, sealed)
	return err
}

func (e *Engine) apiSecret(ctx context.Context, q querier, name string) (string, error) {
	var sealed string
	if err := q.QueryRow(ctx, `SELECT sealed FROM chatbot_secrets WHERE name = $1`, name).Scan(&sealed); err != nil {
		return "", fmt.Errorf("secret %s is not saved", name)
	}
	g, err := e.gcm()
	if err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil || len(raw) < g.NonceSize() {
		return "", fmt.Errorf("secret %s cannot be read", name)
	}
	plain, err := g.Open(nil, raw[:g.NonceSize()], raw[g.NonceSize():], []byte(name))
	if err != nil {
		return "", fmt.Errorf("secret %s cannot be read with this key", name)
	}
	return string(plain), nil
}

func (e *Engine) secretNames(ctx context.Context) ([]string, error) {
	rows, err := e.pool().Query(ctx, `SELECT name FROM chatbot_secrets ORDER BY name`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// ---------- flows ----------

// Flow is a flow as the admin screens show it.
type Flow struct {
	ID             int64     `json:"id"`
	Key            string    `json:"key"`
	Name           string    `json:"name"`
	On             bool      `json:"on"`
	TriggerCode    string    `json:"trigger_code"`
	TriggerPattern string    `json:"trigger_pattern"`
	StartsOn       string    `json:"starts_on"` // 2026-12-26, or empty for no dates
	EndsOn         string    `json:"ends_on"`
	ExtraDays      int       `json:"extra_days"`
	TZ             string    `json:"tz"`
	Graph          Graph     `json:"graph"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// FlowInput saves a flow.
type FlowInput struct {
	Key            string `json:"key"`
	Name           string `json:"name"`
	On             bool   `json:"on"`
	TriggerCode    string `json:"trigger_code"`
	TriggerPattern string `json:"trigger_pattern"`
	StartsOn       string `json:"starts_on"`
	EndsOn         string `json:"ends_on"`
	ExtraDays      int    `json:"extra_days"`
	TZ             string `json:"tz"`
	Graph          Graph  `json:"graph"`
}

const flowCols = `id, key, name, is_on, trigger_code, trigger_pattern, COALESCE(to_char(starts_on, 'YYYY-MM-DD'), ''),
	COALESCE(to_char(ends_on, 'YYYY-MM-DD'), ''), extra_days, tz, graph, updated_at`

func scanFlow(r pgx.Row) (Flow, error) {
	var f Flow
	var g []byte
	if err := r.Scan(&f.ID, &f.Key, &f.Name, &f.On, &f.TriggerCode, &f.TriggerPattern, &f.StartsOn, &f.EndsOn,
		&f.ExtraDays, &f.TZ, &g, &f.UpdatedAt); err != nil {
		return Flow{}, err
	}
	if err := json.Unmarshal(g, &f.Graph); err != nil {
		return Flow{}, err
	}
	if f.Graph.Nodes == nil {
		f.Graph.Nodes = []Node{}
	}
	if f.Graph.Edges == nil {
		f.Graph.Edges = []Edge{}
	}
	return f, nil
}

// ErrNotFound is answered for a flow that does not exist.
var ErrNotFound = errors.New("not found")

// ListFlows answers every flow, newest change first.
func (e *Engine) ListFlows(ctx context.Context) ([]Flow, error) {
	rows, err := e.pool().Query(ctx, `SELECT `+flowCols+` FROM chatbot_flows ORDER BY updated_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Flow{}
	for rows.Next() {
		f, err := scanFlow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// GetFlow answers one flow by its id.
func (e *Engine) GetFlow(ctx context.Context, id int64) (Flow, error) {
	f, err := scanFlow(e.pool().QueryRow(ctx, `SELECT `+flowCols+` FROM chatbot_flows WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Flow{}, ErrNotFound
	}
	return f, err
}

// FlowByKey answers the flow the host keeps under key, such as exhibition:12.
func (e *Engine) FlowByKey(ctx context.Context, key string) (Flow, error) {
	f, err := scanFlow(e.pool().QueryRow(ctx, `SELECT `+flowCols+` FROM chatbot_flows WHERE key = $1 AND key <> ''`, key))
	if errors.Is(err, pgx.ErrNoRows) {
		return Flow{}, ErrNotFound
	}
	return f, err
}

func (e *Engine) checkFlow(in FlowInput) (FlowInput, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len([]rune(in.Name)) > 120 {
		return in, invalidf("a flow's name is 1 to 120 characters")
	}
	in.Key = strings.TrimSpace(in.Key)
	if len(in.Key) > 120 {
		return in, invalidf("a flow's key is at most 120 characters")
	}
	in.TriggerCode = strings.TrimSpace(in.TriggerCode)
	if !codeRE.MatchString(in.TriggerCode) {
		return in, invalidf("the code is up to 40 letters, digits, - or _")
	}
	if in.TriggerPattern != "" {
		if len(in.TriggerPattern) > maxPattern {
			return in, invalidf("the pattern is at most %d characters", maxPattern)
		}
		if _, err := regexp.Compile(in.TriggerPattern); err != nil {
			return in, invalidf("the pattern is not a valid regular expression")
		}
	}
	if (in.StartsOn == "") != (in.EndsOn == "") {
		return in, invalidf("give both dates, or neither")
	}
	if in.StartsOn != "" {
		s, err1 := time.Parse(dateLayout, in.StartsOn)
		en, err2 := time.Parse(dateLayout, in.EndsOn)
		if err1 != nil || err2 != nil || en.Before(s) {
			return in, invalidf("the dates are like 2026-12-26, the last on or after the first")
		}
	}
	if in.ExtraDays < 0 || in.ExtraDays > 30 {
		return in, invalidf("extra days are 0 to 30")
	}
	if in.TZ == "" {
		in.TZ = "Asia/Kolkata"
	}
	if _, err := time.LoadLocation(in.TZ); err != nil {
		return in, invalidf("%q is not a time zone", in.TZ)
	}
	var cat Catalog
	var check func(string) error
	if e.Host != nil {
		cat, check = e.Host.Catalog(), e.Host.CheckText
	}
	if err := in.Graph.Check(cat, check); err != nil {
		return in, err
	}
	return in, nil
}

// SaveFlow makes a flow (id 0) or replaces one. A code already used by another flow is refused.
func (e *Engine) SaveFlow(ctx context.Context, id int64, in FlowInput) (Flow, error) {
	in, err := e.checkFlow(in)
	if err != nil {
		return Flow{}, err
	}
	g, _ := json.Marshal(in.Graph)
	var starts, ends any
	if in.StartsOn != "" {
		starts, ends = in.StartsOn, in.EndsOn
	}
	var row pgx.Row
	if id == 0 {
		row = e.pool().QueryRow(ctx, `INSERT INTO chatbot_flows (key, name, is_on, trigger_code, trigger_pattern, starts_on, ends_on,
			extra_days, tz, graph) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING `+flowCols,
			in.Key, in.Name, in.On, in.TriggerCode, in.TriggerPattern, starts, ends, in.ExtraDays, in.TZ, g)
	} else {
		row = e.pool().QueryRow(ctx, `UPDATE chatbot_flows SET key = $2, name = $3, is_on = $4, trigger_code = $5,
			trigger_pattern = $6, starts_on = $7, ends_on = $8, extra_days = $9, tz = $10, graph = $11, updated_at = now()
			WHERE id = $1 RETURNING `+flowCols,
			id, in.Key, in.Name, in.On, in.TriggerCode, in.TriggerPattern, starts, ends, in.ExtraDays, in.TZ, g)
	}
	f, err := scanFlow(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return Flow{}, ErrNotFound
	}
	if err != nil && strings.Contains(err.Error(), "chatbot_flows_code_idx") {
		return Flow{}, invalidf("another flow already uses the code %s", in.TriggerCode)
	}
	if err != nil && strings.Contains(err.Error(), "chatbot_flows_key_idx") {
		return Flow{}, invalidf("another flow already belongs to %s", in.Key)
	}
	return f, err
}

// SetWindow changes only a flow's dates (the host calls it when, say, an exhibition's dates change).
// A flow that does not exist is left alone.
func (e *Engine) SetWindow(ctx context.Context, key, startsOn, endsOn string) error {
	var starts, ends any
	if startsOn != "" && endsOn != "" {
		starts, ends = startsOn, endsOn
	}
	_, err := e.pool().Exec(ctx, `UPDATE chatbot_flows SET starts_on = $2, ends_on = $3, updated_at = now()
		WHERE key = $1 AND key <> ''`, key, starts, ends)
	return err
}

// DeleteFlow removes a flow and its conversations.
func (e *Engine) DeleteFlow(ctx context.Context, id int64) error {
	tag, err := e.pool().Exec(ctx, `DELETE FROM chatbot_flows WHERE id = $1`, id)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// ConversationView is one conversation as the admin screen lists it.
type ConversationView struct {
	ID        int64          `json:"id"`
	FlowID    int64          `json:"flow_id"`
	Number    string         `json:"number"`
	Status    string         `json:"status"`
	NodeID    string         `json:"node_id"`
	Vars      map[string]any `json:"vars"`
	StartedAt time.Time      `json:"started_at"`
	UpdatedAt time.Time      `json:"updated_at"`
}

// ListConversations answers the latest 100 conversations of a flow (flowID 0: of every flow), only those
// with the status given, if any (paused lists the chats waiting for a person).
func (e *Engine) ListConversations(ctx context.Context, flowID int64, status string) ([]ConversationView, error) {
	rows, err := e.pool().Query(ctx, `SELECT id, flow_id, number, status, node_id, vars, started_at, updated_at
		FROM chatbot_conversations WHERE ($1 = 0 OR flow_id = $1) AND ($2 = '' OR status = $2)
		ORDER BY updated_at DESC LIMIT 100`, flowID, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ConversationView{}
	for rows.Next() {
		var c ConversationView
		var vars []byte
		if err := rows.Scan(&c.ID, &c.FlowID, &c.Number, &c.Status, &c.NodeID, &vars, &c.StartedAt, &c.UpdatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(vars, &c.Vars)
		out = append(out, c)
	}
	return out, rows.Err()
}

const dateLayout = "2006-01-02"

// allowedURL says whether an API step may call raw: http(s), and its host on the allowed list.
func allowedURL(raw string, hosts []string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return nil, errors.New("not a web address")
	}
	h := strings.ToLower(u.Host)
	for _, a := range hosts {
		if h == a || (!strings.Contains(a, ":") && strings.ToLower(u.Hostname()) == a && u.Port() == "") {
			return u, nil
		}
	}
	return nil, fmt.Errorf("%s is not on the chat bot's allowed list", u.Host)
}
