package service

import (
	"context"
	"errors"
	"testing"
)

// Keyur, Dec 26: an order made on a phone without internet gets its number when the phone is back
// online. A phone that sends it again (an answer lost on the way) must not make a second order.
func TestPhoneOrderSentTwiceMakesOneOrder(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	cat := firstCategoryID(t, s, "Pendants")
	if _, err := s.CreateDesign(ctx, DesignInput{Code: "Ganesh-1-1", Name: "Ganesh", CategoryID: cat, Size: "5 inch"}); err != nil {
		t.Fatal(err)
	}
	e := newExhibition(t, s)
	c, err := s.AddCustomer(ctx, e.ID, CustomerInput{Name: "Ramesh", Mobile: "9876543210"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.AddCustomer(ctx, e.ID, CustomerInput{Name: "Suresh", Mobile: "9876543211"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	in := ExOrderInput{CustomerID: c.ID, ClientRef: "phone-7f3a2c9e", Lines: []ExOrderLineInput{{DesignCode: "Ganesh-1-1", Pieces: 2, Purity: "999"}}}
	first, err := s.CreateExhibitionOrder(ctx, e.ID, in, 0)
	if err != nil || first.Already {
		t.Fatalf("first = %+v, %v", first, err)
	}
	again, err := s.CreateExhibitionOrder(ctx, e.ID, in, 0)
	if err != nil || !again.Already || again.ID != first.ID || again.Number != first.Number {
		t.Fatalf("again = %+v, %v", again, err)
	}
	in.CustomerID = other.ID
	if _, err := s.CreateExhibitionOrder(ctx, e.ID, in, 0); !errors.Is(err, ErrConflict) {
		t.Errorf("same reference for another customer: %v", err)
	}
	if _, err := s.CreateExhibitionOrder(ctx, e.ID, ExOrderInput{CustomerID: c.ID, ClientRef: "bad ref!", Lines: in.Lines}, 0); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad reference: %v", err)
	}
	codes, err := s.StallDesignCodes(ctx)
	if err != nil || len(codes) != 1 || codes[0].Code != "Ganesh-1-1" || codes[0].Size != "5 inch" {
		t.Errorf("codes = %+v, %v", codes, err)
	}
}
