package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/rpsoftech/cad-portal/backend/internal/db"
)

// A design link is a stall visitor's own page of designs (Keyur, Dec 27: "a unique link for
// specifically them... they can add to the cart... and make an order"). Staff make it for a customer
// with the categories to show and how many days it lasts. The visitor picks designs, pieces and alloy
// and sends an order request, which waits as "requested" until staff confirm or drop it. The link can
// be forwarded, so it expires, can be turned off, takes a few requests at most and shows no prices,
// weights, CAD files or other customers' data.

const (
	designLinkDays     = 7   // a link lasts this long unless staff choose 1 to 30 days
	maxDesignLinkDays  = 30  //
	maxLinkDesigns     = 600 // designs one link shows
	maxLinkRequests    = 5   // order requests one link may send
	designLinkTokenLen = 24  // random bytes; the link carries them as base64url
)

// DesignLinkInput is what staff choose: the categories to show and how many days the link lasts.
// With Send the link also goes to the customer through the WhatsApp send queue.
type DesignLinkInput struct {
	ExhibitionID int64   `json:"exhibition_id"`
	CategoryIDs  []int64 `json:"category_ids"`
	Days         int     `json:"days"`
	Send         bool    `json:"send"`
}

// DesignLink is a link as staff see it. URL holds the token and is given only when the link is made.
type DesignLink struct {
	ID             int64      `json:"id"`
	ExhibitionID   int64      `json:"exhibition_id"`
	ExhibitionName string     `json:"exhibition_name,omitempty"`
	CategoryIDs    []int64    `json:"category_ids"`
	ExpiresAt      time.Time  `json:"expires_at"`
	RevokedAt      *time.Time `json:"revoked_at,omitempty"`
	OpenedAt       *time.Time `json:"opened_at,omitempty"`
	Opens          int32      `json:"opens"`
	Requests       int32      `json:"requests"`
	Active         bool       `json:"active"`
	CreatedAt      time.Time  `json:"created_at"`
	Path           string     `json:"path,omitempty"` // /pick/<token>, only when made
	URL            string     `json:"url,omitempty"`  // with the public base address, when it is set
	QueueID        int64      `json:"queue_id,omitempty"`
}

// DesignLinkMessage is the WhatsApp message that carries a customer's design link.
func DesignLinkMessage(name, exhibition, url string) string {
	hi := "Hi, "
	if n := strings.TrimSpace(name); n != "" && n != "Visitor" {
		hi = "Hi " + n + ", "
	}
	return hi + "thank you for visiting us at " + exhibition + ". Pick the designs you like here and send us your order: " + url
}

func linkView(l db.CustomerDesignLink, now time.Time) DesignLink {
	v := DesignLink{
		ID: l.ID, ExhibitionID: l.ExhibitionID, CategoryIDs: l.CategoryIds, ExpiresAt: l.ExpiresAt.Time,
		Opens: l.Opens, Requests: l.Requests, CreatedAt: l.CreatedAt.Time,
		Active: !l.RevokedAt.Valid && now.Before(l.ExpiresAt.Time),
	}
	if l.RevokedAt.Valid {
		t := l.RevokedAt.Time
		v.RevokedAt = &t
	}
	if l.OpenedAt.Valid {
		t := l.OpenedAt.Time
		v.OpenedAt = &t
	}
	return v
}

// CreateDesignLink makes a customer's design link. The token is shown once, in the answer.
func (s *Service) CreateDesignLink(ctx context.Context, customerID int64, in DesignLinkInput, uid int64, now time.Time) (DesignLink, error) {
	if in.Days == 0 {
		in.Days = designLinkDays
	}
	if in.Days < 1 || in.Days > maxDesignLinkDays {
		return DesignLink{}, invalid("a link lasts 1 to %d days", maxDesignLinkDays)
	}
	cats := uniqueIDs(in.CategoryIDs)
	if len(cats) == 0 || len(cats) > 50 {
		return DesignLink{}, invalid("pick 1 to 50 categories to show")
	}
	cust, err := s.Q.GetCustomer(ctx, customerID)
	if err != nil {
		return DesignLink{}, mapErr(err)
	}
	base := s.publicBaseURL(ctx)
	if in.Send {
		// Everything that would stop the send is checked before the link is made.
		if s.whatsApp(ctx) == nil {
			return DesignLink{}, ErrWhatsAppOff
		}
		if cust.WhatsappOptOut {
			return DesignLink{}, conflictf("%s asked for no WhatsApp messages", cust.Name)
		}
		if base == "" {
			return DesignLink{}, conflictf("the portal's public address is not set, so the link cannot be sent; an admin sets it on the Settings screen")
		}
	}
	ex, err := s.Q.GetExhibition(ctx, in.ExhibitionID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return DesignLink{}, invalid("unknown exhibition")
		}
		return DesignLink{}, mapErr(err)
	}
	found, err := s.Q.ListCategoryNames(ctx, cats)
	if err != nil {
		return DesignLink{}, mapErr(err)
	}
	if len(found) != len(cats) {
		return DesignLink{}, invalid("a picked category no longer exists")
	}
	b := make([]byte, designLinkTokenLen)
	if _, err := rand.Read(b); err != nil {
		return DesignLink{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(b)
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return DesignLink{}, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	q := db.New(tx)
	l, err := q.CreateDesignLink(ctx, db.CreateDesignLinkParams{
		TokenHash: hashToken(token), CustomerID: customerID, ExhibitionID: in.ExhibitionID, CategoryIds: cats,
		ExpiresAt: pgtype.Timestamptz{Time: now.Add(time.Duration(in.Days) * 24 * time.Hour), Valid: true},
		CreatedBy: pgtype.Int8{Int64: uid, Valid: uid > 0},
	})
	if err != nil {
		return DesignLink{}, mapErr(err)
	}
	v := linkView(l, now)
	v.Path = "/pick/" + token
	if base != "" {
		v.URL = base + v.Path
	}
	if in.Send {
		v.QueueID, err = q.QueueWhatsapp(ctx, db.QueueWhatsappParams{
			CustomerID: pgtype.Int8{Int64: cust.ID, Valid: true}, ExhibitionID: pgtype.Int8{Int64: ex.ID, Valid: true},
			Kind: "design_link", ToNumbers: []string{WhatsAppNumber(cust.CountryCode, cust.Mobile)},
			Body: DesignLinkMessage(cust.Name, ex.Name, v.URL), CreatedBy: pgtype.Int8{Int64: uid, Valid: uid > 0},
		})
		if err != nil {
			return DesignLink{}, mapErr(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return DesignLink{}, err
	}
	return v, nil
}

// QueuedMessage is where one message in the WhatsApp send queue stands: queued, sent, failed (with
// the reason the WhatsApp server gave) or skipped.
type QueuedMessage struct {
	ID     int64      `json:"id"`
	Kind   string     `json:"kind"`
	Status string     `json:"status"`
	Error  string     `json:"error,omitempty"`
	SentAt *time.Time `json:"sent_at,omitempty"`
}

func queuedView(id int64, kind, status, errText string, sent pgtype.Timestamptz) QueuedMessage {
	m := QueuedMessage{ID: id, Kind: kind, Status: status, Error: errText}
	if sent.Valid {
		t := sent.Time
		m.SentAt = &t
	}
	return m
}

// CustomerQueuedMessage reads one of a customer's queued messages, so the screen can show whether it went.
func (s *Service) CustomerQueuedMessage(ctx context.Context, customerID, id int64) (QueuedMessage, error) {
	r, err := s.Q.GetCustomerOutboxItem(ctx, db.GetCustomerOutboxItemParams{ID: id, CustomerID: pgtype.Int8{Int64: customerID, Valid: true}})
	if err != nil {
		return QueuedMessage{}, mapErr(err)
	}
	return queuedView(r.ID, r.Kind, r.Status, r.Error, r.SentAt), nil
}

// RetryQueuedMessage puts a failed message back in the send queue when staff press Send again. Only a
// failed one can go again: nothing is retried on its own (Keyur, Dec 26).
func (s *Service) RetryQueuedMessage(ctx context.Context, customerID, id int64) (QueuedMessage, error) {
	if s.whatsApp(ctx) == nil {
		return QueuedMessage{}, ErrWhatsAppOff
	}
	r, err := s.Q.RequeueFailedOutbox(ctx, db.RequeueFailedOutboxParams{ID: id, CustomerID: pgtype.Int8{Int64: customerID, Valid: true}})
	if errors.Is(err, pgx.ErrNoRows) {
		return QueuedMessage{}, conflictf("only a message that failed can be sent again")
	}
	if err != nil {
		return QueuedMessage{}, mapErr(err)
	}
	return queuedView(r.ID, r.Kind, r.Status, r.Error, r.SentAt), nil
}

// CustomerDesignLinks lists a customer's latest links (without their tokens).
func (s *Service) CustomerDesignLinks(ctx context.Context, customerID int64, now time.Time) ([]DesignLink, error) {
	rows, err := s.Q.ListCustomerDesignLinks(ctx, customerID)
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]DesignLink, 0, len(rows))
	for _, r := range rows {
		v := linkView(db.CustomerDesignLink{
			ID: r.ID, CustomerID: r.CustomerID, ExhibitionID: r.ExhibitionID, CategoryIds: r.CategoryIds,
			ExpiresAt: r.ExpiresAt, RevokedAt: r.RevokedAt, OpenedAt: r.OpenedAt, Opens: r.Opens,
			Requests: r.Requests, CreatedAt: r.CreatedAt,
		}, now)
		v.ExhibitionName = r.ExhibitionName
		out = append(out, v)
	}
	return out, nil
}

// RevokeDesignLink turns a link off for good.
func (s *Service) RevokeDesignLink(ctx context.Context, id int64, now time.Time) (DesignLink, error) {
	l, err := s.Q.RevokeDesignLink(ctx, id)
	if err != nil {
		return DesignLink{}, mapErr(err)
	}
	return linkView(l, now), nil
}

// ErrLinkGone is a link that is expired, turned off or unknown. The visitor sees one message for all
// three, so a guessed token learns nothing.
var ErrLinkGone = fmt.Errorf("%w: this link has expired or was turned off; ask the stall for a new one", ErrNotFound)

func (s *Service) liveLink(ctx context.Context, q *db.Queries, token string, now time.Time) (db.CustomerDesignLink, error) {
	token = strings.TrimSpace(token)
	if token == "" || len(token) > 100 {
		return db.CustomerDesignLink{}, ErrLinkGone
	}
	l, err := q.GetDesignLinkByHash(ctx, hashToken(token))
	if err != nil || l.RevokedAt.Valid || !now.Before(l.ExpiresAt.Time) {
		return db.CustomerDesignLink{}, ErrLinkGone
	}
	return l, nil
}

// PublicDesign is one design as a visitor sees it on their link: no weights, prices or CAD data.
type PublicDesign struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	Size        string `json:"size"`
	Category    string `json:"category"`
	LockedAlloy string `json:"locked_alloy,omitempty"`
	PhotoURL    string `json:"photo_url,omitempty"`
}

// PublicDesignLink is the visitor's page.
type PublicDesignLink struct {
	Exhibition string         `json:"exhibition"`
	Name       string         `json:"name"` // the customer's own name, to greet them
	ExpiresAt  time.Time      `json:"expires_at"`
	Alloys     []string       `json:"alloys"`
	Designs    []PublicDesign `json:"designs"`
	Requests   int32          `json:"requests"`     // order requests sent from this link so far
	MaxRequest int            `json:"max_requests"` //
}

// OpenDesignLink is what the visitor's page shows.
func (s *Service) OpenDesignLink(ctx context.Context, token string, now time.Time) (PublicDesignLink, error) {
	l, err := s.liveLink(ctx, s.Q, token, now)
	if err != nil {
		return PublicDesignLink{}, err
	}
	e, err := s.Q.GetExhibition(ctx, l.ExhibitionID)
	if err != nil {
		return PublicDesignLink{}, mapErr(err)
	}
	c, err := s.Q.GetCustomer(ctx, l.CustomerID)
	if err != nil {
		return PublicDesignLink{}, mapErr(err)
	}
	rows, err := s.Q.ListLinkDesigns(ctx, db.ListLinkDesignsParams{CategoryIds: l.CategoryIds, Lim: maxLinkDesigns})
	if err != nil {
		return PublicDesignLink{}, mapErr(err)
	}
	metals, err := s.Q.ListActiveMetals(ctx)
	if err != nil {
		return PublicDesignLink{}, mapErr(err)
	}
	out := PublicDesignLink{
		Exhibition: e.Name, ExpiresAt: l.ExpiresAt.Time, Designs: make([]PublicDesign, 0, len(rows)),
		Alloys: make([]string, 0, len(metals)), Requests: l.Requests, MaxRequest: maxLinkRequests,
	}
	if c.Name != "Visitor" {
		out.Name = c.Name
	}
	for _, m := range metals {
		out.Alloys = append(out.Alloys, m.Code)
	}
	for _, r := range rows {
		d := PublicDesign{Code: r.Code, Name: r.Name, Size: r.Size, Category: r.Category, LockedAlloy: r.LockedAlloy}
		if r.ThumbKey != "" && s.Store != nil {
			d.PhotoURL, _ = s.Store.PresignView(ctx, r.ThumbKey, "image/jpeg", StallAssetLinkTTL)
		}
		out.Designs = append(out.Designs, d)
	}
	if err := s.Q.MarkDesignLinkOpened(ctx, l.ID); err != nil {
		return PublicDesignLink{}, mapErr(err)
	}
	return out, nil
}

// LinkOrderInput is the visitor's cart: designs (by code), pieces and alloy, and a note.
type LinkOrderInput struct {
	Notes string `json:"notes"`
	Lines []struct {
		DesignCode string `json:"design_code"`
		Pieces     int32  `json:"pieces"`
		Purity     string `json:"purity"`
	} `json:"lines"`
}

// LinkOrderSent is what the visitor is told after sending.
type LinkOrderSent struct {
	Number string `json:"number"`
	Pieces int32  `json:"pieces"`
}

// SendLinkOrder turns the visitor's cart into an order request for staff to confirm. Only designs the
// link shows can be asked for.
func (s *Service) SendLinkOrder(ctx context.Context, token string, in LinkOrderInput, now time.Time) (LinkOrderSent, error) {
	notes, err := checkNotes(in.Notes)
	if err != nil {
		return LinkOrderSent{}, err
	}
	if utf8.RuneCountInString(notes) > 500 {
		return LinkOrderSent{}, invalid("the note is at most 500 characters")
	}
	var out LinkOrderSent
	err = s.inTx(ctx, func(q *db.Queries) error {
		l, err := s.liveLink(ctx, q, token, now)
		if err != nil {
			return err
		}
		lines := make([]ExOrderLineInput, 0, len(in.Lines))
		for _, x := range in.Lines {
			lines = append(lines, ExOrderLineInput{DesignCode: x.DesignCode, Pieces: x.Pieces, Purity: x.Purity})
		}
		resolved, err := resolveExOrderLines(ctx, q, l.ExhibitionID, lines)
		if err != nil {
			return err
		}
		shown, err := q.ListLinkDesigns(ctx, db.ListLinkDesignsParams{CategoryIds: l.CategoryIds, Lim: maxLinkDesigns})
		if err != nil {
			return err
		}
		onLink := map[int64]bool{}
		for _, d := range shown {
			onLink[d.ID] = true
		}
		alloys, err := q.ListActiveMetals(ctx)
		if err != nil {
			return err
		}
		known := map[string]bool{}
		for _, m := range alloys {
			known[strings.ToLower(m.Code)] = true
		}
		for i, r := range resolved {
			if !onLink[r.designID] {
				return invalid("line %d (%s) is not on this link", i+1, r.code)
			}
			if !known[strings.ToLower(r.pure)] {
				return invalid("line %d (%s): pick an alloy from the list", i+1, r.code)
			}
		}
		if _, err := q.CountDesignLinkRequest(ctx, db.CountDesignLinkRequestParams{ID: l.ID, MaxRequests: maxLinkRequests}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return conflictf("this link has sent its %d order requests; ask the stall for a new one", maxLinkRequests)
			}
			return err
		}
		seq, err := q.NextExhibitionOrderSeq(ctx)
		if err != nil {
			return err
		}
		o, err := q.CreateRequestedOrder(ctx, db.CreateRequestedOrderParams{
			Seq: seq, Number: FormatExhibitionOrderNumber(seq), ExhibitionID: l.ExhibitionID, CustomerID: l.CustomerID,
			Notes: notes, LinkID: pgtype.Int8{Int64: l.ID, Valid: true},
		})
		if err != nil {
			return err
		}
		if err := writeExOrderLines(ctx, q, o.ID, resolved); err != nil {
			return err
		}
		out.Number = o.Number
		for _, r := range resolved {
			out.Pieces += r.pieces
		}
		return nil
	})
	return out, err
}

func uniqueIDs(ids []int64) []int64 {
	seen := map[int64]bool{}
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}
