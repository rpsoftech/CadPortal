package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/rpsoftech/cad-portal/backend/internal/db"
)

// codeDigits is the minimum width of the number in a design code: LR0001. A category that
// passes 9999 designs simply gets five digits.
const codeDigits = 4

var prefixRE = regexp.MustCompile(`^[A-Z]{1,6}$`)

// normalizePrefix upper-cases and checks a category code prefix. Empty means "not set yet".
func normalizePrefix(p string) (string, error) {
	p = strings.ToUpper(strings.TrimSpace(p))
	if p != "" && !prefixRE.MatchString(p) {
		return "", invalid("code prefix must be 1 to 6 letters, for example LR")
	}
	return p, nil
}

// FormatCode builds a design code from a category prefix and number.
func FormatCode(prefix string, n int32) string {
	return fmt.Sprintf("%s%0*d", prefix, codeDigits, n)
}

// allocateCode hands out the next free design code of a category. It must run in the same
// transaction as the design insert: the category row is locked until commit, so two creators
// never get the same number, and a rollback returns the number. Codes that are already taken
// (by hand-made designs from before numbering, or an earlier prefix) are skipped.
func allocateCode(ctx context.Context, q *db.Queries, categoryID int64) (string, error) {
	for range 10000 {
		c, err := q.NextCategoryNumber(ctx, categoryID)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", invalid("unknown category")
		}
		if err != nil {
			return "", err
		}
		if !c.CodePrefix.Valid || c.CodePrefix.String == "" {
			return "", invalid("category %q has no code prefix yet: an admin sets one in Master data", c.Name)
		}
		if !prefixRE.MatchString(c.CodePrefix.String) {
			return "", invalid("category %q has an invalid code prefix %q: an admin fixes it in Master data", c.Name, c.CodePrefix.String)
		}
		code := FormatCode(c.CodePrefix.String, c.NextSeq)
		taken, err := q.DesignCodeTaken(ctx, code)
		if err != nil {
			return "", err
		}
		if !taken {
			return code, nil
		}
	}
	return "", errors.New("no free design code found for this category")
}

// manualCodeRE is the one format for a design code typed by hand, uploaded or sent through the
// API: letters and digits, in groups joined by single hyphens or underscores, e.g. Lakshmiji-1-1.
// No spaces, so "Lakshmi ji-1-1" cannot slip in beside "Lakshmiji-1-1".
var manualCodeRE = regexp.MustCompile(`^[A-Za-z0-9]+(?:[-_][A-Za-z0-9]+)*$`)

// variationSuffixRE matches the end of a variation code (-V1, -v12). A design code may not end
// this way, or Lakshmiji-1 + V1 and a design called Lakshmiji-1-V1 would claim the same code.
var variationSuffixRE = regexp.MustCompile(`(?i)-V[0-9]+$`)

const maxManualCodeLen = 40

// NormalizeManualCode trims a typed design code and checks it against the one format. The code
// is kept as typed (capitals are not changed); uniqueness ignores capitals and is checked by
// the caller against the database.
func NormalizeManualCode(code string) (string, error) {
	code = strings.TrimSpace(code)
	switch {
	case code == "":
		return "", nil
	case len(code) < 2 || len(code) > maxManualCodeLen:
		return "", invalid("design code %q must be 2 to %d characters", code, maxManualCodeLen)
	case !manualCodeRE.MatchString(code):
		return "", invalid("design code %q may only use letters and digits, joined by single hyphens or underscores (for example Lakshmiji-1-1); no spaces", code)
	case variationSuffixRE.MatchString(code):
		return "", invalid("design code %q may not end like a variation code (-V1)", code)
	}
	return code, nil
}
