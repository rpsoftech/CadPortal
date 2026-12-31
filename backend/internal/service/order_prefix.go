package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/rpsoftech/cad-portal/backend/internal/db"
)

// The letters in front of order numbers until Settings gives others.
const (
	DefaultOrderPrefix           = "ORD-"
	DefaultExhibitionOrderPrefix = "EXO-"

	maxOrderPrefix               = 10
	settingOrderPrefix           = "order_prefix"
	settingExhibitionOrderPrefix = "exhibition_order_prefix"
)

// A prefix never ends in a digit. So a number splits in one way only into its prefix and its running
// number, and because running numbers never repeat, two orders cannot share a number however often the
// prefix changes.
var orderPrefixForm = regexp.MustCompile(`^([A-Z0-9][A-Z0-9-]*)?$`)

// formatOrderNumber builds ORD-0001; the number grows past four digits rather than being cut.
func formatOrderNumber(prefix string, seq int32) string { return fmt.Sprintf("%s%04d", prefix, seq) }

// nextOrderNumber hands out the next number of a production order. The counter row stays locked until
// commit, so there are no gaps and the prefix cannot change in between.
func nextOrderNumber(ctx context.Context, q *db.Queries) (int32, string, error) {
	seq, err := q.NextOrderNumber(ctx)
	if err != nil {
		return 0, "", err
	}
	p, err := q.OrderPrefix(ctx, db.OrderPrefixParams{Key: settingOrderPrefix, Fallback: DefaultOrderPrefix})
	return seq, formatOrderNumber(p, seq), err
}

// nextExhibitionOrderNumber is nextOrderNumber for the orders taken at an exhibition.
func nextExhibitionOrderNumber(ctx context.Context, q *db.Queries) (int32, string, error) {
	seq, err := q.NextExhibitionOrderSeq(ctx)
	if err != nil {
		return 0, "", err
	}
	p, err := q.OrderPrefix(ctx, db.OrderPrefixParams{Key: settingExhibitionOrderPrefix, Fallback: DefaultExhibitionOrderPrefix})
	return seq, formatOrderNumber(p, seq), err
}

func cleanOrderPrefix(v string) (string, error) {
	v = strings.ToUpper(strings.TrimSpace(v))
	if len(v) > maxOrderPrefix || !orderPrefixForm.MatchString(v) {
		return "", invalid("the letters before an order number are at most %d letters, digits and dashes, and do not start with a dash", maxOrderPrefix)
	}
	if v != "" && v[len(v)-1] >= '0' && v[len(v)-1] <= '9' {
		return "", invalid("the letters before an order number cannot end in a digit: put a dash after it, like %s-", v)
	}
	return v, nil
}

// saveOrderPrefixes stores the prefixes for new orders. The two kinds count on their own, so they may
// never use the same prefix, not even one the other kind used before.
func saveOrderPrefixes(ctx context.Context, q *db.Queries, in SettingsInput, by pgtype.Int8) error {
	if in.OrderPrefix == nil && in.ExhibitionOrderPrefix == nil {
		return nil
	}
	if _, err := q.LockOrderCounters(ctx); errors.Is(err, pgx.ErrNoRows) {
		return errors.New("an order counter has no row: the order letters were not changed")
	} else if err != nil {
		return err
	}
	st, err := readSettings(ctx, q)
	if err != nil {
		return err
	}
	next := [2]string{st.orderPrefix, st.exOrderPrefix}
	for i, v := range []*string{in.OrderPrefix, in.ExhibitionOrderPrefix} {
		if v == nil {
			continue
		}
		if next[i], err = cleanOrderPrefix(*v); err != nil {
			return err
		}
	}
	if next == [2]string{st.orderPrefix, st.exOrderPrefix} {
		return nil
	}
	if next[0] == next[1] {
		return invalid("orders and exhibition orders need different letters, or two orders would get the same number")
	}
	taken, err := q.ExhibitionOrderPrefixUsed(ctx, next[0])
	if err != nil {
		return err
	}
	if taken {
		return invalid("%s is already on exhibition orders: use other letters for orders", prefixName(next[0]))
	}
	if taken, err = q.OrderPrefixUsed(ctx, next[1]); err != nil {
		return err
	}
	if taken {
		return invalid("%s is already on orders: use other letters for exhibition orders", prefixName(next[1]))
	}
	for i, key := range []string{settingOrderPrefix, settingExhibitionOrderPrefix} {
		if err := q.UpsertSetting(ctx, db.UpsertSettingParams{Key: key, Value: next[i], UpdatedBy: by}); err != nil {
			return err
		}
	}
	return nil
}

func prefixName(p string) string {
	if p == "" {
		return "a number without letters"
	}
	return p
}
