package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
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
	{"{contact_name}", "The contact card name (Settings, or the exhibition's own)", "R P Softech"},
	{"{contact_numbers}", "The contact card numbers", "+91 98765 43210"},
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
	ContactName, ContactNumbers string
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
		"{contact_name}", v.ContactName,
		"{contact_numbers}", prettyNumbers(v.ContactNumbers),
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
	ContactCard     bool              `json:"contact_card"`      // whether the card follows the welcome
	ContactFile     string            `json:"contact_card_file"` // the exhibition's own .vcf, if uploaded
	PreviewOTP      string            `json:"preview_otp"`
	PreviewWelcome  string            `json:"preview_welcome"`
	Placeholders    []PlaceholderHelp `json:"placeholders"`
}

func (s *Service) messagesView(ctx context.Context, e db.Exhibition) ExhibitionMessages {
	t, name, nums := s.effectiveTemplates(ctx, e)
	ex := messageVars{CustomerName: "Ramesh Shah", ShopName: "Shah Jewellers", OTP: "482913", Exhibition: e,
		ContactName: name, ContactNumbers: nums,
		VisitTime: time.Date(e.StartsOn.Time.Year(), e.StartsOn.Time.Month(), e.StartsOn.Time.Day(), 15, 45, 0, 0, s.exhibitionLocation())}
	return ExhibitionMessages{
		OTPTemplate: e.OtpTemplate, WelcomeTemplate: e.WelcomeTemplate, ContactName: e.ContactName, ContactNumbers: e.ContactNumbers,
		Effective: t, EffectiveName: name, EffectiveNums: nums, ContactCard: e.ContactCard, ContactFile: e.ContactVcfName,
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
	ContactCard     *bool  `json:"contact_card"` // nil keeps it as it is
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
		ContactCard: optBool(in.ContactCard),
	})
	if err != nil {
		return ExhibitionMessages{}, mapErr(err)
	}
	return s.messagesView(ctx, e), nil
}

const maxVcfBytes = 100 << 10

// SetExhibitionContactFile keeps an exhibition's own contact card (.vcf), sent as it is after the
// welcome in place of the card made from the contact name and numbers. Empty data takes it off.
func (s *Service) SetExhibitionContactFile(ctx context.Context, id int64, fileName string, data []byte) (ExhibitionMessages, error) {
	var vcf []byte
	name := ""
	if len(data) > 0 {
		if len(data) > maxVcfBytes {
			return ExhibitionMessages{}, invalid("the contact card file is at most 100 KB")
		}
		text := strings.ToUpper(strings.TrimSpace(strings.TrimPrefix(string(data), "\ufeff")))
		if !utf8.Valid(data) || !strings.HasPrefix(text, "BEGIN:VCARD") || !strings.Contains(text, "END:VCARD") {
			return ExhibitionMessages{}, invalid("that is not a contact card file (.vcf): it must start with BEGIN:VCARD")
		}
		vcf = data
		name = safeFileName(strings.TrimSuffix(filepath.Base(fileName), filepath.Ext(fileName))) + ".vcf"
	}
	e, err := s.Q.SetExhibitionContactVcf(ctx, db.SetExhibitionContactVcfParams{ID: id, ContactVcf: vcf, ContactVcfName: name})
	if err != nil {
		return ExhibitionMessages{}, mapErr(err)
	}
	return s.messagesView(ctx, e), nil
}

func optBool(b *bool) pgtype.Bool {
	if b == nil {
		return pgtype.Bool{}
	}
	return pgtype.Bool{Bool: *b, Valid: true}
}

// prettyNumbers writes stored contact numbers (digits with the country code) as +91 98765 43210.
func prettyNumbers(nums string) string {
	var out []string
	for _, n := range strings.Split(nums, ",") {
		if n = strings.TrimSpace(n); n == "" {
			continue
		}
		if !strings.HasPrefix(n, "+") {
			n = "+" + n
		}
		out = append(out, n)
	}
	return strings.Join(out, ", ")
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
	// One welcome per number per exhibition, however often they come back or are typed in.
	if done, err := q.WelcomeQueued(ctx, db.WelcomeQueuedParams{CustomerID: pgtype.Int8{Int64: c.ID, Valid: true}, ExhibitionID: pgtype.Int8{Int64: e.ID, Valid: true},
		Number: WhatsAppNumber(c.CountryCode, c.Mobile)}); err != nil || done {
		return err
	}
	return s.queueWelcomeNow(ctx, q, c, e, uid)
}

// queueWelcomeNow queues the welcome and the contact card without asking whether one went before.
func (s *Service) queueWelcomeNow(ctx context.Context, q *db.Queries, c db.Customer, e db.Exhibition, uid int64) error {
	t, name, nums := s.effectiveTemplates(ctx, e)
	to := []string{WhatsAppNumber(c.CountryCode, c.Mobile)}
	body := s.render(t.Welcome, messageVars{CustomerName: c.Name, ShopName: c.ShopName, Exhibition: e, VisitTime: time.Now(),
		ContactName: name, ContactNumbers: nums})
	by := pgtype.Int8{Int64: uid, Valid: uid > 0}
	cid := pgtype.Int8{Int64: c.ID, Valid: true}
	eid := pgtype.Int8{Int64: e.ID, Valid: true}
	if _, err := q.QueueWhatsapp(ctx, db.QueueWhatsappParams{CustomerID: cid, ExhibitionID: eid, Kind: "greeting", ToNumbers: to, Body: body, CreatedBy: by}); err != nil {
		return err
	}
	if e.ContactCard && len(e.ContactVcf) > 0 { // the exhibition's own card file, sent as it is
		if _, err := q.QueueWhatsapp(ctx, db.QueueWhatsappParams{CustomerID: cid, ExhibitionID: eid, Kind: "contact_card", ToNumbers: to,
			Body: "", FileName: e.ContactVcfName, FileData: e.ContactVcf, CreatedBy: by}); err != nil {
			return err
		}
	} else if e.ContactCard && name != "" && nums != "" {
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
// one. A message to many visitors goes after everything else, and pictures after other visitors' texts,
// so a visitor in a chat is answered at once; the messages of one number keep their order. Numbers that
// opted out since the message was queued are left out.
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
		id                       int64
		customerID, exhibitionID pgtype.Int8
		kind, body, fileName     string
		botRef                   string
		mediaURLs                []string
		to                       []string
		fileData                 []byte
		optedOut                 bool
	)
	err = tx.QueryRow(ctx, `SELECT o.id, o.customer_id, o.exhibition_id, o.kind, o.to_numbers, o.body, o.file_name, o.file_data,
		       o.bot_ref, o.media_urls,
		       COALESCE(c.whatsapp_opt_out, false) AND NOT (o.kind IN ('chat', 'greeting', 'contact_card') AND EXISTS (
		           SELECT 1 FROM customer_contacts k WHERE k.customer_id = c.id AND k.country_code || k.mobile = ANY (o.to_numbers)))
		FROM whatsapp_outbox o LEFT JOIN customers c ON c.id = o.customer_id
		WHERE o.status = 'queued' AND NOT EXISTS (SELECT 1 FROM whatsapp_outbox p
			WHERE p.status = 'queued' AND p.kind <> 'bulk' AND p.to_numbers && o.to_numbers AND p.id < o.id)
		ORDER BY (o.kind = 'bulk'), (cardinality(o.media_urls) > 0), o.id LIMIT 1 FOR UPDATE OF o SKIP LOCKED`).
		Scan(&id, &customerID, &exhibitionID, &kind, &to, &body, &fileName, &fileData, &botRef, &mediaURLs, &optedOut)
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
	// STOP from a number that is no saved customer is known only to the bot.
	if kind == "chat" && s.Bot != nil && len(to) == 1 && !optedOut {
		if optedOut, err = s.Bot.OptedOut(ctx, whatsapp.Digits(to[0])); err != nil {
			return false, err
		}
	}
	if optedOut {
		_, err = tx.Exec(ctx, `UPDATE whatsapp_outbox SET status = 'skipped', error = 'the customer asked for no messages' WHERE id = $1`, id)
		if err != nil {
			return false, err
		}
		if err := tx.Commit(ctx); err != nil {
			return false, err
		}
		if s.Bot != nil {
			return true, s.Bot.MessageDone(ctx, botRef, false)
		}
		return true, nil
	}
	res, ids, err := s.sendQueued(ctx, sender, to, body, fileName, fileData, mediaURLs)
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
		logBody := body + fileLabel(fileName)
		if len(mediaURLs) > 0 {
			logBody = strings.TrimSpace(body + "\n" + strings.Join(mediaURLs, "\n"))
		}
		if _, err := tx.Exec(ctx, `INSERT INTO whatsapp_messages (customer_id, exhibition_id, kind, to_number, body, status, error, wa_message_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			customerID, exhibitionID, logKind, whatsapp.Digits(n), logBody, st, errText, ids[whatsapp.Digits(n)]); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	// The chat bot matches later statuses (delivered, read) to its message by this id.
	if botRef != "" && s.Bot != nil && len(to) > 0 {
		if err := s.Bot.MessageDone(ctx, botRef, status == "sent"); err != nil {
			return true, err
		}
		if waID := ids[whatsapp.Digits(to[0])]; waID != "" {
			if err := s.Bot.MessageSent(ctx, botRef, waID); err != nil {
				return true, err
			}
		}
	}
	return true, nil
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

// idSender is a sender whose answer gives each sent message's WhatsApp id, and that can send a picture
// by its web address (the WhatsApp HTTP API 2 client).
type idSender interface {
	SendTextIDs(ctx context.Context, to []string, msg string) (whatsapp.Results, whatsapp.IDs, error)
	SendDocumentIDs(ctx context.Context, to []string, fileName string, data []byte, caption string) (whatsapp.Results, whatsapp.IDs, error)
	SendMediaURLIDs(ctx context.Context, to []string, fileURL, caption string) (whatsapp.Results, whatsapp.IDs, error)
}

// sendTextID and sendDocumentID send to one number and answer WhatsApp's id of the message too, where the
// sender gives one, so a copy the WhatsApp server reports back is known as the portal's own.
func sendTextID(ctx context.Context, sender WhatsAppSender, to, msg string) (whatsapp.Results, string, error) {
	if s, ok := sender.(idSender); ok {
		res, ids, err := s.SendTextIDs(ctx, []string{to}, msg)
		return res, ids[whatsapp.Digits(to)], err
	}
	res, err := sender.SendText(ctx, []string{to}, msg)
	return res, "", err
}

func sendDocumentID(ctx context.Context, sender WhatsAppSender, to, fileName string, data []byte, caption string) (whatsapp.Results, string, error) {
	if s, ok := sender.(idSender); ok {
		res, ids, err := s.SendDocumentIDs(ctx, []string{to}, fileName, data, caption)
		return res, ids[whatsapp.Digits(to)], err
	}
	res, err := sender.SendDocument(ctx, []string{to}, fileName, data, caption)
	return res, "", err
}

// sendQueued sends one queued message: a file, a picture by address with its caption, or text. Each
// picture is a queued message of its own, so the pause between messages holds for pictures too.
func (s *Service) sendQueued(ctx context.Context, sender WhatsAppSender, to []string, body, fileName string, fileData []byte, mediaURLs []string) (whatsapp.Results, whatsapp.IDs, error) {
	ids, withIDs := sender.(idSender)
	switch {
	case len(mediaURLs) > 0:
		if !withIDs {
			return nil, nil, errors.New("this WhatsApp sender cannot send pictures by address")
		}
		return ids.SendMediaURLIDs(ctx, to, mediaURLs[0], body)
	case fileName != "" && withIDs:
		return ids.SendDocumentIDs(ctx, to, fileName, fileData, body)
	case fileName != "":
		res, err := sender.SendDocument(ctx, to, fileName, fileData, body)
		return res, nil, err
	case withIDs:
		return ids.SendTextIDs(ctx, to, body)
	default:
		res, err := sender.SendText(ctx, to, body)
		return res, nil, err
	}
}

// RunSendQueue sends queued WhatsApp messages one at a time, with the Settings pause between them,
// until ctx ends. main starts it once.
func (s *Service) RunSendQueue(ctx context.Context, logf func(string, ...any)) {
	for {
		if s.Bot != nil && s.ModuleOn(ctx, ModuleChatbot) {
			if _, err := s.Bot.RunDue(ctx, time.Now()); err != nil && logf != nil {
				logf("chat bot: %v", err)
			}
		}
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

// ---------- Sending a welcome by hand, and messages to many visitors ----------

// WelcomeAlreadySentError says a welcome already went to this customer for this exhibition; the
// screen asks before sending another.
type WelcomeAlreadySentError struct{ Status, At string }

func (e *WelcomeAlreadySentError) Error() string {
	return fmt.Sprintf("a welcome for this exhibition is already %s (%s); send again to repeat it", e.Status, e.At)
}

// SendWelcome queues the exhibition's welcome (and contact card) for a customer now: when none
// went yet or the last one failed, or when again is set.
func (s *Service) SendWelcome(ctx context.Context, customerID, exhibitionID int64, again bool, uid int64) error {
	if s.whatsApp(ctx) == nil {
		return ErrWhatsAppOff
	}
	c, err := s.Q.GetCustomer(ctx, customerID)
	if err != nil {
		return mapErr(err)
	}
	if c.WhatsappOptOut {
		return conflictf("this customer asked for no WhatsApp messages")
	}
	e, err := s.Q.GetExhibition(ctx, exhibitionID)
	if err != nil {
		return mapErr(err)
	}
	last, err := s.Q.LastWelcome(ctx, db.LastWelcomeParams{CustomerID: pgtype.Int8{Int64: c.ID, Valid: true}, ExhibitionID: pgtype.Int8{Int64: e.ID, Valid: true}})
	if err == nil && !again && last.Status != "failed" && last.Status != "skipped" {
		at := last.CreatedAt.Time
		if last.SentAt.Valid {
			at = last.SentAt.Time
		}
		return &WelcomeAlreadySentError{Status: last.Status, At: at.In(s.exhibitionLocation()).Format("2 Jan 2006, 3:04 PM")}
	} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return mapErr(err)
	}
	return s.inTx(ctx, func(q *db.Queries) error { return s.queueWelcomeNow(ctx, q, c, e, uid) })
}

// BulkInput is a message to many visitors. The wording takes the same tags as the welcome.
type BulkInput struct {
	ExhibitionID int64   `json:"exhibition_id"` // 0: every customer
	CustomerIDs  []int64 `json:"customer_ids"`  // empty: everyone who qualifies
	Message      string  `json:"message"`
	DryRun       bool    `json:"dry_run"`
}

// BulkResult says how many get it and shows the message as the first of them will read it.
type BulkResult struct {
	Recipients int    `json:"recipients"`
	Preview    string `json:"preview"`
	Batch      string `json:"batch,omitempty"`
	Queued     bool   `json:"queued"`
}

// SendBulk queues one message per visitor who agreed to WhatsApp updates, did not opt out and whose
// number is known to be on WhatsApp. It goes through the queue, one message at a time with the
// pause from Settings. A dry run only counts and previews.
func (s *Service) SendBulk(ctx context.Context, in BulkInput, uid int64) (BulkResult, error) {
	msg := strings.TrimSpace(in.Message)
	if msg == "" {
		return BulkResult{}, invalid("write the message")
	}
	if _, err := checkTemplate("message", msg, 4000, false); err != nil {
		return BulkResult{}, err
	}
	var e db.Exhibition
	if in.ExhibitionID > 0 {
		var err error
		if e, err = s.Q.GetExhibition(ctx, in.ExhibitionID); err != nil {
			return BulkResult{}, mapErr(err)
		}
	}
	ids := in.CustomerIDs
	if ids == nil {
		ids = []int64{}
	}
	rows, err := s.Q.BulkRecipients(ctx, db.BulkRecipientsParams{ExhibitionID: in.ExhibitionID, CustomerIds: ids})
	if err != nil {
		return BulkResult{}, mapErr(err)
	}
	if len(rows) == 0 {
		return BulkResult{}, invalid("nobody can get this message: only visitors who agreed to WhatsApp updates and whose number is checked or known to be on WhatsApp")
	}
	_, name, nums := s.effectiveTemplates(ctx, e)
	vars := func(r db.BulkRecipientsRow) messageVars {
		return messageVars{CustomerName: r.Name, ShopName: r.ShopName, Exhibition: e, ContactName: name, ContactNumbers: nums}
	}
	out := BulkResult{Recipients: len(rows), Preview: s.render(msg, vars(rows[0]))}
	if in.DryRun {
		return out, nil
	}
	if s.whatsApp(ctx) == nil {
		return BulkResult{}, ErrWhatsAppOff
	}
	out.Batch = time.Now().UTC().Format("20060102-150405") + "-" + randomHex(3)
	err = s.inTx(ctx, func(q *db.Queries) error {
		for _, r := range rows {
			if err := q.QueueBulk(ctx, db.QueueBulkParams{
				CustomerID: pgtype.Int8{Int64: r.ID, Valid: true}, ExhibitionID: pgtype.Int8{Int64: e.ID, Valid: e.ID > 0},
				ToNumbers: []string{WhatsAppNumber(r.CountryCode, r.Mobile)}, Body: s.render(msg, vars(r)),
				Batch: out.Batch, CreatedBy: pgtype.Int8{Int64: uid, Valid: uid > 0},
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return BulkResult{}, mapErr(err)
	}
	out.Queued = true
	return out, nil
}

// BulkBatches lists recent messages to many people with how far each has got.
func (s *Service) BulkBatches(ctx context.Context) ([]db.ListBulkBatchesRow, error) {
	return nonNil(s.Q.ListBulkBatches(ctx))
}

// CancelBulk stops what is still waiting of one message to many people; what went stays sent.
func (s *Service) CancelBulk(ctx context.Context, batch string) (int64, error) {
	n, err := s.Q.CancelBulkBatch(ctx, strings.TrimSpace(batch))
	return n, mapErr(err)
}
