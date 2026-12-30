package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/rpsoftech/cad-portal/backend/internal/db"
)

// Exhibitions: each exhibition (GGJS and later ones) is a record with its own visitor form. Visitors
// go into one customer list shared by every exhibition, and an exhibition order is what a visitor
// asked for at the stall: design numbers, pieces and purity. It is internal, carries no prices, and
// is kept apart from production orders.

const (
	MaxExhibitionOrderLines = 200
	maxPieces               = 100000
	maxPurityLen            = 20
	visitorTokenBytes       = 16
)

const (
	ExOrderAsked   = "asked"
	ExOrderDropped = "dropped"
	// ExOrderRequested is an order request a visitor sent from their design link, waiting for staff.
	ExOrderRequested = "requested"
)

// FormatExhibitionOrderNumber builds EXO-0001; it grows past four digits rather than being cut.
func FormatExhibitionOrderNumber(seq int32) string { return fmt.Sprintf("EXO-%04d", seq) }

// ---------- Exhibitions ----------

type ExhibitionInput struct {
	Name             string `json:"name"`
	Place            string `json:"place"`
	StartsOn         string `json:"starts_on"`
	EndsOn           string `json:"ends_on"`
	AnnouncementLink string `json:"announcement_link"`
	FormOpen         *bool  `json:"form_open"` // nil keeps it as it is (open for a new exhibition)
}

type ExhibitionView struct {
	ID               int64     `json:"id"`
	Name             string    `json:"name"`
	Place            string    `json:"place"`
	StartsOn         string    `json:"starts_on"`
	EndsOn           string    `json:"ends_on"`
	AnnouncementLink string    `json:"announcement_link"`
	VisitorToken     string    `json:"visitor_token"`
	VisitorPath      string    `json:"visitor_path"` // /visit/<token>, the page the stall QR opens
	VisitorURL       string    `json:"visitor_url"`  // the same with APP_BASE_URL, when it is set
	FormOpen         bool      `json:"form_open"`
	Visitors         int32     `json:"visitors"`
	Orders           int32     `json:"orders"`
	CreatedAt        time.Time `json:"created_at"`
}

func (s *Service) exhibitionView(e db.Exhibition, visitors, orders int32, base string) ExhibitionView {
	v := ExhibitionView{
		ID: e.ID, Name: e.Name, Place: e.Place, AnnouncementLink: e.AnnouncementLink,
		VisitorToken: e.VisitorToken, VisitorPath: "/visit/" + e.VisitorToken, FormOpen: e.FormOpen,
		Visitors: visitors, Orders: orders, CreatedAt: e.CreatedAt.Time,
	}
	if d := dateStr(e.StartsOn); d != nil {
		v.StartsOn = *d
	}
	if d := dateStr(e.EndsOn); d != nil {
		v.EndsOn = *d
	}
	if base != "" {
		v.VisitorURL = base + v.VisitorPath
	}
	return v
}

type checkedExhibition struct {
	name, place, link string
	starts, ends      pgtype.Date
}

func checkExhibition(in ExhibitionInput) (checkedExhibition, error) {
	var c checkedExhibition
	c.name, c.place, c.link = strings.TrimSpace(in.Name), strings.TrimSpace(in.Place), strings.TrimSpace(in.AnnouncementLink)
	if c.name == "" || utf8.RuneCountInString(c.name) > 120 {
		return c, invalid("name is required (at most 120 characters)")
	}
	if utf8.RuneCountInString(c.place) > 200 {
		return c, invalid("place is at most 200 characters")
	}
	var err error
	if c.starts, err = parseDueDate(in.StartsOn); err != nil || !c.starts.Valid {
		return c, invalid("starts_on must be a date like 2026-12-26")
	}
	if c.ends, err = parseDueDate(in.EndsOn); err != nil || !c.ends.Valid {
		return c, invalid("ends_on must be a date like 2026-12-28")
	}
	if c.ends.Time.Before(c.starts.Time) {
		return c, invalid("ends_on is before starts_on")
	}
	if c.link != "" {
		u, err := url.Parse(c.link)
		if err != nil || u.Scheme != "https" || u.Host == "" || len(c.link) > 500 {
			return c, invalid("announcement_link must be an https:// link (for example a WhatsApp group invite)")
		}
	}
	return c, nil
}

func newVisitorToken() (string, error) {
	b := make([]byte, visitorTokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (s *Service) CreateExhibition(ctx context.Context, in ExhibitionInput, uid int64) (ExhibitionView, error) {
	c, err := checkExhibition(in)
	if err != nil {
		return ExhibitionView{}, err
	}
	tok, err := newVisitorToken()
	if err != nil {
		return ExhibitionView{}, err
	}
	open := in.FormOpen == nil || *in.FormOpen
	e, err := s.Q.CreateExhibition(ctx, db.CreateExhibitionParams{
		Name: c.name, Place: c.place, StartsOn: c.starts, EndsOn: c.ends, AnnouncementLink: c.link,
		VisitorToken: tok, FormOpen: open, CreatedBy: pgtype.Int8{Int64: uid, Valid: uid > 0},
	})
	if err != nil {
		return ExhibitionView{}, mapErr(err)
	}
	return s.exhibitionView(e, 0, 0, s.publicBaseURL(ctx)), nil
}

func (s *Service) UpdateExhibition(ctx context.Context, id int64, in ExhibitionInput) (ExhibitionView, error) {
	c, err := checkExhibition(in)
	if err != nil {
		return ExhibitionView{}, err
	}
	cur, err := s.Q.GetExhibition(ctx, id)
	if err != nil {
		return ExhibitionView{}, mapErr(err)
	}
	open := cur.FormOpen
	if in.FormOpen != nil {
		open = *in.FormOpen
	}
	e, err := s.Q.UpdateExhibition(ctx, db.UpdateExhibitionParams{
		ID: id, Name: c.name, Place: c.place, StartsOn: c.starts, EndsOn: c.ends, AnnouncementLink: c.link, FormOpen: open,
	})
	if err != nil {
		return ExhibitionView{}, mapErr(err)
	}
	// The exhibition's WhatsApp chat answers on its dates, so new dates move the chat too.
	if err := s.syncChatWindow(ctx, e); err != nil {
		return ExhibitionView{}, err
	}
	return s.GetExhibition(ctx, e.ID)
}

// NewVisitorToken replaces the exhibition's visitor form address: QR codes printed before stop working.
func (s *Service) NewVisitorToken(ctx context.Context, id int64) (ExhibitionView, error) {
	tok, err := newVisitorToken()
	if err != nil {
		return ExhibitionView{}, err
	}
	if _, err := s.Q.SetExhibitionToken(ctx, db.SetExhibitionTokenParams{ID: id, VisitorToken: tok}); err != nil {
		return ExhibitionView{}, mapErr(err)
	}
	return s.GetExhibition(ctx, id)
}

func (s *Service) ListExhibitions(ctx context.Context) ([]ExhibitionView, error) {
	rows, err := s.Q.ListExhibitions(ctx)
	if err != nil {
		return nil, mapErr(err)
	}
	base := s.publicBaseURL(ctx)
	out := make([]ExhibitionView, 0, len(rows))
	for _, r := range rows {
		out = append(out, s.exhibitionView(db.Exhibition{
			ID: r.ID, Name: r.Name, Place: r.Place, StartsOn: r.StartsOn, EndsOn: r.EndsOn,
			AnnouncementLink: r.AnnouncementLink, VisitorToken: r.VisitorToken, FormOpen: r.FormOpen, CreatedAt: r.CreatedAt,
		}, r.Visitors, r.Orders, base))
	}
	return out, nil
}

func (s *Service) GetExhibition(ctx context.Context, id int64) (ExhibitionView, error) {
	all, err := s.ListExhibitions(ctx)
	if err != nil {
		return ExhibitionView{}, err
	}
	for _, e := range all {
		if e.ID == id {
			return e, nil
		}
	}
	return ExhibitionView{}, ErrNotFound
}

// ---------- Customers ----------

// DefaultCountryCode is the country code a phone number gets when none is picked: India.
const DefaultCountryCode = "91"

// knownCountryCodes lets a number typed with "+" or "00" in front be split into code and number.
// No code here is the start of another, so at most one matches.
var knownCountryCodes = []string{"91", "1", "44", "61", "65", "60", "66", "94", "27", "971", "977", "974",
	"973", "966", "968", "965", "880", "852", "254"}

// NormalizePhone cleans a typed phone number into its two stored parts: the country code (digits,
// no +) and the number without it. Spaces, dashes, dots, brackets, a typed + and leading zeros are
// stripped. countryCode is what the person picked ("" means India); a number typed with + or 00 in
// front carries its own code, which must be one the portal knows. An Indian number must be a
// 10-digit mobile starting 6 to 9; "91" typed in front of one is dropped.
func NormalizePhone(countryCode, number string) (cc, mobile string, err error) {
	cc = strings.TrimLeft(strings.TrimPrefix(strings.TrimSpace(countryCode), "+"), "0")
	if cc == "" {
		cc = DefaultCountryCode
	}
	if !regexp.MustCompile(`^[1-9][0-9]{0,3}$`).MatchString(cc) {
		return "", "", invalid("country code %q must be 1 to 4 digits", countryCode)
	}
	var b strings.Builder
	international := false
	for _, r := range strings.TrimSpace(number) {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+' && b.Len() == 0:
			international = true
		case r == ' ' || r == '-' || r == '(' || r == ')' || r == '.':
		default:
			return "", "", invalid("mobile number %q may only hold digits, spaces and a leading +", number)
		}
	}
	d := b.String()
	if !international && strings.HasPrefix(d, "00") {
		international, d = true, d[2:]
	}
	d = strings.TrimLeft(d, "0") // the trunk 0 of 098765 43210
	if international {
		found := ""
		for _, k := range knownCountryCodes {
			if strings.HasPrefix(d, k) {
				found = k
			}
		}
		if found == "" {
			return "", "", invalid("mobile number %q: pick the country code and type the number without it", number)
		}
		cc, d = found, strings.TrimLeft(d[len(found):], "0")
	} else if cc == "91" && len(d) == 12 && strings.HasPrefix(d, "91") {
		d = d[2:] // 91 typed in front of a 10-digit number
	}
	switch {
	case d == "":
		return "", "", invalid("a mobile number is required")
	case cc == "91" && !regexp.MustCompile(`^[6-9][0-9]{9}$`).MatchString(d):
		return "", "", invalid("mobile number %q must be a 10-digit Indian mobile starting with 6, 7, 8 or 9", number)
	case len(d) < 4 || len(cc)+len(d) < 8 || len(cc)+len(d) > 15:
		return "", "", invalid("mobile number %q is too short or too long for country code +%s", number, cc)
	}
	return cc, d, nil
}

// WhatsAppNumber joins a country code and number into the digits the WhatsApp API wants: no +.
func WhatsAppNumber(countryCode, mobile string) string { return countryCode + mobile }

type CustomerInput struct {
	Name            string `json:"name"`
	CountryCode     string `json:"country_code"` // digits, no +; empty means India (91)
	Mobile          string `json:"mobile"`
	City            string `json:"city"`
	ShopName        string `json:"shop_name"`
	CustomerType    string `json:"customer_type"` // "", retail or wholesale
	GSTNumber       string `json:"gst_number"`
	WhatsappConsent bool   `json:"whatsapp_consent"`
	// OTPProof is the proof from a checked WhatsApp code for this number. Staff may save without
	// one (the skip button); the visitor form needs one whenever WhatsApp sending is set up.
	OTPProof string `json:"otp_proof"`
}

func checkCustomer(in CustomerInput) (CustomerInput, error) {
	in.Name, in.City, in.ShopName = strings.TrimSpace(in.Name), strings.TrimSpace(in.City), strings.TrimSpace(in.ShopName)
	in.CustomerType, in.GSTNumber = strings.ToLower(strings.TrimSpace(in.CustomerType)), strings.ToUpper(strings.TrimSpace(in.GSTNumber))
	switch {
	case in.Name == "" || utf8.RuneCountInString(in.Name) > 120:
		return in, invalid("name is required (at most 120 characters)")
	case utf8.RuneCountInString(in.City) > 80:
		return in, invalid("city is at most 80 characters")
	case utf8.RuneCountInString(in.ShopName) > 120:
		return in, invalid("shop name is at most 120 characters")
	case in.CustomerType != "" && in.CustomerType != "retail" && in.CustomerType != "wholesale":
		return in, invalid("customer_type is retail, wholesale or empty")
	case len(in.GSTNumber) > 20:
		return in, invalid("GST number is at most 20 characters")
	}
	return in, nil
}

// SavedCustomer is the result of adding a customer: Existing is true when the mobile number was
// already in the list, and the existing record (unchanged) is returned.
type SavedCustomer struct {
	db.Customer
	Existing bool `json:"existing"`
}

// AddCustomer adds a customer typed in by staff, or finds the one with the same mobile number. With
// an exhibition, the customer is recorded as a visitor of it. An existing record is never
// overwritten here: staff change it with UpdateCustomer.
func (s *Service) AddCustomer(ctx context.Context, exhibitionID int64, in CustomerInput, uid int64) (SavedCustomer, error) {
	in, err := checkCustomer(in)
	if err != nil {
		return SavedCustomer{}, err
	}
	in.CountryCode, in.Mobile, err = NormalizePhone(in.CountryCode, in.Mobile)
	if err != nil {
		return SavedCustomer{}, err
	}
	// With the Settings switch on, a new number needs a checked code. Only while WhatsApp sending is
	// set up: without it no code can be sent at all, and the stall must still be able to add people.
	mustCheck := s.StaffOTPRequired(ctx) && s.WhatsAppEnabled(ctx)
	var out SavedCustomer
	err = s.inTx(ctx, func(q *db.Queries) error {
		if exhibitionID > 0 {
			if _, err := q.GetExhibition(ctx, exhibitionID); err != nil {
				return err
			}
		}
		if in.OTPProof == "" && mustCheck {
			if _, err := q.GetCustomerByPhone(ctx, db.GetCustomerByPhoneParams{CountryCode: in.CountryCode, Mobile: in.Mobile}); errors.Is(err, pgx.ErrNoRows) {
				return invalid("check this number with a WhatsApp code first (saving without the code is switched off on the Settings screen)")
			} else if err != nil {
				return err
			}
		}
		// A shop's other number (added on its customer page) is not a new customer: say whose it is.
		if _, err := q.GetCustomerByPhone(ctx, db.GetCustomerByPhoneParams{CountryCode: in.CountryCode, Mobile: in.Mobile}); errors.Is(err, pgx.ErrNoRows) {
			if k, err := q.GetContactByPhone(ctx, db.GetContactByPhoneParams{CountryCode: in.CountryCode, Mobile: in.Mobile}); err == nil {
				return conflictf("this number is already saved as a shop number of %s; pick that customer instead", k.CustomerName)
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		} else if err != nil {
			return err
		}
		c, existing, err := upsertCustomer(ctx, q, in, exhibitionID, "staff", uid)
		if err != nil {
			return err
		}
		if in.OTPProof != "" {
			if err := useOTPProof(ctx, q, OTPPurposeStaff, in.CountryCode, in.Mobile, in.OTPProof); err != nil {
				return err
			}
			if err := q.MarkCustomerVerified(ctx, c.ID); err != nil {
				return err
			}
			if c, err = q.GetCustomer(ctx, c.ID); err != nil {
				return err
			}
		} else if !existing || !c.WhatsappVerifiedAt.Valid {
			if _, err := q.AddCustomerRemark(ctx, db.AddCustomerRemarkParams{
				CustomerID: c.ID, ExhibitionID: pgtype.Int8{Int64: exhibitionID, Valid: exhibitionID > 0},
				Body: otpSkippedNotice, CreatedBy: pgtype.Int8{Int64: uid, Valid: uid > 0},
			}); err != nil {
				return err
			}
		}
		out = SavedCustomer{Customer: c, Existing: existing}
		if exhibitionID > 0 {
			if _, err = q.UpsertVisit(ctx, db.UpsertVisitParams{ExhibitionID: exhibitionID, CustomerID: c.ID, Source: "staff"}); err != nil {
				return err
			}
			e, err := q.GetExhibition(ctx, exhibitionID)
			if err != nil {
				return err
			}
			return s.queueWelcome(ctx, q, c, e, uid)
		}
		return nil
	})
	return out, err
}

// upsertCustomer returns the customer with this mobile number, creating it when there is none.
// The insert races safely: a concurrent insert of the same number loses on the unique key and the
// winner's row is read.
// in.CountryCode and in.Mobile must already be normalized.
func upsertCustomer(ctx context.Context, q *db.Queries, in CustomerInput, exhibitionID int64, source string, uid int64) (db.Customer, bool, error) {
	c, err := q.GetCustomerByPhone(ctx, db.GetCustomerByPhoneParams{CountryCode: in.CountryCode, Mobile: in.Mobile})
	if err == nil {
		return c, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return db.Customer{}, false, err
	}
	c, err = q.CreateCustomer(ctx, db.CreateCustomerParams{
		Name: in.Name, CountryCode: in.CountryCode, Mobile: in.Mobile, City: in.City, ShopName: in.ShopName, CustomerType: in.CustomerType,
		GstNumber: in.GSTNumber, WhatsappConsent: in.WhatsappConsent,
		FirstExhibitionID: pgtype.Int8{Int64: exhibitionID, Valid: exhibitionID > 0},
		Source:            source, CreatedBy: pgtype.Int8{Int64: uid, Valid: uid > 0},
	})
	return c, false, err
}

// ChangeCustomerPhone corrects a saved customer's mobile number (a digit typed wrong at the stall). The
// number is cleaned like any other and must not belong to another customer, as their own number or as a
// shop number. The new number is not proven, so the WhatsApp check and the staff check are cleared, messages
// still queued for the old number are not sent, and a remark on the customer records the change.
func (s *Service) ChangeCustomerPhone(ctx context.Context, id int64, countryCode, mobile string, uid int64) (db.Customer, error) {
	cc, m, err := NormalizePhone(countryCode, mobile)
	if err != nil {
		return db.Customer{}, err
	}
	var out db.Customer
	err = s.inTx(ctx, func(q *db.Queries) error {
		old, err := q.GetCustomer(ctx, id)
		if err != nil {
			return err
		}
		if old.CountryCode == cc && old.Mobile == m {
			out = old
			return nil
		}
		if other, err := q.GetCustomerByPhone(ctx, db.GetCustomerByPhoneParams{CountryCode: cc, Mobile: m}); err == nil {
			return conflictf("+%s %s is already the number of %s", cc, m, other.Name)
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if k, err := q.GetContactByPhone(ctx, db.GetContactByPhoneParams{CountryCode: cc, Mobile: m}); err == nil {
			if k.CustomerID == id {
				return conflictf("+%s %s is already one of this customer's shop numbers; remove it there first", cc, m)
			}
			return conflictf("+%s %s is already a shop number of %s", cc, m, k.CustomerName)
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if out, err = q.ChangeCustomerPhone(ctx, db.ChangeCustomerPhoneParams{ID: id, CountryCode: cc, Mobile: m}); err != nil {
			return err
		}
		if err := q.SkipQueuedForNumber(ctx, db.SkipQueuedForNumberParams{
			CustomerID: pgtype.Int8{Int64: id, Valid: true}, OldNumber: WhatsAppNumber(old.CountryCode, old.Mobile),
		}); err != nil {
			return err
		}
		_, err = q.AddCustomerRemark(ctx, db.AddCustomerRemarkParams{
			CustomerID: id,
			Body: fmt.Sprintf("Mobile number changed from +%s %s to +%s %s. It needs a new WhatsApp code to count as checked.",
				old.CountryCode, old.Mobile, cc, m),
			CreatedBy: pgtype.Int8{Int64: uid, Valid: uid > 0},
		})
		return err
	})
	return out, mapErr(err)
}

func (s *Service) UpdateCustomer(ctx context.Context, id int64, in CustomerInput) (db.Customer, error) {
	in, err := checkCustomer(in)
	if err != nil {
		return db.Customer{}, err
	}
	c, err := s.Q.UpdateCustomer(ctx, db.UpdateCustomerParams{
		ID: id, Name: in.Name, City: in.City, ShopName: in.ShopName, CustomerType: in.CustomerType,
		GstNumber: in.GSTNumber, WhatsappConsent: in.WhatsappConsent,
	})
	return c, mapErr(err)
}

type CustomerFilter struct {
	Query        string
	ExhibitionID int64
	Checked      string // "yes": number checked with a WhatsApp code; "no": not checked; "": all
	Limit        int32
	Offset       int32
}

func checkedFilter(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "yes", "true", "1":
		return "yes"
	case "no", "false", "0":
		return "no"
	}
	return ""
}

func (s *Service) ListCustomers(ctx context.Context, f CustomerFilter) ([]db.Customer, int32, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	q := strings.TrimSpace(f.Query)
	// A typed phone number matches however it was written.
	if digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		if r == ' ' || r == '-' || r == '+' {
			return -1
		}
		return r
	}, q); digits != "" && strings.Trim(digits, "0123456789") == "" {
		q = strings.TrimPrefix(digits, "0")
	}
	rows, err := s.Q.ListCustomers(ctx, db.ListCustomersParams{Q: q, ExhibitionID: f.ExhibitionID, Checked: checkedFilter(f.Checked), Lim: f.Limit, Off: f.Offset})
	if err != nil {
		return nil, 0, mapErr(err)
	}
	out := make([]db.Customer, len(rows))
	var total int32
	for i, r := range rows {
		total = r.Total
		out[i] = db.Customer{
			ID: r.ID, Name: r.Name, CountryCode: r.CountryCode, Mobile: r.Mobile, City: r.City, ShopName: r.ShopName, CustomerType: r.CustomerType,
			GstNumber: r.GstNumber, WhatsappConsent: r.WhatsappConsent, ConsentAt: r.ConsentAt,
			FirstExhibitionID: r.FirstExhibitionID, Source: r.Source, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
			WhatsappVerifiedAt: r.WhatsappVerifiedAt,
		}
	}
	return out, total, nil
}

type CustomerDetail struct {
	db.Customer
	Visits   []db.ListCustomerVisitsRow           `json:"visits"`
	Remarks  []db.ListCustomerRemarksRow          `json:"remarks"`
	Orders   []db.ListCustomerExhibitionOrdersRow `json:"orders"`
	Messages []db.ListCustomerWhatsappMessagesRow `json:"messages"`
	// Queue holds the customer's welcome, contact card and design list messages, sent or waiting.
	Queue    []db.ListCustomerOutboxRow   `json:"queue"`
	Contacts []db.ListCustomerContactsRow `json:"contacts"`
	// CardPhotoURL shows the visiting card photo for a while; empty when there is none.
	CardPhotoURL string `json:"card_photo_url"`
}

func (s *Service) GetCustomer(ctx context.Context, id int64) (CustomerDetail, error) {
	c, err := s.Q.GetCustomer(ctx, id)
	if err != nil {
		return CustomerDetail{}, mapErr(err)
	}
	d := CustomerDetail{Customer: c}
	if d.Visits, err = nonNil(s.Q.ListCustomerVisits(ctx, id)); err != nil {
		return d, err
	}
	if d.Remarks, err = nonNil(s.Q.ListCustomerRemarks(ctx, id)); err != nil {
		return d, err
	}
	if d.Orders, err = nonNil(s.Q.ListCustomerExhibitionOrders(ctx, id)); err != nil {
		return d, err
	}
	if d.Queue, err = nonNil(s.Q.ListCustomerOutbox(ctx, pgtype.Int8{Int64: id, Valid: true})); err != nil {
		return d, err
	}
	if d.Contacts, err = nonNil(s.Q.ListCustomerContacts(ctx, id)); err != nil {
		return d, err
	}
	d.CardPhotoURL = s.CardPhotoURL(ctx, c)
	d.Messages, err = nonNil(s.Q.ListCustomerWhatsappMessages(ctx, pgtype.Int8{Int64: id, Valid: true}))
	return d, err
}

func (s *Service) AddCustomerRemark(ctx context.Context, customerID, exhibitionID int64, body string, uid int64) (db.CustomerRemark, error) {
	body = strings.TrimSpace(body)
	if body == "" || utf8.RuneCountInString(body) > 2000 {
		return db.CustomerRemark{}, invalid("remark is required (at most 2000 characters)")
	}
	r, err := s.Q.AddCustomerRemark(ctx, db.AddCustomerRemarkParams{
		CustomerID: customerID, ExhibitionID: pgtype.Int8{Int64: exhibitionID, Valid: exhibitionID > 0},
		Body: body, CreatedBy: pgtype.Int8{Int64: uid, Valid: uid > 0},
	})
	return r, mapErr(err)
}

// SetVisitInterest marks a visitor of an exhibition as interested, not interested, or neither ("").
func (s *Service) SetVisitInterest(ctx context.Context, exhibitionID, customerID int64, interest string) (db.ExhibitionVisit, error) {
	if interest != "" && interest != "interested" && interest != "not_interested" {
		return db.ExhibitionVisit{}, invalid("interest is interested, not_interested or empty")
	}
	v, err := s.Q.SetVisitInterest(ctx, db.SetVisitInterestParams{ExhibitionID: exhibitionID, CustomerID: customerID, Interest: interest})
	return v, mapErr(err)
}

func (s *Service) ListExhibitionVisitors(ctx context.Context, exhibitionID int64) ([]db.ListExhibitionVisitorsRow, error) {
	if _, err := s.Q.GetExhibition(ctx, exhibitionID); err != nil {
		return nil, mapErr(err)
	}
	return nonNil(s.Q.ListExhibitionVisitors(ctx, exhibitionID))
}

// ---------- The public visitor form ----------

// PublicExhibition is all the visitor form may show: no customer data, no counts.
type PublicExhibition struct {
	Name     string `json:"name"`
	Place    string `json:"place"`
	StartsOn string `json:"starts_on"`
	EndsOn   string `json:"ends_on"`
	Open     bool   `json:"open"`
	// OTPRequired says the visitor must check their number with a WhatsApp code first. It is
	// always true: the public form never saves an unchecked number. Staff add visitors who get
	// no code, with the skip button.
	OTPRequired bool `json:"otp_required"`
}

func (s *Service) publicExhibition(ctx context.Context, token string) (db.Exhibition, error) {
	if len(token) != 2*visitorTokenBytes || strings.Trim(token, "0123456789abcdef") != "" {
		return db.Exhibition{}, ErrNotFound
	}
	e, err := s.Q.GetExhibitionByToken(ctx, token)
	return e, mapErr(err)
}

func (s *Service) GetPublicExhibition(ctx context.Context, token string) (PublicExhibition, error) {
	e, err := s.publicExhibition(ctx, token)
	if err != nil {
		return PublicExhibition{}, err
	}
	v := s.exhibitionView(e, 0, 0, "")
	return PublicExhibition{Name: v.Name, Place: v.Place, StartsOn: v.StartsOn, EndsOn: v.EndsOn, Open: e.FormOpen,
		OTPRequired: true}, nil
}

// SendVisitorOTP sends a code to the number a visitor typed on an open exhibition form.
func (s *Service) SendVisitorOTP(ctx context.Context, token string, in OTPInput, ip string) (OTPSent, error) {
	e, err := s.publicExhibition(ctx, token)
	if err != nil {
		return OTPSent{}, err
	}
	if !e.FormOpen {
		return OTPSent{}, conflictf("this form is closed")
	}
	return s.SendOTP(ctx, OTPPurposeVisitor, e.ID, e.Name, in, ip, 0)
}

// CheckVisitorOTP checks the code a visitor typed; once right it answers their saved details.
func (s *Service) CheckVisitorOTP(ctx context.Context, token string, in OTPInput) (OTPChecked, error) {
	e, err := s.publicExhibition(ctx, token)
	if err != nil {
		return OTPChecked{}, err
	}
	return s.CheckOTP(ctx, OTPPurposeVisitor, e.ID, in)
}

// FindCustomerByPhone is the staff lookup behind prefilling a returning customer.
// A number staff added to a shop (customer_contacts) finds that shop's customer, with MatchedContact set,
// so typing a shop's second number never starts a duplicate customer.
func (s *Service) FindCustomerByPhone(ctx context.Context, countryCode, mobile string) (CustomerMatch, error) {
	cc, m, err := NormalizePhone(countryCode, mobile)
	if err != nil {
		return CustomerMatch{}, err
	}
	c, err := s.Q.GetCustomerByPhone(ctx, db.GetCustomerByPhoneParams{CountryCode: cc, Mobile: m})
	if err == nil {
		return CustomerMatch{Customer: c}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return CustomerMatch{}, err
	}
	k, err := s.Q.GetContactByPhone(ctx, db.GetContactByPhoneParams{CountryCode: cc, Mobile: m})
	if err != nil {
		return CustomerMatch{}, mapErr(err)
	}
	c, err = s.Q.GetCustomer(ctx, k.CustomerID)
	if err != nil {
		return CustomerMatch{}, mapErr(err)
	}
	return CustomerMatch{Customer: c, MatchedContact: &MatchedContact{Name: k.Name, Role: k.Role}}, nil
}

// CustomerMatch is the customer a phone number belongs to. MatchedContact is set when the number is one of
// the shop's other numbers rather than the customer's own. Contacts and Visited are filled by LookupVisitor
// only, for the reception summary.
type CustomerMatch struct {
	db.Customer
	MatchedContact *MatchedContact `json:"matched_contact,omitempty"`
	Contacts       []ContactNumber `json:"contacts,omitempty"`
	// Visited says whether the customer is already a visitor of the exhibition the lookup named.
	Visited *bool `json:"visited,omitempty"`
	// The newest remarks, the liked designs and the newest orders, so reception sees the history at once
	// (Keyur, Dec 26). Orders carry what was asked for, never prices.
	Remarks []RemarkBrief                  `json:"last_remarks,omitempty"`
	Liked   []LikedBrief                   `json:"liked_designs,omitempty"`
	Orders  []db.CustomerOrderSummariesRow `json:"recent_orders,omitempty"`
}

// RemarkBrief is one remark as the reception summary shows it.
type RemarkBrief struct {
	Body           string    `json:"body"`
	By             string    `json:"by"`
	ExhibitionName string    `json:"exhibition_name"`
	At             time.Time `json:"at"`
}

// LikedBrief is one liked design as the reception summary shows it.
type LikedBrief struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// How much history the reception summary carries.
const (
	lookupRemarks = 3
	lookupOrders  = 5
)

// ContactNumber is one of a shop's other numbers, as the reception summary shows it.
type ContactNumber struct {
	Name        string `json:"name"`
	Role        string `json:"role"`
	CountryCode string `json:"country_code"`
	Mobile      string `json:"mobile"`
}

// LookupVisitor is the reception lookup: the customer a number belongs to, with the shop's other numbers
// and, given an exhibition, whether they are already marked as its visitor. Reception sees this summary and
// marks the visit; it does not edit the customer from here.
func (s *Service) LookupVisitor(ctx context.Context, countryCode, mobile string, exhibitionID int64) (CustomerMatch, error) {
	m, err := s.FindCustomerByPhone(ctx, countryCode, mobile)
	if err != nil {
		return m, err
	}
	ks, err := s.Q.ListCustomerContacts(ctx, m.ID)
	if err != nil {
		return CustomerMatch{}, err
	}
	m.Contacts = make([]ContactNumber, 0, len(ks))
	for _, k := range ks {
		m.Contacts = append(m.Contacts, ContactNumber{Name: k.Name, Role: k.Role, CountryCode: k.CountryCode, Mobile: k.Mobile})
	}
	rs, err := s.Q.ListCustomerRemarks(ctx, m.ID)
	if err != nil {
		return CustomerMatch{}, err
	}
	m.Remarks = []RemarkBrief{}
	for _, r := range rs {
		if r.Body == otpSkippedNotice { // the automatic "saved without a code" note is not history
			continue
		}
		if len(m.Remarks) == lookupRemarks {
			break
		}
		m.Remarks = append(m.Remarks, RemarkBrief{Body: r.Body, By: r.CreatedByName, ExhibitionName: r.ExhibitionName, At: r.CreatedAt.Time})
	}
	ls, err := s.Q.ListLikedDesigns(ctx, m.ID)
	if err != nil {
		return CustomerMatch{}, err
	}
	m.Liked = make([]LikedBrief, 0, len(ls))
	for _, l := range ls {
		m.Liked = append(m.Liked, LikedBrief{Code: l.Code, Name: l.Name})
	}
	if m.Orders, err = s.Q.CustomerOrderSummaries(ctx, db.CustomerOrderSummariesParams{CustomerID: m.ID, Lim: lookupOrders}); err != nil {
		return CustomerMatch{}, err
	}
	if exhibitionID > 0 {
		v, err := s.Q.VisitExists(ctx, db.VisitExistsParams{ExhibitionID: exhibitionID, CustomerID: m.ID})
		if err != nil {
			return CustomerMatch{}, err
		}
		m.Visited = &v
	}
	return m, nil
}

// VisitMarked is the result of marking a visit: Already is true when the customer was marked before.
type VisitMarked struct {
	Customer db.Customer `json:"customer"`
	Already  bool        `json:"already"`
}

// MarkVisit records a saved customer as a visitor of the exhibition, the way adding them does (one visit
// per exhibition, and the welcome queued once), without touching their details.
func (s *Service) MarkVisit(ctx context.Context, exhibitionID, customerID, uid int64) (VisitMarked, error) {
	var out VisitMarked
	err := s.inTx(ctx, func(q *db.Queries) error {
		e, err := q.GetExhibition(ctx, exhibitionID)
		if err != nil {
			return err
		}
		c, err := q.GetCustomer(ctx, customerID)
		if err != nil {
			return err
		}
		already, err := q.VisitExists(ctx, db.VisitExistsParams{ExhibitionID: exhibitionID, CustomerID: customerID})
		if err != nil {
			return err
		}
		if _, err := q.UpsertVisit(ctx, db.UpsertVisitParams{ExhibitionID: exhibitionID, CustomerID: customerID, Source: "staff"}); err != nil {
			return err
		}
		out = VisitMarked{Customer: c, Already: already}
		return s.queueWelcome(ctx, q, c, e, uid)
	})
	return out, mapErr(err)
}

// CurrentExhibition is the exhibition running today at the exhibition's time zone (one at a time; if two
// ever overlap, the one that started last). ErrNotFound when none is on today.
func (s *Service) CurrentExhibition(ctx context.Context, now time.Time) (ExhibitionView, error) {
	all, err := s.ListExhibitions(ctx)
	if err != nil {
		return ExhibitionView{}, err
	}
	today := s.ExhibitionDay(now)
	var best *ExhibitionView
	for i := range all {
		e := &all[i]
		if e.StartsOn <= today && today <= e.EndsOn && (best == nil || e.StartsOn > best.StartsOn || (e.StartsOn == best.StartsOn && e.ID > best.ID)) {
			best = e
		}
	}
	if best == nil {
		return ExhibitionView{}, ErrNotFound
	}
	return *best, nil
}

// MatchedContact is the shop contact a looked-up number belongs to.
type MatchedContact struct {
	Name string `json:"name"`
	Role string `json:"role"`
}

// VisitorFormResult is the same whether the visitor was new or already in the list, so the form
// never tells anyone whether a phone number is known.
type VisitorFormResult struct {
	AnnouncementLink string `json:"announcement_link"`
}

// SubmitVisitorForm records a visitor who filled in the form at the stall. The visitor must first
// prove the number with a WhatsApp code (CheckOTP), so nobody can add or change a number from the
// open form; a proven visitor may correct their own saved details. When no code can be sent, staff
// add the visitor with the skip button.
func (s *Service) SubmitVisitorForm(ctx context.Context, token string, in CustomerInput) (VisitorFormResult, error) {
	e, err := s.publicExhibition(ctx, token)
	if err != nil {
		return VisitorFormResult{}, err
	}
	if !e.FormOpen {
		return VisitorFormResult{}, conflictf("this form is closed")
	}
	in.GSTNumber = "" // not asked on the public form
	in, err = checkCustomer(in)
	if err != nil {
		return VisitorFormResult{}, err
	}
	in.CountryCode, in.Mobile, err = NormalizePhone(in.CountryCode, in.Mobile)
	if err != nil {
		return VisitorFormResult{}, err
	}
	err = s.inTx(ctx, func(q *db.Queries) error {
		if err := useOTPProof(ctx, q, OTPPurposeVisitor, in.CountryCode, in.Mobile, in.OTPProof); err != nil {
			return err
		}
		proven := true
		c, existing, err := upsertCustomer(ctx, q, in, e.ID, "visitor_form", 0)
		if err != nil {
			return err
		}
		if proven {
			// The visitor proved the number is theirs: their corrections to their own details stand.
			if existing {
				if c, err = q.UpdateCustomerFromVisitor(ctx, db.UpdateCustomerFromVisitorParams{
					ID: c.ID, Name: in.Name, City: in.City, ShopName: in.ShopName, CustomerType: in.CustomerType,
				}); err != nil {
					return err
				}
			} else if err := q.MarkCustomerVerified(ctx, c.ID); err != nil {
				return err
			}
		}
		if existing && in.WhatsappConsent {
			if err := q.GiveCustomerConsent(ctx, c.ID); err != nil {
				return err
			}
		}
		if _, err = q.UpsertVisit(ctx, db.UpsertVisitParams{ExhibitionID: e.ID, CustomerID: c.ID, Source: "visitor_form"}); err != nil {
			return err
		}
		return s.queueWelcome(ctx, q, c, e, 0)
	})
	if err != nil {
		return VisitorFormResult{}, err
	}
	return VisitorFormResult{AnnouncementLink: e.AnnouncementLink}, nil
}

// ---------- Exhibition orders ----------

type ExOrderLineInput struct {
	DesignCode string `json:"design_code"`
	Pieces     int32  `json:"pieces"`
	Purity     string `json:"purity"`
	// Size is the size asked for; empty takes the design's default size. Free text, for reference.
	Size string `json:"size"`
	// PhotoKey is a photo of the piece taken at the stall (from POST /exhibitions/:id/order-photos). With
	// no design code, the line is the photo alone and waits for its design code (Keyur, Dec 27: designs
	// not on the portal yet).
	PhotoKey string `json:"photo_key,omitempty"`
	Notes    string `json:"notes,omitempty"`
}

type ExOrderInput struct {
	CustomerID int64              `json:"customer_id"`
	Notes      string             `json:"notes"`
	Status     string             `json:"status"` // on update: asked or dropped; empty keeps it
	Lines      []ExOrderLineInput `json:"lines"`
	// SendWhatsApp, on a new order, is the order form's "Send the slip on WhatsApp" switch: on unless
	// staff turn it off (missing counts as on).
	SendWhatsApp *bool `json:"send_whatsapp,omitempty"`
	// ClientRef, on a new order, is the reference a phone gave an order saved without internet. The
	// same reference sent again gives back the order already made instead of a second one.
	ClientRef string `json:"client_ref,omitempty"`
}

type ExOrderLine struct {
	Position   int32   `json:"position"`
	DesignID   *int64  `json:"design_id"`
	DesignCode string  `json:"design_code"`
	DesignName string  `json:"design_name"`
	Pieces     int32   `json:"pieces"`
	Purity     string  `json:"purity"`
	Size       string  `json:"size"`
	CoverURL   *string `json:"cover_url,omitempty"`
	PhotoKey   string  `json:"photo_key,omitempty"`
	PhotoURL   string  `json:"photo_url,omitempty"`
	Notes      string  `json:"notes"`
	// NeedsDesign marks a photo line with no design code yet: it must be matched to a design before the
	// order goes to the factory.
	NeedsDesign bool `json:"needs_design"`
}

type ExOrderDetail struct {
	ID             int64                             `json:"id"`
	Number         string                            `json:"number"`
	Status         string                            `json:"status"`
	Notes          string                            `json:"notes"`
	ExhibitionID   int64                             `json:"exhibition_id"`
	ExhibitionName string                            `json:"exhibition_name"`
	Customer       db.Customer                       `json:"customer"`
	Lines          []ExOrderLine                     `json:"lines"`
	Pieces         int32                             `json:"pieces"`
	NeedsDesign    int                               `json:"needs_design"` // photo lines without a design code
	FromLink       bool                              `json:"from_link"`    // sent by the visitor from their design link
	WhatsappSentAt *time.Time                        `json:"whatsapp_sent_at"`
	CreatedAt      time.Time                         `json:"created_at"`
	CreatedByName  string                            `json:"created_by_name"`
	Messages       []db.ListOrderWhatsappMessagesRow `json:"messages"`
	// AutoSend, on a newly made order only, says whether its slip is on its way on WhatsApp
	// ("sending") or why not.
	AutoSend string `json:"auto_send,omitempty"`
	// Already says that a phone sent an order again that was made before (same client_ref).
	Already bool `json:"already,omitempty"`
}

// UnknownDesignsError lists the codes of an order that match no design, so staff can fix them all at once.
type UnknownDesignsError struct{ Codes []string }

func (e *UnknownDesignsError) Error() string {
	return "no design has the code " + strings.Join(e.Codes, ", ")
}

type resolvedLine struct {
	designID                      int64 // 0 for a photo line with no design yet
	code, name, pure, size, notes string
	photoKey                      string
	pieces                        int32
}

const maxLineNotes = 500

// resolveExOrderLines checks an order's lines against the catalog. A photo must have been taken at the
// order's exhibition.
func resolveExOrderLines(ctx context.Context, q *db.Queries, exhibitionID int64, lines []ExOrderLineInput) ([]resolvedLine, error) {
	if len(lines) == 0 {
		return nil, invalid("an order needs at least one design")
	}
	if len(lines) > MaxExhibitionOrderLines {
		return nil, invalid("an order holds at most %d lines", MaxExhibitionOrderLines)
	}
	out := make([]resolvedLine, 0, len(lines))
	var unknown []string
	for i, l := range lines {
		code := strings.TrimSpace(l.DesignCode)
		pure := strings.TrimSpace(l.Purity)
		size, err := checkSize(l.Size)
		if err != nil {
			return nil, invalid("line %d (%s): size is at most %d characters", i+1, code, maxSizeLen)
		}
		notes := strings.TrimSpace(l.Notes)
		photo := strings.TrimSpace(l.PhotoKey)
		switch {
		case code == "" && photo == "":
			return nil, invalid("line %d: a design code or a photo is required", i+1)
		case utf8.RuneCountInString(notes) > maxLineNotes:
			return nil, invalid("line %d: notes are at most %d characters", i+1, maxLineNotes)
		case l.Pieces < 1 || l.Pieces > maxPieces:
			return nil, invalid("line %d (%s): pieces must be 1 to %d", i+1, code, maxPieces)
		case pure == "" || utf8.RuneCountInString(pure) > maxPurityLen:
			return nil, invalid("line %d (%s): purity is required (at most %d characters)", i+1, code, maxPurityLen)
		}
		if photo != "" {
			p, err := q.GetOrderPhoto(ctx, photo)
			if err != nil || p.ExhibitionID != exhibitionID {
				return nil, invalid("line %d: the photo was not found; take it again", i+1)
			}
		}
		if code == "" {
			out = append(out, resolvedLine{pure: pure, size: size, pieces: l.Pieces, photoKey: photo, notes: notes})
			continue
		}
		d, err := q.FindDesignForOrder(ctx, code)
		if errors.Is(err, pgx.ErrNoRows) {
			unknown = append(unknown, code)
			continue
		}
		if err != nil {
			return nil, err
		}
		if size == "" {
			size = d.Size // the design's default size
		}
		if d.LockedAlloy != "" && !strings.EqualFold(pure, d.LockedAlloy) {
			return nil, invalid("line %d (%s): this design is made only in %s", i+1, d.Code, d.LockedAlloy)
		}
		out = append(out, resolvedLine{designID: d.ID, code: d.Code, name: d.Name, pure: pure, size: size, pieces: l.Pieces, photoKey: photo, notes: notes})
	}
	if len(unknown) > 0 {
		return nil, &UnknownDesignsError{Codes: unknown}
	}
	return out, nil
}

func writeExOrderLines(ctx context.Context, q *db.Queries, orderID int64, lines []resolvedLine) error {
	if err := q.DeleteExhibitionOrderLines(ctx, orderID); err != nil {
		return err
	}
	for i, l := range lines {
		if err := q.AddExhibitionOrderLine(ctx, db.AddExhibitionOrderLineParams{
			OrderID: orderID, Position: int32(i + 1), DesignID: pgtype.Int8{Int64: l.designID, Valid: l.designID > 0},
			DesignCode: l.code, DesignName: l.name, Pieces: l.pieces, Purity: l.pure, Size: l.size,
			PhotoKey: pgtype.Text{String: l.photoKey, Valid: l.photoKey != ""}, Notes: l.notes,
		}); err != nil {
			return err
		}
	}
	return nil
}

func checkNotes(notes string) (string, error) {
	notes = strings.TrimSpace(notes)
	if utf8.RuneCountInString(notes) > 2000 {
		return "", invalid("notes are at most 2000 characters")
	}
	return notes, nil
}

// CreateExhibitionOrder numbers and stores an order for a customer at an exhibition, and records the
// customer as a visitor of it.
func (s *Service) CreateExhibitionOrder(ctx context.Context, exhibitionID int64, in ExOrderInput, uid int64) (ExOrderDetail, error) {
	notes, err := checkNotes(in.Notes)
	if err != nil {
		return ExOrderDetail{}, err
	}
	ref := strings.TrimSpace(in.ClientRef)
	if ref != "" && !clientRefRE.MatchString(ref) {
		return ExOrderDetail{}, invalid("client_ref is 8 to 64 letters, digits or hyphens")
	}
	if ref != "" {
		if o, err := s.orderByClientRef(ctx, ref, exhibitionID, in.CustomerID); err != nil || o.ID > 0 {
			return o, err
		}
	}
	var id int64
	err = s.inTx(ctx, func(q *db.Queries) error {
		if _, err := q.GetExhibition(ctx, exhibitionID); err != nil {
			return err
		}
		if _, err := q.GetCustomer(ctx, in.CustomerID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return invalid("unknown customer")
			}
			return err
		}
		lines, err := resolveExOrderLines(ctx, q, exhibitionID, in.Lines)
		if err != nil {
			return err
		}
		seq, err := q.NextExhibitionOrderSeq(ctx) // locks the counter row until commit: no gaps
		if err != nil {
			return err
		}
		o, err := q.CreateExhibitionOrder(ctx, db.CreateExhibitionOrderParams{
			Seq: seq, Number: FormatExhibitionOrderNumber(seq), ExhibitionID: exhibitionID, CustomerID: in.CustomerID,
			Notes: notes, CreatedBy: pgtype.Int8{Int64: uid, Valid: uid > 0},
			ClientRef: pgtype.Text{String: ref, Valid: ref != ""},
		})
		if err != nil {
			return err
		}
		id = o.ID
		if err := writeExOrderLines(ctx, q, o.ID, lines); err != nil {
			return err
		}
		_, err = q.UpsertVisit(ctx, db.UpsertVisitParams{ExhibitionID: exhibitionID, CustomerID: in.CustomerID, Source: "staff"})
		return err
	})
	if err != nil && ref != "" && errors.Is(err, ErrConflict) {
		// Two sends of the same phone order at once: the other one made it.
		if o, e := s.orderByClientRef(ctx, ref, exhibitionID, in.CustomerID); e == nil && o.ID > 0 {
			return o, nil
		}
	}
	if err != nil {
		return ExOrderDetail{}, err
	}
	return s.GetExhibitionOrder(ctx, id)
}

var clientRefRE = regexp.MustCompile(`^[A-Za-z0-9-]{8,64}$`)

// orderByClientRef gives back the order a phone already sent with this reference (Already set), or an
// empty detail when there is none. The same reference for another exhibition or customer is refused.
func (s *Service) orderByClientRef(ctx context.Context, ref string, exhibitionID, customerID int64) (ExOrderDetail, error) {
	r, err := s.Q.ExhibitionOrderByClientRef(ctx, pgtype.Text{String: ref, Valid: true})
	if errors.Is(err, pgx.ErrNoRows) {
		return ExOrderDetail{}, nil
	}
	if err != nil {
		return ExOrderDetail{}, mapErr(err)
	}
	if r.ExhibitionID != exhibitionID || r.CustomerID != customerID {
		return ExOrderDetail{}, conflictf("this phone order was already saved for another exhibition or customer")
	}
	o, err := s.GetExhibitionOrder(ctx, r.ID)
	o.Already = true
	return o, err
}

// StallDesignCode is a design as a stall phone keeps it for orders made without internet.
type StallDesignCode struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	Size        string `json:"size"`
	LockedAlloy string `json:"locked_alloy"`
}

// StallDesignCodes lists every design for the phone's own copy: codes, names, sizes and alloy locks.
func (s *Service) StallDesignCodes(ctx context.Context) ([]StallDesignCode, error) {
	rows, err := s.Q.ListStallDesignCodes(ctx)
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]StallDesignCode, len(rows))
	for i, r := range rows {
		out[i] = StallDesignCode{Code: r.Code, Name: r.Name, Size: r.Size, LockedAlloy: r.LockedAlloy}
	}
	return out, nil
}

// UpdateExhibitionOrder changes the notes, the status (asked or dropped) and, while the order is
// asked, its lines. The customer and exhibition never change.
func (s *Service) UpdateExhibitionOrder(ctx context.Context, id int64, in ExOrderInput) (ExOrderDetail, error) {
	notes, err := checkNotes(in.Notes)
	if err != nil {
		return ExOrderDetail{}, err
	}
	err = s.inTx(ctx, func(q *db.Queries) error {
		o, err := q.GetExhibitionOrder(ctx, id)
		if err != nil {
			return err
		}
		status := o.Status
		if in.Status != "" {
			// Confirming a visitor's request makes it asked; nothing goes back to requested.
			if in.Status != ExOrderAsked && in.Status != ExOrderDropped {
				return invalid("status is asked or dropped")
			}
			status = in.Status
		}
		if in.Lines != nil {
			if status == ExOrderDropped {
				return invalid("a dropped order's lines cannot be changed; set it back to asked first")
			}
			lines, err := resolveExOrderLines(ctx, q, o.ExhibitionID, in.Lines)
			if err != nil {
				return err
			}
			if err := writeExOrderLines(ctx, q, id, lines); err != nil {
				return err
			}
		}
		_, err = q.UpdateExhibitionOrder(ctx, db.UpdateExhibitionOrderParams{ID: id, Notes: notes, Status: status})
		return err
	})
	if err != nil {
		return ExOrderDetail{}, err
	}
	return s.GetExhibitionOrder(ctx, id)
}

func (s *Service) GetExhibitionOrder(ctx context.Context, id int64) (ExOrderDetail, error) {
	o, err := s.Q.GetExhibitionOrder(ctx, id)
	if err != nil {
		return ExOrderDetail{}, mapErr(err)
	}
	e, err := s.Q.GetExhibition(ctx, o.ExhibitionID)
	if err != nil {
		return ExOrderDetail{}, mapErr(err)
	}
	c, err := s.Q.GetCustomer(ctx, o.CustomerID)
	if err != nil {
		return ExOrderDetail{}, mapErr(err)
	}
	rows, err := s.Q.ListExhibitionOrderLines(ctx, id)
	if err != nil {
		return ExOrderDetail{}, mapErr(err)
	}
	d := ExOrderDetail{
		ID: o.ID, Number: o.Number, Status: o.Status, Notes: o.Notes, ExhibitionID: e.ID, ExhibitionName: e.Name,
		Customer: c, Lines: make([]ExOrderLine, 0, len(rows)), CreatedAt: o.CreatedAt.Time, FromLink: o.LinkID.Valid,
	}
	if o.WhatsappSentAt.Valid {
		t := o.WhatsappSentAt.Time
		d.WhatsappSentAt = &t
	}
	if o.CreatedBy.Valid {
		if u, err := s.Q.GetUserByID(ctx, o.CreatedBy.Int64); err == nil {
			d.CreatedByName = u.Name
			if d.CreatedByName == "" {
				d.CreatedByName = u.Email
			}
		}
	}
	for _, r := range rows {
		l := ExOrderLine{
			Position: r.Position, DesignCode: r.DesignCode, DesignName: r.DesignName, Pieces: r.Pieces, Purity: r.Purity,
			Size: r.Size, Notes: r.Notes, NeedsDesign: r.DesignCode == "",
		}
		if r.DesignID.Valid {
			id := r.DesignID.Int64
			l.DesignID = &id
		}
		if r.PhotoKey.Valid {
			l.PhotoKey = r.PhotoKey.String
			if p, err := s.Q.GetOrderPhoto(ctx, r.PhotoKey.String); err == nil && s.Store != nil {
				if u, err := s.Store.PresignView(ctx, p.Key, p.MediaType, MediaLinkTTL); err == nil {
					l.PhotoURL = u
				}
			}
		}
		if l.NeedsDesign {
			d.NeedsDesign++
		}
		d.Lines = append(d.Lines, l)
		d.Pieces += r.Pieces
	}
	d.Messages, err = nonNil(s.Q.ListOrderWhatsappMessages(ctx, pgtype.Int8{Int64: id, Valid: true}))
	return d, err
}

type ExOrderFilter struct {
	Day        string // 2026-12-26, a day in Location; empty is every day
	CustomerID int64
}

func (s *Service) ListExhibitionOrders(ctx context.Context, exhibitionID int64, f ExOrderFilter) ([]db.ListExhibitionOrdersRow, error) {
	if _, err := s.Q.GetExhibition(ctx, exhibitionID); err != nil {
		return nil, mapErr(err)
	}
	day, err := parseDueDate(f.Day)
	if err != nil {
		return nil, invalid("day must be a date like 2026-12-26")
	}
	return nonNil(s.Q.ListExhibitionOrders(ctx, db.ListExhibitionOrdersParams{
		ExhibitionID: exhibitionID, Day: day, Tz: s.exhibitionTZ().String(),
		CustomerID: pgtype.Int8{Int64: f.CustomerID, Valid: f.CustomerID > 0},
	}))
}

// exhibitionTZ is the time zone a "day" of an exhibition is counted in (EXHIBITION_TZ, default India).
func (s *Service) exhibitionTZ() *time.Location {
	if s.ExhibitionTZ != nil {
		return s.ExhibitionTZ
	}
	if loc, err := time.LoadLocation("Asia/Kolkata"); err == nil {
		return loc
	}
	return time.FixedZone("IST", 5*3600+1800)
}

// ExhibitionDay is today's date at the exhibition, for the day-end print.
func (s *Service) ExhibitionDay(now time.Time) string {
	return now.In(s.exhibitionTZ()).Format(dateLayout)
}

// DesignPhoto is the design's cover thumbnail (JPEG) for slips, or nil when it has none.
func (s *Service) DesignPhoto(ctx context.Context, designID int64) []byte {
	return s.jobBagPhoto(ctx, designID, 0)
}

// ---------- Item tags ----------

const MaxTags = 2000

// TagItem is one design to print a tag for.
type TagItem struct {
	Code string
	Name string
	Size string
	// Weights is filled for weight tags: the gross weight in each metal, heaviest alloy first.
	Weights []TagWeight
}

type TagWeight struct {
	Metal  string `json:"metal"`
	GrossG string `json:"gross_g"` // grams, 3 decimals; empty when stone data is missing
}

func tagWeight(w db.ListTagWeightsRow) TagWeight {
	t := TagWeight{Metal: w.MetalCode}
	if w.GrossWeightG.Valid {
		t.GrossG = w.GrossWeightG.Decimal.StringFixed(3)
	}
	return t
}

// MaxTagMetals is how many weights fit on a tag: four, two on each half of the owner's folding tag.
const MaxTagMetals = 4

const (
	TagFormatItem    = "item"    // QR, code and size (exhibition idols)
	TagFormatWeights = "weights" // QR, code and the weight in each metal (samples shown as gold)
)

type TagsRequest struct {
	DesignIDs  []int64  `json:"design_ids"`
	Codes      []string `json:"codes"`
	CategoryID int64    `json:"category_id"`
	Copies     int      `json:"copies"` // tags per design, 1 to 50 (default 1)
	Format     string   `json:"format"` // item (default) or weights
	// MetalCodes are the metals a weight tag shows (e.g. 22KY, 18KY), 1 to MaxTagMetals, chosen at print
	// time; a 12 mm tag has room for no more.
	MetalCodes []string `json:"metal_codes"`
}

// TagItems resolves a tag request into designs in code order, repeated per copy. Typed codes that
// match no design are reported together.
func (s *Service) TagItems(ctx context.Context, r TagsRequest) ([]TagItem, error) {
	if r.Copies == 0 {
		r.Copies = 1
	}
	if r.Copies < 1 || r.Copies > 50 {
		return nil, invalid("copies must be 1 to 50")
	}
	if r.Format == "" {
		r.Format = TagFormatItem
	}
	if r.Format != TagFormatItem && r.Format != TagFormatWeights {
		return nil, invalid("format is item or weights")
	}
	if r.Format == TagFormatWeights && (len(r.MetalCodes) == 0 || len(r.MetalCodes) > MaxTagMetals) {
		return nil, invalid("choose 1 to %d metals for a weight tag", MaxTagMetals)
	}
	codes := make([]string, 0, len(r.Codes))
	for _, c := range r.Codes {
		if c = strings.TrimSpace(c); c != "" {
			codes = append(codes, c)
		}
	}
	if len(r.DesignIDs) == 0 && len(codes) == 0 && r.CategoryID == 0 {
		return nil, invalid("choose designs, type codes or pick a category")
	}
	rows, err := s.Q.ListDesignsForTags(ctx, db.ListDesignsForTagsParams{
		Ids: nonNilIDs(r.DesignIDs), Codes: codes, CategoryID: r.CategoryID,
	})
	if err != nil {
		return nil, mapErr(err)
	}
	found := map[string]bool{}
	for _, d := range rows {
		found[strings.ToLower(d.Code)] = true
		for _, old := range d.OldCodes {
			found[old] = true // a printed tag's earlier number
		}
	}
	var unknown []string
	for _, c := range codes {
		if !found[strings.ToLower(c)] {
			unknown = append(unknown, c)
		}
	}
	if len(unknown) > 0 {
		return nil, &UnknownDesignsError{Codes: unknown}
	}
	if len(rows) == 0 {
		return nil, invalid("no designs to print")
	}
	if len(rows)*r.Copies > MaxTags {
		return nil, invalid("at most %d tags at once (asked for %d)", MaxTags, len(rows)*r.Copies)
	}
	weights := map[int64][]TagWeight{}
	if r.Format == TagFormatWeights {
		ids := make([]int64, len(rows))
		for i, d := range rows {
			ids[i] = d.ID
		}
		want := map[string]bool{}
		for _, m := range r.MetalCodes {
			if m = strings.ToUpper(strings.TrimSpace(m)); m != "" {
				want[m] = true
			}
		}
		ws, err := s.Q.ListTagWeights(ctx, ids)
		if err != nil {
			return nil, mapErr(err)
		}
		// A design locked to one alloy shows only that alloy's weight.
		locks := map[int64]string{}
		if ls, err := s.Q.ListDesignLocks(ctx, ids); err != nil {
			return nil, mapErr(err)
		} else {
			for _, l := range ls {
				locks[l.ID] = strings.ToUpper(l.Code)
			}
		}
		for _, w := range ws {
			if lock, ok := locks[w.DesignID]; ok {
				if strings.ToUpper(w.MetalCode) != lock {
					continue
				}
			} else if len(want) > 0 && !want[strings.ToUpper(w.MetalCode)] {
				continue
			}
			weights[w.DesignID] = append(weights[w.DesignID], tagWeight(w))
		}
	}
	out := make([]TagItem, 0, len(rows)*r.Copies)
	for _, d := range rows {
		for range r.Copies {
			out = append(out, TagItem{Code: d.Code, Name: d.Name, Size: d.Size, Weights: weights[d.ID]})
		}
	}
	return out, nil
}

func nonNilIDs(ids []int64) []int64 {
	if ids == nil {
		return []int64{}
	}
	return ids
}

// ---------- What stall staff see of the catalog ----------

// StallDesign is a design as stall staff see it: code, name, size and the gross weight in each metal.
// No CAD files, costing, stone data, net weight or the difference between gross and net.
type StallDesign struct {
	ID   int64  `json:"id"`
	Code string `json:"code"`
	Name string `json:"name"`
	Size string `json:"size"`
	// LockedAlloy is the one alloy the design is made in; empty lets order entry pick any.
	LockedAlloy string      `json:"locked_alloy"`
	Weights     []TagWeight `json:"weights"`
}

// StallDesigns finds designs by code or name for order entry; an exact code comes first.
func (s *Service) StallDesigns(ctx context.Context, q string, limit int32) ([]StallDesign, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	rows, err := s.Q.ListStallDesigns(ctx, db.ListStallDesignsParams{Q: strings.TrimSpace(q), Lim: limit})
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]StallDesign, len(rows))
	ids := make([]int64, len(rows))
	at := map[int64]int{}
	for i, r := range rows {
		out[i] = StallDesign{ID: r.ID, Code: r.Code, Name: r.Name, Size: r.Size, LockedAlloy: r.LockedAlloy, Weights: []TagWeight{}}
		ids[i] = r.ID
		at[r.ID] = i
	}
	if len(ids) == 0 {
		return out, nil
	}
	ws, err := s.Q.ListTagWeights(ctx, ids)
	if err != nil {
		return nil, mapErr(err)
	}
	for _, w := range ws {
		i := at[w.DesignID]
		out[i].Weights = append(out[i].Weights, tagWeight(w))
	}
	return out, nil
}

// SetDesignAlloyLock locks a design to one alloy by its code, or unlocks it with an empty code.
func (s *Service) SetDesignAlloyLock(ctx context.Context, designID int64, metalCode string) error {
	metalCode = strings.TrimSpace(metalCode)
	var id pgtype.Int8
	if metalCode != "" {
		m, err := s.Q.GetMetalByCode(ctx, metalCode)
		if errors.Is(err, pgx.ErrNoRows) {
			return invalid("no alloy has the code %q (see Master data)", metalCode)
		}
		if err != nil {
			return mapErr(err)
		}
		id = pgtype.Int8{Int64: m.ID, Valid: true}
	}
	n, err := s.Q.SetDesignAlloyLock(ctx, db.SetDesignAlloyLockParams{ID: designID, MetalID: id})
	if err != nil {
		return mapErr(err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ---------- Order photos ----------

// OrderPhoto is a photo of a piece taken for an order line; Key goes in the line's photo_key.
type OrderPhoto struct {
	Key     string `json:"key"`
	ViewURL string `json:"view_url"`
}

// AddOrderPhoto stores a photo (JPEG, PNG or WebP, at most 8 MB) of a piece for an order line at an
// exhibition, for a design that is not on the portal yet.
func (s *Service) AddOrderPhoto(ctx context.Context, exhibitionID int64, data []byte, uid int64) (OrderPhoto, error) {
	if s.Store == nil {
		return OrderPhoto{}, conflictf("file storage is not set up on this server")
	}
	if len(data) == 0 || len(data) > maxCardPhoto {
		return OrderPhoto{}, invalid("the photo must be at most 8 MB")
	}
	ct := http.DetectContentType(data)
	if ct != "image/jpeg" && ct != "image/png" && ct != "image/webp" {
		return OrderPhoto{}, invalid("the photo must be a JPEG, PNG or WebP image")
	}
	if _, err := s.Q.GetExhibition(ctx, exhibitionID); err != nil {
		return OrderPhoto{}, mapErr(err)
	}
	key := "ex-order-photos/" + randomHex(12)
	if err := s.Store.PutMedia(ctx, key, ct, bytes.NewReader(data)); err != nil {
		return OrderPhoto{}, err
	}
	if err := s.Q.AddOrderPhoto(ctx, db.AddOrderPhotoParams{
		Key: key, MediaType: ct, ExhibitionID: exhibitionID, CreatedBy: pgtype.Int8{Int64: uid, Valid: uid > 0},
	}); err != nil {
		_ = s.Store.Delete(ctx, key)
		return OrderPhoto{}, mapErr(err)
	}
	out := OrderPhoto{Key: key}
	out.ViewURL, _ = s.Store.PresignView(ctx, key, ct, MediaLinkTTL)
	return out, nil
}

// OrderLinePhoto is a photo line's photo (JPEG) for the slip, or nil when it is not a JPEG or too big.
func (s *Service) OrderLinePhoto(ctx context.Context, key string) []byte {
	if s.Store == nil || key == "" {
		return nil
	}
	p, err := s.Q.GetOrderPhoto(ctx, key)
	if err != nil || p.MediaType != "image/jpeg" {
		return nil
	}
	rc, err := s.Store.Get(ctx, key)
	if err != nil {
		return nil
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, maxJobBagPhotoBytes+1))
	if err != nil || len(b) == 0 || len(b) > maxJobBagPhotoBytes {
		return nil
	}
	return b
}
