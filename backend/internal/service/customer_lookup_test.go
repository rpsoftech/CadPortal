package service

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// Staff type a visitor's number first: the lookup fills in a known customer, and a shop's other number
// (added on its customer page) finds that shop instead of starting a duplicate.
func TestStaffLookupFindsOwnAndShopNumbers(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	shop, err := s.AddCustomer(ctx, 0, CustomerInput{Name: "Mehta Jewellers", Mobile: "9876511111", City: "Rajkot", ShopName: "Mehta"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddContacts(ctx, shop.ID, []ContactInput{{Name: "Ravi", Role: "manager", Mobile: "9876522222"}}, false, 0); err != nil {
		t.Fatal(err)
	}

	own, err := s.FindCustomerByPhone(ctx, "91", " 98765-11111 ")
	if err != nil || own.ID != shop.ID || own.City != "Rajkot" || own.MatchedContact != nil {
		t.Fatalf("own number: %+v %v", own, err)
	}
	other, err := s.FindCustomerByPhone(ctx, "91", "9876522222")
	if err != nil || other.ID != shop.ID || other.MatchedContact == nil || other.MatchedContact.Name != "Ravi" {
		t.Fatalf("shop number: %+v %v", other, err)
	}
	if _, err := s.FindCustomerByPhone(ctx, "91", "9876533333"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown number: %v, want not found", err)
	}

	// Adding the shop's other number as a new customer is refused with the shop's name, not duplicated.
	_, err = s.AddCustomer(ctx, 0, CustomerInput{Name: "Ravi", Mobile: "9876522222"}, 0)
	if !errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), "Mehta Jewellers") {
		t.Errorf("adding a shop number as a customer: %v", err)
	}
	// The customer's own number still answers as the same customer.
	again, err := s.AddCustomer(ctx, 0, CustomerInput{Name: "Mehta Jewellers", Mobile: "9876511111"}, 0)
	if err != nil || !again.Existing || again.ID != shop.ID {
		t.Errorf("own number again: %+v %v", again, err)
	}
}
