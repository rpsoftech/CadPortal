package service

import (
	"context"
	"errors"
	"sync"
	"testing"
)

func TestCleanOrderPrefix(t *testing.T) {
	for in, want := range map[string]string{"": "", " slx- ": "SLX-", "a": "A", "24-K-": "24-K-", "ABCDEFGHI-": "ABCDEFGHI-"} {
		if got, err := cleanOrderPrefix(in); err != nil || got != want {
			t.Errorf("%q = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"A1", "7", "-A", "-", "A B-", "A/B", "A_", "Ä-", "ABCDEFGHIJ-", "=A-"} {
		if got, err := cleanOrderPrefix(in); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q was taken as %q (%v)", in, got, err)
		}
	}
}

func TestOrderPrefixChangesOnlyNewOrders(t *testing.T) {
	f := newOrderFixture(t)
	ctx := context.Background()
	set := func(order, exhibition *string) error {
		_, err := f.s.UpdateSettings(ctx, SettingsInput{OrderPrefix: order, ExhibitionOrderPrefix: exhibition}, 0)
		return err
	}
	if v, err := f.s.GetSettings(ctx); err != nil || v.OrderPrefix != "ORD-" || v.ExhibitionOrderPrefix != "EXO-" {
		t.Fatalf("defaults = %+v, %v", v, err)
	}
	first := f.create(t, OrderItem{f.v1, 1})
	want := []string{"ORD-0001"}
	for i, p := range []string{"slx-", "", "NEW-"} {
		if err := set(strp(p), nil); err != nil {
			t.Fatalf("prefix %q: %v", p, err)
		}
		want = append(want, []string{"SLX-0002", "0003", "NEW-0004"}[i])
		if o := f.create(t, OrderItem{f.v1, 1}); o.Number != want[i+1] {
			t.Errorf("after %q the number is %s, want %s", p, o.Number, want[i+1])
		}
	}
	if o, err := f.s.GetOrder(ctx, first.ID); err != nil || o.Number != "ORD-0001" {
		t.Errorf("the saved order is now %q, %v", o.Number, err)
	}
	for _, n := range want { // old numbers are still found
		rows, _, err := f.s.ListOrders(ctx, "", n, nil, nil, 0, 0)
		found := false
		for _, r := range rows {
			found = found || r.Number == n
		}
		if err != nil || !found {
			t.Errorf("search %s: %d orders, %v", n, len(rows), err)
		}
	}

	// Leaving both out changes nothing, and the two kinds never share letters, now or from before.
	if v, err := f.s.UpdateSettings(ctx, SettingsInput{FirmName: strp("X")}, 0); err != nil || v.OrderPrefix != "NEW-" {
		t.Errorf("another setting changed the prefix: %+v, %v", v, err)
	}
	for _, p := range []string{"NEW-", "slx-", "", "ORD-"} {
		if err := set(nil, strp(p)); !errors.Is(err, ErrInvalid) {
			t.Errorf("exhibition orders took %q: %v", p, err)
		}
	}
	if err := set(strp("A-"), strp("A-")); !errors.Is(err, ErrInvalid) {
		t.Errorf("one prefix for both: %v", err)
	}
	if err := set(strp("ORD-"), strp("SHOW-")); err != nil {
		t.Errorf("back to the first letters: %v", err)
	}
	if _, n, err := nextExhibitionOrderNumber(ctx, f.s.Q); err != nil || n != "SHOW-0001" {
		t.Errorf("the next exhibition order is %q, %v", n, err)
	}
	// Without its counter row nothing would hold new orders back, so the letters stay as they are.
	if _, err := f.s.Pool.Exec(ctx, "DELETE FROM exhibition_order_numbering"); err != nil {
		t.Fatal(err)
	}
	if err := set(strp("Z-"), nil); err == nil {
		t.Error("the letters changed without a lock")
	}
}

// Orders saved while the prefix changes each get their own number, with no gap.
func TestOrderNumbersWhileThePrefixChanges(t *testing.T) {
	f := newOrderFixture(t)
	ctx := context.Background()
	const n = 12
	numbers := make(chan string, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			if i%4 == 0 {
				if _, err := f.s.UpdateSettings(ctx, SettingsInput{OrderPrefix: strp(string(rune('A'+i)) + "-")}, 0); err != nil {
					t.Error(err)
				}
			}
			o, err := f.s.CreateOrder(ctx, CreateOrderParams{MetalCode: "18KR", StoneCode: "2HD", Items: []OrderItem{{f.v1, 1}}})
			if err != nil {
				t.Error(err)
				return
			}
			numbers <- o.Number[len(o.Number)-4:]
		})
	}
	wg.Wait()
	close(numbers)
	seen := map[string]bool{}
	for s := range numbers {
		seen[s] = true
	}
	if len(seen) != n || !seen["0001"] || !seen["0012"] {
		t.Errorf("running numbers = %v", seen)
	}
}
