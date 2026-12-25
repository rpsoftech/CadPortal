package service

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/rpsoftech/cad-portal/backend/internal/db"
	"github.com/rpsoftech/cad-portal/backend/internal/whatsapp"
)

// WhatsApp wording that the owner writes: the OTP message and the welcome after a visit, with
// {tags} the portal fills in when it sends. An exhibition's own wording wins over the Settings
// default, which wins over the built-in wording below.

// MessageTemplates is one set of wording.
type MessageTemplates struct {
	OTP     string `json:"otp_template"`
	Welcome string `json:"welcome_template"`
}

var builtInTemplates = MessageTemplates{
	OTP: "{otp} is your code for {exhibition_name}. It expires in 10 minutes. Please do not share it.",
	Welcome: "Dear {customer_name},\nThank you for visiting us at {exhibition_name}, {exhibition_address} " +
		"({exhibition_dates}) on {visit_time}.\nJoin our group for new designs: {group_link}\n" +
		"Please save our number to get our updates.",
}

// PlaceholderHelp explains one {tag} on the edit screens.
type PlaceholderHelp struct {
	Tag     string `json:"tag"`
	Meaning string `json:"meaning"`
	Example string `json:"example"`
}

var placeholderHelp = []PlaceholderHelp{
	{"{customer_name}", "The visitor's name", "Ramesh Shah"},
	{"{shop_name}", "The visitor's shop or firm", "Shah Jewellers"},
	{"{exhibition_name}", "The exhibition's name", "GGJS 2026"},
	{"{exhibition_address}", "The exhibition's place", "Bombay Exhibition Centre, Mumbai"},
	{"{exhibition_dates}", "The exhibition's dates", "26 to 28 Dec 2026"},
	{"{visit_time}", "When the visitor came, India time", "26 Dec 2026, 3:45 PM"},
	{"{group_link}", "The exhibition's announcement group link", "https://chat.whatsapp.com/..."},
	{"{otp}", "The 6-digit code (OTP message only)", "482913"},
}

var tagRE = regexp.MustCompile(`\{[a-z_]+\}`)

func knownTag(tag string) bool {
	for _, p := range placeholderHelp {
		if p.Tag == tag {
			return true
		}
	}
	return false
}

// checkTemplate refuses unknown {tags}, so a typo shows on save, not in a customer's chat. The OTP
// message must hold {otp}.
func checkTemplate(what, t string, maxLen int, otp bool) (string, error) {
	t = strings.TrimSpace(strings.ReplaceAll(t, "\r\n", "\n"))
	if t == "" {
		return "", nil
	}
	if utf8.RuneCountInString(t) > maxLen {
		return "", invalid("the %s is at most %d characters", what, maxLen)
	}
	for _, tag := range tagRE.FindAllString(t, -1) {
		if !knownTag(tag) {
			return "", invalid("the %s uses %s, which the portal does not know; the tags are listed beside the box", what, tag)
		}
		if tag == "{otp}" && !otp {
			return "", invalid("{otp} only works in the OTP message")
		}
	}
	if otp && !strings.Contains(t, "{otp}") {
		return "", invalid("the OTP message must contain {otp}, where the code goes")
	}
	return t, nil
}

// checkContactNumbers cleans the contact card numbers: up to 3, comma separated, each with its
// country code ("91 98765 43210, +44 7700 900123"); a 10-digit number is taken as Indian.
func checkContactNumbers(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if !strings.HasPrefix(part, "+") && !strings.HasPrefix(part, "00") && len(whatsapp.Digits(part)) > 10 {
			part = "+" + part
		}
		cc, m, err := NormalizePhone("", part)
		if err != nil {
			return "", invalid("contact card number %q: give the country code and number, like +91 98765 43210", part)
		}
		out = append(out, "+"+cc+" "+m)
	}
	if len(out) > 3 {
		return "", invalid("a contact card holds at most 3 numbers")
	}
	return strings.Join(out, ", "), nil
}

// Message values for one send.
type messageVars struct {
	CustomerName, ShopName, OTP string
	Exhibition                  db.Exhibition
	VisitTime                   time.Time
}

func (s *Service) render(t string, v messageVars) string {
	loc := s.exhibitionLocation()
	dates := ""
	if d := dateStr(v.Exhibition.StartsOn); d != nil {
		start := v.Exhibition.StartsOn.Time
		end := v.Exhibition.EndsOn.Time
		switch {
		case start.Equal(end):
			dates = start.Format("2 Jan 2006")
		case start.Month() == end.Month() && start.Year() == end.Year():
			dates = fmt.Sprintf("%d to %s", start.Day(), end.Format("2 Jan 2006"))
		default:
			dates = start.Format("2 Jan 2006") + " to " + end.Format("2 Jan 2006")
		}
	}
	visit := ""
	if !v.VisitTime.IsZero() {
		visit = v.VisitTime.In(loc).Format("2 Jan 2006, 3:04 PM")
	}
	r := strings.NewReplacer(
		"{customer_name}", strings.TrimSpace(v.CustomerName),
		"{shop_name}", strings.TrimSpace(v.ShopName),
		"{exhibition_name}", v.Exhibition.Name,
		"{exhibition_address}", v.Exhibition.Place,
		"{exhibition_dates}", dates,
		"{visit_time}", visit,
		"{group_link}", v.Exhibition.AnnouncementLink,
		"{otp}", v.OTP,
	)
	if v.Exhibition.AnnouncementLink == "" { // no group link: drop the line that offers it
		var keep []string
		for _, l := range strings.Split(t, "\n") {
			if !strings.Contains(l, "{group_link}") {
				keep = append(keep, l)
			}
		}
		t = strings.Join(keep, "\n")
	}
	return strings.TrimSpace(r.Replace(t))
}

func (s *Service) exhibitionLocation() *time.Location {
	if s.ExhibitionTZ != nil {
		return s.ExhibitionTZ
	}
	if loc, err := time.LoadLocation("Asia/Kolkata"); err == nil {
		return loc
	}
	return time.UTC
}

// effectiveTemplates picks the wording that applies to an exhibition.
func (s *Service) effectiveTemplates(ctx context.Context, e db.Exhibition) (MessageTemplates, string, string) {
	st, _ := s.loadSettings(ctx)
	t := builtInTemplates
	if st.otpTemplate != "" {
		t.OTP = st.otpTemplate
	}
	if st.welcome != "" {
		t.Welcome = st.welcome
	}
	name, nums := st.contactName, st.contactNum
	if e.OtpTemplate != "" {
		t.OTP = e.OtpTemplate
	}
	if e.WelcomeTemplate != "" {
		t.Welcome = e.WelcomeTemplate
	}
	if e.ContactName != "" {
		name = e.ContactName
	}
	if e.ContactNumbers != "" {
		nums = e.ContactNumbers
	}
	return t, name, nums
}

// ---------- An exhibition's messages ----------

// ExhibitionMessages is the wording and contact card of one exhibition: its own (empty uses the
// default), what applies, and a preview with example values.
type ExhibitionMessages struct {
	OTPTemplate     string            `json:"otp_template"`
	WelcomeTemplate string            `json:"welcome_template"`
	ContactName     string            `json:"contact_name"`
	ContactNumbers  string            `json:"contact_numbers"`
	Effective       MessageTemplates  `json:"effective"`
	EffectiveName   string            `json:"effective_contact_name"`
	EffectiveNums   string            `json:"effective_contact_numbers"`
	PreviewOTP      string            `json:"preview_otp"`
	PreviewWelcome  string            `json:"preview_welcome"`
	Placeholders    []PlaceholderHelp `json:"placeholders"`
}

func (s *Service) messagesView(ctx context.Context, e db.Exhibition) ExhibitionMessages {
	t, name, nums := s.effectiveTemplates(ctx, e)
	ex := messageVars{CustomerName: "Ramesh Shah", ShopName: "Shah Jewellers", OTP: "482913", Exhibition: e,
		VisitTime: time.Date(e.StartsOn.Time.Year(), e.StartsOn.Time.Month(), e.StartsOn.Time.Day(), 15, 45, 0, 0, s.exhibitionLocation())}
	return ExhibitionMessages{
		OTPTemplate: e.OtpTemplate, WelcomeTemplate: e.WelcomeTemplate, ContactName: e.ContactName, ContactNumbers: e.ContactNumbers,
		Effective: t, EffectiveName: name, EffectiveNums: nums,
		PreviewOTP: s.render(t.OTP, ex), PreviewWelcome: s.render(t.Welcome, ex), Placeholders: placeholderHelp,
	}
}

func (s *Service) GetExhibitionMessages(ctx context.Context, id int64) (ExhibitionMessages, error) {
	e, err := s.Q.GetExhibition(ctx, id)
	if err != nil {
		return ExhibitionMessages{}, mapErr(err)
	}
	return s.messagesView(ctx, e), nil
}

type ExhibitionMessagesInput struct {
	OTPTemplate     string `json:"otp_template"`
	WelcomeTemplate string `json:"welcome_template"`
	ContactName     string `json:"contact_name"`
	ContactNumbers  string `json:"contact_numbers"`
}

func (s *Service) UpdateExhibitionMessages(ctx context.Context, id int64, in ExhibitionMessagesInput) (ExhibitionMessages, error) {
	otp, err := checkTemplate("OTP message", in.OTPTemplate, 1000, true)
	if err != nil {
		return ExhibitionMessages{}, err
	}
	welcome, err := checkTemplate("welcome message", in.WelcomeTemplate, 4000, false)
	if err != nil {
		return ExhibitionMessages{}, err
	}
	name := strings.TrimSpace(in.ContactName)
	if utf8.RuneCountInString(name) > 120 {
		return ExhibitionMessages{}, invalid("the contact card name is at most 120 characters")
	}
	nums, err := checkContactNumbers(in.ContactNumbers)
	if err != nil {
		return ExhibitionMessages{}, err
	}
	e, err := s.Q.UpdateExhibitionMessages(ctx, db.UpdateExhibitionMessagesParams{
		ID: id, OtpTemplate: otp, WelcomeTemplate: welcome, ContactName: name, ContactNumbers: nums,
	})
	if err != nil {
		return ExhibitionMessages{}, mapErr(err)
	}
	return s.messagesView(ctx, e), nil
}

// ContactCard is a vCard (.vcf) with the business name and numbers, sent after the welcome so the
// visitor can save the number in one tap.
func ContactCard(name, numbers string) []byte {
	esc := strings.NewReplacer(`\`, `\\`, ",", `\,`, ";", `\;`, "\n", `\n`)
	var b strings.Builder
	b.WriteString("BEGIN:VCARD\r\nVERSION:3.0\r\n")
	fmt.Fprintf(&b, "FN:%s\r\nORG:%s\r\n", esc.Replace(name), esc.Replace(name))
	for _, n := range strings.Split(numbers, ",") {
		if d := whatsapp.Digits(n); d != "" {
			fmt.Fprintf(&b, "TEL;TYPE=CELL;waid=%s:+%s\r\n", d, d)
		}
	}
	b.WriteString("END:VCARD\r\n")
	return []byte(b.String())
}

// ---------- The send queue ----------

const (
	defaultSendInterval = 20 // seconds between queued messages
	minSendInterval     = 5
	maxSendInterval     = 600
)

// queueWelcome puts the welcome message, and the contact card when one is set, in the queue for a
// customer who visited. A customer who opted out gets nothing.
func (s *Service) queueWelcome(ctx context.Context, q *db.Queries, c db.Customer, e db.Exhibition, uid int64) error {
	if c.WhatsappOptOut || s.whatsApp(ctx) == nil {
		return nil
	}
	// One welcome per customer per exhibition, however often they come back or are typed in.
	if done, err := q.WelcomeQueued(ctx, db.WelcomeQueuedParams{CustomerID: pgtype.Int8{Int64: c.ID, Valid: true}, ExhibitionID: pgtype.Int8{Int64: e.ID, Valid: true}}); err != nil || done {
		return err
	}
	t, name, nums := s.effectiveTemplates(ctx, e)
	to := []string{WhatsAppNumber(c.CountryCode, c.Mobile)}
	body := s.render(t.Welcome, messageVars{CustomerName: c.Name, ShopName: c.ShopName, Exhibition: e, VisitTime: time.Now()})
	by := pgtype.Int8{Int64: uid, Valid: uid > 0}
	cid := pgtype.Int8{Int64: c.ID, Valid: true}
	eid := pgtype.Int8{Int64: e.ID, Valid: true}
	if _, err := q.QueueWhatsapp(ctx, db.QueueWhatsappParams{CustomerID: cid, ExhibitionID: eid, Kind: "greeting", ToNumbers: to, Body: body, CreatedBy: by}); err != nil {
		return err
	}
	if name != "" && nums != "" {
		if _, err := q.QueueWhatsapp(ctx, db.QueueWhatsappParams{CustomerID: cid, ExhibitionID: eid, Kind: "contact_card", ToNumbers: to,
			Body: "", FileName: safeFileName(name) + ".vcf", FileData: ContactCard(name, nums), CreatedBy: by}); err != nil {
			return err
		}
	}
	return nil
}

func safeFileName(s string) string {
	s = regexp.MustCompile(`[^A-Za-z0-9 _-]+`).ReplaceAllString(s, "")
	s = strings.TrimSpace(s)
	if s == "" {
		return "contact"
	}
	return s
}

// SendNextQueued sends the oldest queued WhatsApp message, if any, and reports whether it found
// one. Numbers that opted out since the message was queued are left out.
func (s *Service) SendNextQueued(ctx context.Context) (bool, error) {
	sender := s.whatsApp(ctx)
	if sender == nil {
		return false, nil
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	var (
		id                   int64
		customerID           pgtype.Int8
		kind, body, fileName string
		to                   []string
		fileData             []byte
		optedOut             bool
	)
	err = tx.QueryRow(ctx, `SELECT o.id, o.customer_id, o.kind, o.to_numbers, o.body, o.file_name, o.file_data,
		       COALESCE(c.whatsapp_opt_out, false)
		FROM whatsapp_outbox o LEFT JOIN customers c ON c.id = o.customer_id
		WHERE o.status = 'queued' ORDER BY o.id LIMIT 1 FOR UPDATE OF o SKIP LOCKED`).
		Scan(&id, &customerID, &kind, &to, &body, &fileName, &fileData, &optedOut)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// Leave out numbers that opted out after the message was queued.
	if out, err := db.New(tx).OptedOutNumbers(ctx, to); err != nil {
		return false, err
	} else if len(out) > 0 {
		drop := map[string]bool{}
		for _, n := range out {
			drop[n] = true
		}
		kept := to[:0]
		for _, n := range to {
			if !drop[whatsapp.Digits(n)] {
				kept = append(kept, n)
			}
		}
		to = kept
		optedOut = optedOut || len(to) == 0
	}
	if optedOut {
		_, err = tx.Exec(ctx, `UPDATE whatsapp_outbox SET status = 'skipped', error = 'the customer asked for no messages' WHERE id = $1`, id)
		if err != nil {
			return false, err
		}
		return true, tx.Commit(ctx)
	}
	var res whatsapp.Results
	if fileName != "" {
		res, err = sender.SendDocument(ctx, to, fileName, fileData, body)
	} else {
		res, err = sender.SendText(ctx, to, body)
	}
	status, errText := "sent", ""
	results := map[string]bool{}
	if err != nil {
		status, errText = "failed", err.Error()
	} else {
		for n, e := range res {
			results[n] = e == nil
			if e != nil {
				errText = e.Error()
			}
		}
		if len(results) > 0 && !anyTrue(results) {
			status = "failed"
		}
	}
	if err == nil {
		if err := recordResults(ctx, db.New(tx), res); err != nil {
			return false, err
		}
	}
	raw, _ := json.Marshal(results)
	if _, err := tx.Exec(ctx, `UPDATE whatsapp_outbox SET status = $2, results = $3, error = $4, sent_at = now() WHERE id = $1`,
		id, status, raw, errText); err != nil {
		return false, err
	}
	logKind := kind
	for _, n := range to {
		st := status
		if ok, found := results[whatsapp.Digits(n)]; found {
			st = map[bool]string{true: "sent", false: "failed"}[ok]
		}
		if _, err := tx.Exec(ctx, `INSERT INTO whatsapp_messages (customer_id, kind, to_number, body, status, error) VALUES ($1, $2, $3, $4, $5, $6)`,
			customerID, logKind, whatsapp.Digits(n), body+fileLabel(fileName), st, errText); err != nil {
			return false, err
		}
	}
	return true, tx.Commit(ctx)
}

func fileLabel(name string) string {
	if name == "" {
		return ""
	}
	return " [" + name + "]"
}

func anyTrue(m map[string]bool) bool {
	for _, v := range m {
		if v {
			return true
		}
	}
	return false
}

// RunSendQueue sends queued WhatsApp messages one at a time, with the Settings pause between them,
// until ctx ends. main starts it once.
func (s *Service) RunSendQueue(ctx context.Context, logf func(string, ...any)) {
	for {
		sent, err := s.SendNextQueued(ctx)
		if err != nil && logf != nil {
			logf("whatsapp queue: %v", err)
		}
		wait := 3 * time.Second
		if sent {
			st, _ := s.loadSettings(ctx)
			wait = time.Duration(st.interval()) * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// SetCustomerOptOut records that a customer asked for no more messages, or takes it back.
func (s *Service) SetCustomerOptOut(ctx context.Context, id int64, optOut bool) (db.Customer, error) {
	c, err := s.Q.SetCustomerOptOut(ctx, db.SetCustomerOptOutParams{ID: id, OptOut: optOut})
	return c, mapErr(err)
}
