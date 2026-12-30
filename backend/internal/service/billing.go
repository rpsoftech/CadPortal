package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"

	"github.com/rpsoftech/cad-portal/backend/internal/calc"
	"github.com/rpsoftech/cad-portal/backend/internal/db"
)

// Bare billing: estimate slips for sale, purchase and opening stock. Never a tax invoice. Documents
// are cancelled and brought back, never deleted.

const (
	BillSale     = "sale"
	BillPurchase = "purchase"
	BillOpening  = "opening"

	BillActive    = "active"
	BillCancelled = "cancelled"

	MaxBillingLines = 200
	maxBillNameLen  = 200
	maxMobileLen    = 30
)

var billPrefix = map[string]string{BillSale: "EST", BillPurchase: "PUR", BillOpening: "OPN"}

// FormatBillingNumber is EST-0001, PUR-0001 or OPN-0001.
func FormatBillingNumber(kind string, seq int32) string {
	return fmt.Sprintf("%s-%04d", billPrefix[kind], seq)
}

type BillingLineInput struct {
	DesignCode   string          `json:"design_code"`
	ItemName     string          `json:"item_name"`
	CategoryID   *int64          `json:"category_id"`
	Pieces       *int32          `json:"pieces"`
	Purity       string          `json:"purity"`
	Metal        string          `json:"metal"`
	GrossWeightG decimal.Decimal `json:"gross_weight_g"`
	NetWeightG   decimal.Decimal `json:"net_weight_g"`
	Touch        decimal.Decimal `json:"touch"`
	WastagePct   decimal.Decimal `json:"wastage_pct"`
	LabourType   string          `json:"labour_type"`
	LabourValue  decimal.Decimal `json:"labour_value"`
}

type BillingInput struct {
	Kind        string             `json:"kind"` // on create only
	DocDate     string             `json:"doc_date"`
	CustomerID  *int64             `json:"customer_id"`
	PartyName   string             `json:"party_name"`
	PartyMobile string             `json:"party_mobile"`
	Notes       string             `json:"notes"`
	Lines       []BillingLineInput `json:"lines"`
	UpdatedAt   *time.Time         `json:"updated_at"` // on update: as read
}

type BillingLine struct {
	Position     int32           `json:"position"`
	DesignCode   string          `json:"design_code"`
	ItemName     string          `json:"item_name"`
	CategoryID   *int64          `json:"category_id"`
	CategoryName string          `json:"category_name"`
	Pieces       *int32          `json:"pieces"`
	Purity       string          `json:"purity"`
	Metal        string          `json:"metal"`
	GrossWeightG decimal.Decimal `json:"gross_weight_g"`
	NetWeightG   decimal.Decimal `json:"net_weight_g"`
	Touch        decimal.Decimal `json:"touch"`
	WastagePct   decimal.Decimal `json:"wastage_pct"`
	LabourType   string          `json:"labour_type"`
	LabourValue  decimal.Decimal `json:"labour_value"`
	FineG        decimal.Decimal `json:"fine_g"`
	LabourRs     decimal.Decimal `json:"labour_rs"`
}

// BillingSummary is a document without its lines, as listed.
type BillingSummary struct {
	ID            int64              `json:"id"`
	Kind          string             `json:"kind"`
	Number        string             `json:"number"`
	DocDate       string             `json:"doc_date"`
	CustomerID    *int64             `json:"customer_id"`
	PartyName     string             `json:"party_name"`
	PartyMobile   string             `json:"party_mobile"`
	Notes         string             `json:"notes"`
	Status        string             `json:"status"`
	CreatedByName string             `json:"created_by_name"`
	CreatedAt     time.Time          `json:"created_at"`
	UpdatedAt     time.Time          `json:"updated_at"`
	Totals        calc.BillingTotals `json:"totals"`
}

type BillingDoc struct {
	BillingSummary
	Lines []BillingLine `json:"lines"`
}

type BillingItem struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	CategoryID  int64  `json:"category_id"`
	LockedAlloy string `json:"locked_alloy"`
}

func optInt8(v *int64) pgtype.Int8 {
	if v == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: *v, Valid: true}
}

// billingHeader checks the header and fills the party from the customer.
func billingHeader(ctx context.Context, q *db.Queries, kind string, in BillingInput) (db.UpdateBillingDocParams, error) {
	var h db.UpdateBillingDocParams
	notes, err := checkNotes(in.Notes)
	if err != nil {
		return h, err
	}
	h.Notes = notes
	if d := strings.TrimSpace(in.DocDate); d != "" {
		t, err := time.Parse(dateLayout, d)
		if err != nil || t.Year() < 2000 || t.Year() > 9999 {
			return h, invalid("doc_date must be a date like 2026-12-31")
		}
		h.DocDate = pgtype.Date{Time: t, Valid: true}
	}
	if kind == BillOpening {
		return h, nil // opening stock has no party
	}
	name, mobile := strings.TrimSpace(in.PartyName), strings.TrimSpace(in.PartyMobile)
	if in.CustomerID != nil {
		c, err := q.GetCustomer(ctx, *in.CustomerID)
		if errors.Is(err, pgx.ErrNoRows) {
			return h, invalid("unknown customer")
		}
		if err != nil {
			return h, err
		}
		name, mobile = c.Name, "+"+c.CountryCode+" "+c.Mobile
		h.CustomerID = optInt8(in.CustomerID)
	}
	switch {
	case name == "" || utf8.RuneCountInString(name) > maxBillNameLen:
		return h, invalid("party_name is required (at most %d characters)", maxBillNameLen)
	case utf8.RuneCountInString(mobile) > maxMobileLen:
		return h, invalid("party_mobile is at most %d characters", maxMobileLen)
	}
	h.PartyName, h.PartyMobile = name, mobile
	return h, nil
}

// billingLines checks the lines against the catalog and computes fine weight and labour. old are the
// document's lines before an edit: a design deleted since then stays on the line it was on.
func billingLines(ctx context.Context, q *db.Queries, kind string, in []BillingLineInput, old []db.BillingLine) ([]db.InsertBillingLineParams, error) {
	if len(in) == 0 || len(in) > MaxBillingLines {
		return nil, invalid("a document has 1 to %d lines", MaxBillingLines)
	}
	kept := map[string]db.BillingLine{}
	for _, l := range old {
		if l.DesignCode != "" {
			kept[strings.ToLower(l.DesignCode)] = l
		}
	}
	out := make([]db.InsertBillingLineParams, 0, len(in))
	var unknown []string
	for i, l := range in {
		n := i + 1
		p := db.InsertBillingLineParams{
			Kind: kind, Position: int32(n), ItemName: strings.TrimSpace(l.ItemName), Purity: strings.TrimSpace(l.Purity),
			Metal: l.Metal, GrossWeightG: l.GrossWeightG, NetWeightG: l.NetWeightG, Touch: l.Touch, WastagePct: l.WastagePct,
			LabourType: l.LabourType, LabourValue: l.LabourValue,
		}
		categoryID := l.CategoryID
		if code := strings.TrimSpace(l.DesignCode); code != "" {
			d, err := q.FindBillingDesign(ctx, code)
			switch {
			case errors.Is(err, pgx.ErrNoRows):
				o, ok := kept[strings.ToLower(code)]
				if !ok {
					unknown = append(unknown, code)
					continue
				}
				p.DesignID, p.DesignCode = o.DesignID, o.DesignCode
				if p.ItemName == "" {
					p.ItemName = o.ItemName
				}
				if categoryID == nil && o.CategoryID.Valid {
					categoryID = &o.CategoryID.Int64
				}
			case err != nil:
				return nil, err
			default:
				p.DesignID, p.DesignCode = pgtype.Int8{Int64: d.ID, Valid: true}, d.Code
				categoryID = &d.CategoryID
				if d.LockedAlloy != "" {
					if p.Purity != "" && !strings.EqualFold(p.Purity, d.LockedAlloy) {
						return nil, invalid("line %d (%s): this design is made only in %s", n, d.Code, d.LockedAlloy)
					}
					p.Purity = d.LockedAlloy
				}
				if p.ItemName == "" {
					p.ItemName = d.Name
				}
				if p.ItemName == "" {
					p.ItemName = d.Code
				}
			}
		}
		if categoryID != nil {
			name, err := q.GetBillingCategoryName(ctx, *categoryID)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, invalid("line %d: unknown category", n)
			}
			if err != nil {
				return nil, err
			}
			p.CategoryID, p.CategoryName = optInt8(categoryID), name
		}
		if l.Pieces != nil {
			if *l.Pieces < 1 || *l.Pieces > maxPieces {
				return nil, invalid("line %d: pieces must be 1 to %d", n, maxPieces)
			}
			p.Pieces = pgtype.Int4{Int32: *l.Pieces, Valid: true}
		}
		if kind == BillOpening {
			if !p.CategoryID.Valid || !p.Pieces.Valid {
				return nil, invalid("line %d: opening stock needs a category and pieces", n)
			}
			if p.ItemName == "" {
				p.ItemName = p.CategoryName
			}
		}
		switch {
		case p.ItemName == "" || utf8.RuneCountInString(p.ItemName) > maxBillNameLen:
			return nil, invalid("line %d: item_name is required (at most %d characters)", n, maxBillNameLen)
		case utf8.RuneCountInString(p.Purity) > maxPurityLen:
			return nil, invalid("line %d: purity is at most %d characters", n, maxPurityLen)
		}
		c := calc.BillingInput{
			Metal: p.Metal, Gross: p.GrossWeightG, Net: p.NetWeightG, Touch: p.Touch, Wastage: p.WastagePct,
			LabourType: p.LabourType, LabourValue: p.LabourValue,
		}
		if err := c.Check(); err != nil {
			return nil, invalid("line %d: %s", n, err)
		}
		p.FineG, p.LabourRs = c.Amounts()
		out = append(out, p)
	}
	if len(unknown) > 0 {
		return nil, &UnknownDesignsError{Codes: unknown}
	}
	return out, nil
}

func writeBillingLines(ctx context.Context, q *db.Queries, docID int64, lines []db.InsertBillingLineParams) error {
	if err := q.DeleteBillingLines(ctx, docID); err != nil {
		return err
	}
	for _, l := range lines {
		l.DocID = docID
		if err := q.InsertBillingLine(ctx, l); err != nil {
			return mapErr(err)
		}
	}
	return nil
}

// CreateBillingDoc numbers and stores a document; a failed create uses no number.
func (s *Service) CreateBillingDoc(ctx context.Context, in BillingInput, uid int64) (BillingDoc, error) {
	if billPrefix[in.Kind] == "" {
		return BillingDoc{}, invalid("kind is sale, purchase or opening")
	}
	var id int64
	err := s.inTx(ctx, func(q *db.Queries) error {
		h, err := billingHeader(ctx, q, in.Kind, in)
		if err != nil {
			return err
		}
		if !h.DocDate.Valid {
			today, err := time.Parse(dateLayout, s.ExhibitionDay(time.Now()))
			if err != nil {
				return err
			}
			h.DocDate = pgtype.Date{Time: today, Valid: true}
		}
		lines, err := billingLines(ctx, q, in.Kind, in.Lines, nil)
		if err != nil {
			return err
		}
		seq, err := q.NextBillingSeq(ctx, in.Kind) // locks the counter row until commit: no gaps
		if err != nil {
			return err
		}
		id, err = q.InsertBillingDoc(ctx, db.InsertBillingDocParams{
			Kind: in.Kind, Seq: seq, Number: FormatBillingNumber(in.Kind, seq), DocDate: h.DocDate, CustomerID: h.CustomerID,
			PartyName: h.PartyName, PartyMobile: h.PartyMobile, Notes: h.Notes,
			CreatedBy: pgtype.Int8{Int64: uid, Valid: uid > 0},
		})
		if err != nil {
			return mapErr(err)
		}
		return writeBillingLines(ctx, q, id, lines)
	})
	if err != nil {
		return BillingDoc{}, err
	}
	return s.GetBillingDoc(ctx, id)
}

// UpdateBillingDoc replaces the header and the lines. The kind and number never change. in.UpdatedAt
// must be the stored one, so that one person's edit never silently overwrites another's.
func (s *Service) UpdateBillingDoc(ctx context.Context, id int64, in BillingInput) (BillingDoc, error) {
	if in.UpdatedAt == nil {
		return BillingDoc{}, invalid("updated_at is required: send it as read")
	}
	err := s.inTx(ctx, func(q *db.Queries) error {
		cur, err := q.GetBillingDocForUpdate(ctx, id)
		if err != nil {
			return mapErr(err)
		}
		if cur.Status == BillCancelled {
			return conflictf("a cancelled document cannot be edited; bring it back first")
		}
		if !cur.UpdatedAt.Time.Equal(*in.UpdatedAt) {
			return conflictf("changed by someone else, reload")
		}
		h, err := billingHeader(ctx, q, cur.Kind, in)
		if err != nil {
			return err
		}
		h.ID = id
		if !h.DocDate.Valid {
			h.DocDate = cur.DocDate
		}
		old, err := q.ListBillingLines(ctx, []int64{id})
		if err != nil {
			return err
		}
		lines, err := billingLines(ctx, q, cur.Kind, in.Lines, old)
		if err != nil {
			return err
		}
		// The header is always written, so updated_at moves even when only lines changed.
		if err := q.UpdateBillingDoc(ctx, h); err != nil {
			return mapErr(err)
		}
		return writeBillingLines(ctx, q, id, lines)
	})
	if err != nil {
		return BillingDoc{}, err
	}
	return s.GetBillingDoc(ctx, id)
}

// SetBillingStatus cancels a document or brings it back. Setting the status it has changes nothing.
func (s *Service) SetBillingStatus(ctx context.Context, id int64, status string) (BillingDoc, error) {
	if status != BillActive && status != BillCancelled {
		return BillingDoc{}, invalid("status is active or cancelled")
	}
	err := s.inTx(ctx, func(q *db.Queries) error {
		cur, err := q.GetBillingDocForUpdate(ctx, id)
		if err != nil {
			return mapErr(err)
		}
		if cur.Status == status {
			return nil
		}
		return q.SetBillingDocStatus(ctx, db.SetBillingDocStatusParams{ID: id, Status: status})
	})
	if err != nil {
		return BillingDoc{}, err
	}
	return s.GetBillingDoc(ctx, id)
}

func billingSummary(r db.GetBillingDocRow) BillingSummary {
	return BillingSummary{
		ID: r.ID, Kind: r.Kind, Number: r.Number, DocDate: r.DocDate.Time.Format(dateLayout), CustomerID: int8Ptr(r.CustomerID),
		PartyName: r.PartyName, PartyMobile: r.PartyMobile, Notes: r.Notes, Status: r.Status, CreatedByName: r.CreatedByName,
		CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
}

func addBillingTotals(t *calc.BillingTotals, l db.BillingLine) {
	t.Add(l.Metal, l.GrossWeightG, l.NetWeightG, l.FineG, l.LabourRs, l.Pieces.Int32)
}

func (s *Service) GetBillingDoc(ctx context.Context, id int64) (BillingDoc, error) {
	r, err := s.Q.GetBillingDoc(ctx, id)
	if err != nil {
		return BillingDoc{}, mapErr(err)
	}
	rows, err := s.Q.ListBillingLines(ctx, []int64{id})
	if err != nil {
		return BillingDoc{}, err
	}
	d := BillingDoc{BillingSummary: billingSummary(r), Lines: make([]BillingLine, 0, len(rows))}
	for _, l := range rows {
		var pieces *int32
		if l.Pieces.Valid {
			pieces = &l.Pieces.Int32
		}
		d.Lines = append(d.Lines, BillingLine{
			Position: l.Position, DesignCode: l.DesignCode, ItemName: l.ItemName, CategoryID: int8Ptr(l.CategoryID),
			CategoryName: l.CategoryName, Pieces: pieces, Purity: l.Purity, Metal: l.Metal, GrossWeightG: l.GrossWeightG,
			NetWeightG: l.NetWeightG, Touch: l.Touch, WastagePct: l.WastagePct, LabourType: l.LabourType,
			LabourValue: l.LabourValue, FineG: l.FineG, LabourRs: l.LabourRs,
		})
		addBillingTotals(&d.Totals, l)
	}
	return d, nil
}

// ListBillingDocs lists documents newest first, with their totals, and the number matching.
func (s *Service) ListBillingDocs(ctx context.Context, kind, status, q string, limit, offset int32) ([]BillingSummary, int64, error) {
	if kind != "" && billPrefix[kind] == "" {
		return nil, 0, invalid("unknown kind %q", kind)
	}
	if status != "" && status != BillActive && status != BillCancelled {
		return nil, 0, invalid("unknown status %q", status)
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := s.Q.ListBillingDocs(ctx, db.ListBillingDocsParams{
		Kind: kind, Status: status, Q: likeEscaper.Replace(strings.TrimSpace(q)), Lim: limit, Off: offset,
	})
	if err != nil {
		return nil, 0, mapErr(err)
	}
	out := make([]BillingSummary, 0, len(rows))
	ids := make([]int64, 0, len(rows))
	at := map[int64]int{}
	var total int64
	for i, r := range rows {
		total = r.TotalCount
		out = append(out, billingSummary(db.GetBillingDocRow{
			ID: r.ID, Kind: r.Kind, Number: r.Number, DocDate: r.DocDate, CustomerID: r.CustomerID, PartyName: r.PartyName,
			PartyMobile: r.PartyMobile, Notes: r.Notes, Status: r.Status, CreatedByName: r.CreatedByName,
			CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		}))
		ids = append(ids, r.ID)
		at[r.ID] = i
	}
	lines, err := s.Q.ListBillingLines(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	for _, l := range lines {
		addBillingTotals(&out[at[l.DocID]].Totals, l)
	}
	return out, total, nil
}

// SearchBillingItems offers up to 10 designs for the item box.
func (s *Service) SearchBillingItems(ctx context.Context, q string) ([]BillingItem, error) {
	rows, err := s.Q.SearchBillingItems(ctx, likeEscaper.Replace(strings.TrimSpace(q)))
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]BillingItem, 0, len(rows))
	for _, r := range rows {
		out = append(out, BillingItem(r))
	}
	return out, nil
}

// BillingPrintedAt is the time printed on a slip, in the exhibition's time zone.
func (s *Service) BillingPrintedAt(now time.Time) string {
	return now.In(s.exhibitionTZ()).Format("02 Jan 2006 15:04")
}
