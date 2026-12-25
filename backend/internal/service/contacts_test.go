package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/rpsoftech/cad-portal/backend/internal/storage"
)

func TestShopContacts(t *testing.T) {
	s := newTestService(t)
	wa := &fakeWA{notOn: map[string]bool{"919876500022": true}}
	s.WhatsApp = wa
	ctx := context.Background()
	e := newExhibition(t, s)
	shop, err := s.AddCustomer(ctx, e.ID, CustomerInput{Name: "Ramesh", ShopName: "Shah Jewellers", Mobile: "9876500010"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	other, _ := s.AddCustomer(ctx, 0, CustomerInput{Name: "Other", Mobile: "9876500030"}, 0)

	got, err := s.AddContacts(ctx, shop.ID, []ContactInput{
		{Name: "Suresh", Role: "owner", Mobile: "98765 00021"},
		{Name: "Manager", Role: "Manager", Mobile: "+91 9876500022"},
	}, false, 0)
	if err != nil || len(got) != 2 || got[1].Role != "manager" {
		t.Fatal(got, err)
	}
	// Another customer's own number is refused and named.
	var nte *NumberTakenError
	if _, err := s.AddContacts(ctx, shop.ID, []ContactInput{{Mobile: "9876500030"}}, false, 0); !errors.As(err, &nte) || nte.CustomerID != other.ID || nte.Movable {
		t.Fatalf("taken: %v", err)
	}
	if _, err := s.AddContacts(ctx, shop.ID, []ContactInput{{Mobile: "9876500010"}}, false, 0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("own number: %v", err)
	}
	// Another shop's contact can be moved here, only when asked.
	if _, err := s.AddContacts(ctx, other.ID, []ContactInput{{Mobile: "9876500021"}}, false, 0); !errors.As(err, &nte) || !nte.Movable || nte.CustomerID != shop.ID {
		t.Fatalf("movable: %v", err)
	}
	if moved, err := s.AddContacts(ctx, other.ID, []ContactInput{{Name: "Suresh", Mobile: "9876500021"}}, true, 0); err != nil || len(moved) != 1 {
		t.Fatal(moved, err)
	}

	// The queue sends the shop welcome, contact card... and one message to both new contacts at once.
	for i := 0; i < 5; i++ {
		if _, err := s.SendNextQueued(ctx); err != nil {
			t.Fatal(err)
		}
	}
	batched := ""
	for _, m := range wa.sent {
		if strings.HasPrefix(m, "919876500021,919876500022|") {
			batched = m
		}
	}
	if !strings.Contains(batched, "Shah Jewellers") {
		t.Fatalf("no batched message to the contacts in %q", wa.sent)
	}
	d, _ := s.GetCustomer(ctx, shop.ID)
	if len(d.Contacts) != 1 || d.Contacts[0].WhatsappStatus != "not_on_whatsapp" {
		t.Errorf("contacts = %+v", d.Contacts)
	}
	if d.WhatsappStatus != "on_whatsapp" {
		t.Errorf("the shop's own number answered on the welcome: %q", d.WhatsappStatus)
	}
	// Staff check against the visiting card, and opt-out, per number.
	k := d.Contacts[0]
	list, err := s.UpdateContact(ctx, shop.ID, k.ID, ContactUpdate{Name: "Manager", Role: "manager", StaffChecked: true, OptedOut: true}, 0)
	if err != nil || !list[0].StaffCheckedAt.Valid || !list[0].OptedOut {
		t.Fatal(list, err)
	}
	if c, err := s.SetStaffCheck(ctx, shop.ID, true, 0); err != nil || !c.StaffCheckedAt.Valid {
		t.Fatal(c, err)
	}
	if err := s.DeleteContact(ctx, other.ID, k.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a contact is deleted only from its own customer: %v", err)
	}
	if err := s.DeleteContact(ctx, shop.ID, k.ID); err != nil {
		t.Fatal(err)
	}
}

func TestCardPhoto(t *testing.T) {
	s := newTestService(t)
	s.Store = storage.NewMemory()
	ctx := context.Background()
	c, _ := s.AddCustomer(ctx, 0, CustomerInput{Name: "Card", Mobile: "9876500040"}, 0)
	if _, err := s.SetCardPhoto(ctx, c.ID, []byte("not a picture")); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	png := []byte("\x89PNG\r\n\x1a\n0000000000000000")
	got, err := s.SetCardPhoto(ctx, c.ID, png)
	if err != nil || got.CardPhotoType != "image/png" || got.CardPhotoKey == "" {
		t.Fatal(got, err)
	}
	if d, _ := s.GetCustomer(ctx, c.ID); d.CardPhotoURL == "" {
		t.Error("the card photo has a link")
	}
}
