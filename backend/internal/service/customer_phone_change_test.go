package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/rpsoftech/cad-portal/backend/internal/db"
)

func TestChangeCustomerPhone(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	a, err := s.AddCustomer(ctx, 0, CustomerInput{Name: "Ramesh", Mobile: "9876543210"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.AddCustomer(ctx, 0, CustomerInput{Name: "Suresh", Mobile: "9876500000"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddContacts(ctx, b.ID, []ContactInput{{Name: "Ravi", Mobile: "9876500001"}}, false, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddContacts(ctx, a.ID, []ContactInput{{Name: "Office", Mobile: "9876500002"}}, false, 0); err != nil {
		t.Fatal(err)
	}
	// The old number was proven and a message waits for it.
	if err := s.Q.MarkCustomerVerified(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Q.QueueWhatsapp(ctx, db.QueueWhatsappParams{CustomerID: pgtype.Int8{Int64: a.ID, Valid: true},
		Kind: "greeting", ToNumbers: []string{"919876543210"}, Body: "hi"}); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct{ mobile, want string }{
		{"9876500000", "already the number of Suresh"},
		{"9876500001", "shop number of Suresh"},
		{"9876500002", "one of this customer's shop numbers"},
	} {
		if _, err := s.ChangeCustomerPhone(ctx, a.ID, "91", tc.mobile, 0); !errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("change to %s: %v, want conflict %q", tc.mobile, err, tc.want)
		}
	}
	if _, err := s.ChangeCustomerPhone(ctx, a.ID, "91", "987654321", 0); !errors.Is(err, ErrInvalid) {
		t.Errorf("a 9-digit Indian number: %v, want invalid", err)
	}

	got, err := s.ChangeCustomerPhone(ctx, a.ID, "", "098765 43219", 0)
	if err != nil {
		t.Fatal(err)
	}
	if got.Mobile != "9876543219" || got.CountryCode != "91" || got.WhatsappVerifiedAt.Valid || got.WhatsappStatus != "unknown" {
		t.Errorf("changed customer: %+v", got)
	}
	if c, _ := s.FindCustomerByPhone(ctx, "91", "9876543219"); c.ID != a.ID {
		t.Errorf("the new number finds the customer: %+v", c)
	}
	if _, err := s.FindCustomerByPhone(ctx, "91", "9876543210"); !errors.Is(err, ErrNotFound) {
		t.Errorf("the old number still finds someone: %v", err)
	}
	out, err := s.Q.ListCustomerOutbox(ctx, pgtype.Int8{Int64: a.ID, Valid: true})
	if err != nil || len(out) != 1 || out[0].Status != "skipped" {
		t.Errorf("the message for the old number: %+v %v", out, err)
	}
	d, err := s.GetCustomer(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range d.Remarks {
		found = found || strings.Contains(r.Body, "changed from +91 9876543210 to +91 9876543219")
	}
	if !found {
		t.Errorf("no remark records the change: %+v", d.Remarks)
	}
	// The same number again changes nothing.
	if again, err := s.ChangeCustomerPhone(ctx, a.ID, "91", "9876543219", 0); err != nil || again.Mobile != "9876543219" {
		t.Errorf("same number: %+v %v", again, err)
	}
}
