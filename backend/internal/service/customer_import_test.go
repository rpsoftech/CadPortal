package service

import (
	"context"
	"errors"
	"testing"
)

func TestImportCustomers(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	old, _ := s.AddCustomer(ctx, 0, CustomerInput{Name: "Ramesh", Mobile: "9876500050", City: ""}, 0)
	sheet := "\ufeffName,Phone,Firm,City,Type\n" +
		"Ramesh S,+91 98765 00050,Shah Jewellers,Surat,Retailer\n" +
		"Mehul,098765 00051,,Rajkot,\n" +
		"Bad,12345,,,\n" +
		"Again,9876500051,,,\n" +
		",9876500052,Only Shop,,wholesale\n" +
		"Odd type,9876500053,,,bulk\n"
	g, err := s.ImportCustomers(ctx, CustomerImportInput{CSV: sheet}, 0)
	if err != nil || g.Guess["name"] != "Name" || g.Guess["mobile"] != "Phone" || g.Guess["shop_name"] != "Firm" {
		t.Fatal(g, err)
	}
	m := map[string]string{"name": "Name", "mobile": "Phone", "shop_name": "Firm", "city": "City", "customer_type": "Type"}
	p, err := s.ImportCustomers(ctx, CustomerImportInput{CSV: sheet, Mapping: m}, 0)
	if err != nil || p.New != 2 || p.Updated != 1 || len(p.Problems) != 3 || p.Committed {
		t.Fatalf("%+v %v", p, err)
	}
	if c, _ := s.FindCustomerByPhone(ctx, "", "9876500051"); c.ID != 0 {
		t.Fatal("a preview saves nothing")
	}
	r, err := s.ImportCustomers(ctx, CustomerImportInput{CSV: sheet, Mapping: m, Commit: true}, 0)
	if err != nil || !r.Committed || r.New != 2 {
		t.Fatal(r, err)
	}
	c, _ := s.FindCustomerByPhone(ctx, "", "9876500050")
	if c.ID != old.ID || c.Name != "Ramesh S" || c.City != "Surat" || c.ShopName != "Shah Jewellers" || c.CustomerType != "retail" {
		t.Errorf("existing number updated: %+v", c)
	}
	if c, _ := s.FindCustomerByPhone(ctx, "", "9876500052"); c.Name != "Only Shop" || c.Source != "import" || c.WhatsappVerifiedAt.Valid {
		t.Errorf("shop name stands in for a missing name, imported unchecked: %+v", c)
	}
	if _, err := s.ImportCustomers(ctx, CustomerImportInput{CSV: sheet, Mapping: map[string]string{"name": "Name"}}, 0); !errors.Is(err, ErrInvalid) {
		t.Error("a mapping without the mobile column is refused")
	}
}
