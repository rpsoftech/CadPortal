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

func TestContactCardSwitchAndTags(t *testing.T) {
	s := newTestService(t)
	wa := &fakeWA{}
	s.WhatsApp = wa
	ctx := context.Background()
	e := newExhibition(t, s)
	off := false
	m, err := s.UpdateExhibitionMessages(ctx, e.ID, ExhibitionMessagesInput{
		WelcomeTemplate: "Thanks {customer_name}. Save us: {contact_name} {contact_numbers}",
		ContactName:     "Golden Oak Jewels", ContactNumbers: "98765 00000", ContactCard: &off,
	})
	if err != nil || m.ContactCard || !strings.Contains(m.PreviewWelcome, "Save us: Golden Oak Jewels +91 9876500000") {
		t.Fatalf("%+v %v", m, err)
	}
	if _, err := s.AddCustomer(ctx, e.ID, CustomerInput{Name: "Mehul", Mobile: "9876543211"}, 0); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		s.SendNextQueued(ctx)
	}
	if len(wa.sent) != 1 || !strings.Contains(wa.sent[0], "Save us: Golden Oak Jewels +91 9876500000") {
		t.Fatalf("with the card off only the welcome goes: %q", wa.sent)
	}
	// Leaving the switch out keeps it as it is.
	if m, _ := s.UpdateExhibitionMessages(ctx, e.ID, ExhibitionMessagesInput{ContactName: "Golden Oak Jewels", ContactNumbers: "98765 00000"}); m.ContactCard {
		t.Error("a save without the switch turned the card back on")
	}

	// The Settings test sends the card as a .vcf document.
	name, nums := "Golden Oak Jewels", "+91 98765 00000"
	if _, err := s.UpdateSettings(ctx, SettingsInput{ContactName: &name, ContactNumbers: &nums}, 0); err != nil {
		t.Fatal(err)
	}
	out, err := s.SendWhatsAppTestCard(ctx, OTPInput{Mobile: "9876543213"})
	if err != nil || !out.Sent || !strings.HasPrefix(wa.sent[len(wa.sent)-1], "919876543213|Golden Oak Jewels.vcf|") {
		t.Fatalf("%+v %v %q", out, err, wa.sent)
	}
}

func TestOwnContactFileAndFailedWelcomeRetry(t *testing.T) {
	s := newTestService(t)
	wa := &fakeWA{fail: errors.New("WhatsApp server answered 404")}
	s.WhatsApp = wa
	ctx := context.Background()
	e := newExhibition(t, s)
	if _, err := s.SetExhibitionContactFile(ctx, e.ID, "card.vcf", []byte("hello")); !errors.Is(err, ErrInvalid) {
		t.Fatalf("not a vCard: %v", err)
	}
	if _, err := s.SetExhibitionContactFile(ctx, e.ID, "big.vcf", append([]byte("BEGIN:VCARD\n"), make([]byte, 101<<10)...)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("too big: %v", err)
	}
	card := []byte("\ufeffBEGIN:VCARD\r\nVERSION:3.0\r\nFN:Golden Oak\r\nTEL:+919876500000\r\nEND:VCARD\r\n")
	m, err := s.SetExhibitionContactFile(ctx, e.ID, "Golden Oak (shop).vcf", card)
	if err != nil || m.ContactFile != "Golden Oak shop.vcf" {
		t.Fatalf("%+v %v", m, err)
	}
	// A welcome that failed is sent again on the next visit.
	if _, err := s.AddCustomer(ctx, e.ID, CustomerInput{Name: "Mehul", Mobile: "9876543211"}, 0); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		s.SendNextQueued(ctx)
	}
	wa.fail = nil
	if _, err := s.AddCustomer(ctx, e.ID, CustomerInput{Name: "Mehul", Mobile: "9876543211"}, 0); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		s.SendNextQueued(ctx)
	}
	if len(wa.sent) != 4 || !strings.HasPrefix(wa.sent[2], "919876543211|Dear Mehul") || !strings.HasPrefix(wa.sent[3], "919876543211|Golden Oak shop.vcf|") {
		t.Fatalf("welcome again, then the uploaded card: %q", wa.sent)
	}
	if m, err := s.SetExhibitionContactFile(ctx, e.ID, "", nil); err != nil || m.ContactFile != "" {
		t.Errorf("remove: %+v %v", m, err)
	}
}
