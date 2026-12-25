package service

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
)

func TestCheckTemplate(t *testing.T) {
	if _, err := checkTemplate("OTP message", "Your code", 1000, true); !errors.Is(err, ErrInvalid) {
		t.Error("an OTP message without {otp} must be refused")
	}
	if _, err := checkTemplate("welcome message", "Hi {custmer_name}", 4000, false); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "{custmer_name}") {
		t.Errorf("a misspelt tag must be named: %v", err)
	}
	if _, err := checkTemplate("welcome message", "Code {otp}", 4000, false); !errors.Is(err, ErrInvalid) {
		t.Error("{otp} belongs to the OTP message only")
	}
	if v, err := checkTemplate("welcome message", "  Hi {customer_name}\r\n", 4000, false); err != nil || v != "Hi {customer_name}" {
		t.Errorf("%q %v", v, err)
	}
	if v, err := checkContactNumbers("9876543210, 44 7700 900123"); err != nil || v != "+91 9876543210, +44 7700900123" {
		t.Errorf("contact numbers = %q %v", v, err)
	}
	card := string(ContactCard("Golden Oak Jewels", "+91 9876543210"))
	if !strings.Contains(card, "FN:Golden Oak Jewels") || !strings.Contains(card, "TEL;TYPE=CELL;waid=919876543210:+919876543210") {
		t.Errorf("card = %q", card)
	}
}

func TestWelcomeGoesOnceThroughTheQueue(t *testing.T) {
	s := newTestService(t)
	wa := &fakeWA{}
	s.WhatsApp = wa
	ctx := context.Background()
	e := newExhibition(t, s)
	if _, err := s.UpdateExhibitionMessages(ctx, e.ID, ExhibitionMessagesInput{
		WelcomeTemplate: "Hi {customer_name}, thanks for visiting {exhibition_name} ({exhibition_dates}) on {visit_time}. {group_link}",
		ContactName:     "Golden Oak Jewels", ContactNumbers: "98765 00000",
	}); err != nil {
		t.Fatal(err)
	}
	m, _ := s.GetExhibitionMessages(ctx, e.ID)
	if !strings.Contains(m.PreviewWelcome, "Hi Ramesh Shah, thanks for visiting GGJS 2026 (26 to 28 Dec 2026) on 26 Dec 2026, 3:45 PM. https://chat.whatsapp.com/abc") {
		t.Errorf("preview = %q", m.PreviewWelcome)
	}
	if !strings.Contains(m.PreviewOTP, "482913") {
		t.Errorf("otp preview = %q", m.PreviewOTP)
	}
	c, err := s.AddCustomer(ctx, e.ID, CustomerInput{Name: "Mehul", Mobile: "9876543211"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddCustomer(ctx, e.ID, CustomerInput{Name: "Mehul", Mobile: "9876543211"}, 0); err != nil {
		t.Fatal(err)
	}
	if len(wa.sent) != 0 {
		t.Fatal("queued messages wait for the queue")
	}
	for i := 0; i < 5; i++ {
		if _, err := s.SendNextQueued(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(wa.sent) != 2 {
		t.Fatalf("one welcome and one contact card, got %q", wa.sent)
	}
	if !strings.HasPrefix(wa.sent[0], "919876543211|Hi Mehul, thanks for visiting GGJS 2026") {
		t.Errorf("welcome = %q", wa.sent[0])
	}
	if !strings.HasPrefix(wa.sent[1], "919876543211|Golden Oak Jewels.vcf|") {
		t.Errorf("card = %q", wa.sent[1])
	}
	d, _ := s.GetCustomer(ctx, c.ID)
	if len(d.Queue) != 2 || d.Queue[0].Status != "sent" {
		t.Errorf("queue = %+v", d.Queue)
	}

	// Opted out: nothing more is queued, and anything still waiting is skipped.
	c2, _ := s.AddCustomer(ctx, 0, CustomerInput{Name: "Quiet", Mobile: "9876543212"}, 0)
	e2, _ := s.CreateExhibition(ctx, ExhibitionInput{Name: "Jan show", StartsOn: "2027-01-01", EndsOn: "2027-01-03"}, 0)
	if _, err := s.AddCustomer(ctx, e2.ID, CustomerInput{Name: "Quiet", Mobile: "9876543212"}, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetCustomerOptOut(ctx, c2.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SendNextQueued(ctx); err != nil {
		t.Fatal(err)
	}
	if len(wa.sent) != 2 {
		t.Errorf("an opted-out customer got %q", wa.sent[2:])
	}
	if d, _ := s.GetCustomer(ctx, c2.ID); len(d.Queue) != 1 || d.Queue[0].Status != "skipped" {
		t.Errorf("queue = %+v", d.Queue)
	}
}

func TestOTPUsesTheExhibitionWording(t *testing.T) {
	s := newTestService(t)
	wa := &fakeWA{}
	s.WhatsApp = wa
	ctx := context.Background()
	e := newExhibition(t, s)
	if _, err := s.UpdateExhibitionMessages(ctx, e.ID, ExhibitionMessagesInput{OTPTemplate: "Code {otp} for {exhibition_name}, {exhibition_address}"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SendVisitorOTP(ctx, e.VisitorToken, OTPInput{Mobile: "9876543210"}, "1.2.3.4"); err != nil {
		t.Fatal(err)
	}
	if !regexpMatch(`^919876543210\|Code \d{6} for GGJS 2026, Mumbai$`, wa.sent[0]) {
		t.Errorf("otp = %q", wa.sent[0])
	}
}

func regexpMatch(re, s string) bool {
	return regexp.MustCompile(re).MatchString(s)
}
