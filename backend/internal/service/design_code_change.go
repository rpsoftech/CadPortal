package service

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/rpsoftech/cad-portal/backend/internal/db"
)

// An admin may change a design's number (Keyur, Dec 28: "at least admin should have a right to
// change that... for silver idols"). Everything that points at the design by its id keeps working:
// variations, CAD files, photos, liked designs, design links and stall orders. The earlier number is
// kept, so a printed tag or a typed old number still finds the design, and it stays taken for good.
// What a rename cannot change: tags already printed carry the old number in their QR code and text,
// WhatsApp messages already sent name the old number, and production orders keep the snapshot they
// were made with.

// EarlierCode is one change of a design's number.
type EarlierCode struct {
	OldCode   string    `json:"old_code"`
	NewCode   string    `json:"new_code"`
	ChangedAt time.Time `json:"changed_at"`
	ChangedBy string    `json:"changed_by,omitempty"`
}

// DesignCodeChange says what a change of number did.
type DesignCodeChange struct {
	Design            db.MasterDesign `json:"design"`
	OldCode           string          `json:"old_code"`
	VariationsRenamed int             `json:"variations_renamed"`
	OrderLinesMoved   int64           `json:"order_lines_moved"`
}

// ChangeDesignCode gives a design a new number. The number follows the rules of a typed code and must
// not be, or have been, any other design's number (capitals do not count). Variation codes follow it
// (<new>-V1), and stall order lines take the new number.
func (s *Service) ChangeDesignCode(ctx context.Context, id int64, code string, uid int64) (DesignCodeChange, error) {
	code, err := NormalizeManualCode(code)
	if err != nil {
		return DesignCodeChange{}, err
	}
	if code == "" {
		return DesignCodeChange{}, invalid("type the new design number")
	}
	var out DesignCodeChange
	err = s.inTx(ctx, func(q *db.Queries) error {
		cur, err := q.GetDesignByID(ctx, id)
		if err != nil {
			return err
		}
		if cur.Code == code {
			return invalid("%s is already this design's number", code)
		}
		taken, err := q.OtherDesignCodeTaken(ctx, db.OtherDesignCodeTakenParams{Code: code, DesignID: id})
		if err != nil {
			return err
		}
		if taken {
			return conflictf("%s is, or was, the number of another design", code)
		}
		if clash, err := q.VariationCodesTaken(ctx, db.VariationCodesTakenParams{Code: code, DesignID: id}); err != nil {
			return err
		} else if clash {
			return conflictf("a variation code of %s is already used by another design", code)
		}
		if err := q.ForgetOwnOldCode(ctx, db.ForgetOwnOldCodeParams{DesignID: id, Code: code}); err != nil {
			return err
		}
		// Only a change of capitals keeps the same number, so there is nothing earlier to keep.
		if !strings.EqualFold(cur.Code, code) {
			if err := q.AddDesignCodeHistory(ctx, db.AddDesignCodeHistoryParams{
				DesignID: id, OldCode: cur.Code, NewCode: code, ChangedBy: pgtype.Int8{Int64: uid, Valid: uid > 0},
			}); err != nil {
				return err
			}
		}
		d, err := q.SetDesignCode(ctx, db.SetDesignCodeParams{ID: id, Code: code})
		if err != nil {
			return err
		}
		vs, err := q.ListVariationsByDesign(ctx, id)
		if err != nil {
			return err
		}
		if err := q.RenameDesignVariations(ctx, db.RenameDesignVariationsParams{Code: code, DesignID: id}); err != nil {
			return err
		}
		moved, err := q.RenameExhibitionOrderLines(ctx, db.RenameExhibitionOrderLinesParams{Code: code, DesignID: pgtype.Int8{Int64: id, Valid: true}})
		if err != nil {
			return err
		}
		out = DesignCodeChange{Design: d, OldCode: cur.Code, VariationsRenamed: len(vs), OrderLinesMoved: moved}
		return nil
	})
	return out, mapErr(err)
}

// DesignEarlierCodes lists a design's earlier numbers, newest first.
func (s *Service) DesignEarlierCodes(ctx context.Context, id int64) ([]EarlierCode, error) {
	rows, err := s.Q.ListDesignCodeHistory(ctx, id)
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]EarlierCode, 0, len(rows))
	for _, r := range rows {
		out = append(out, EarlierCode{OldCode: r.OldCode, NewCode: r.NewCode, ChangedAt: r.ChangedAt.Time, ChangedBy: r.ChangedByEmail})
	}
	return out, nil
}
