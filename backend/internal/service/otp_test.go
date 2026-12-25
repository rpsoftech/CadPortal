package service

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
)

var sixDigits = regexp.MustCompile(`\b\d{6}\b`)

func lastCode(t *testing.T, wa *fakeWA) string {
	t.Helper()
	if len(wa.sent) == 0 {
		t.Fatal("nothing was sent")
	}
	code := sixDigits.FindString(wa.sent[len(wa.sent)-1])
	if code == "" {
		t.Fatalf("no code in %q", wa.sent[len(wa.sent)-1])
	}
	return code
}

func TestVisitorFormWithWhatsAppCode(t *testing.T) {
	s := newTestService(t)
	wa := &fakeWA{}
	s.WhatsApp = wa
	ctx := context.Background()
	e := newExhibition(t, s)
	if pe, _ := s.GetPublicExhibition(ctx, e.VisitorToken); !pe.OTPRequired {
		t.Fatal("with WhatsApp set up the form asks for a code")
	}
	in := CustomerInput{Name: "Ramesh", Mobile: "98765 43210", City: "Surat"}
	if _, err := s.SubmitVisitorForm(ctx, e.VisitorToken, in); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a form without a checked number must be refused: %v", err)
	}

	sent, err := s.SendVisitorOTP(ctx, e.VisitorToken, OTPInput{Mobile: "+91 98765 43210"}, "10.0.0.1")
	if err != nil || sent.CountryCode != "91" || sent.Mobile != "9876543210" {
		t.Fatal(sent, err)
	}
	if !strings.HasPrefix(wa.sent[0], "919876543210|") || !strings.Contains(wa.sent[0], "GGJS 2026") {
		t.Errorf("code went as %q", wa.sent[0])
	}
	code := lastCode(t, wa)
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	if _, err := s.CheckVisitorOTP(ctx, e.VisitorToken, OTPInput{Mobile: "9876543210", Code: wrong}); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "4 tries left") {
		t.Fatalf("wrong code: %v", err)
	}
	ok, err := s.CheckVisitorOTP(ctx, e.VisitorToken, OTPInput{Mobile: "9876543210", Code: code})
	if err != nil || ok.Proof == "" || ok.Known != nil {
		t.Fatal(ok, err)
	}
	in.OTPProof = ok.Proof
	if _, err := s.SubmitVisitorForm(ctx, e.VisitorToken, in); err != nil {
		t.Fatal(err)
	}
	c, err := s.FindCustomerByPhone(ctx, "91", "9876543210")
	if err != nil || !c.WhatsappVerifiedAt.Valid || c.Name != "Ramesh" {
		t.Fatal(c, err)
	}
	if _, err := s.SubmitVisitorForm(ctx, e.VisitorToken, in); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a proof works once: %v", err)
	}

	// A returning visitor proves the number again, sees their details, and may correct them.
	if _, err := s.SendVisitorOTP(ctx, e.VisitorToken, OTPInput{Mobile: "9876543210"}, "10.0.0.1"); err != nil {
		t.Fatal(err)
	}
	ok, err = s.CheckVisitorOTP(ctx, e.VisitorToken, OTPInput{Mobile: "9876543210", Code: lastCode(t, wa)})
	if err != nil || ok.Known == nil || ok.Known.Name != "Ramesh" || ok.Known.City != "Surat" {
		t.Fatal(ok, err)
	}
	if _, err := s.SubmitVisitorForm(ctx, e.VisitorToken, CustomerInput{Name: "Ramesh Shah", Mobile: "9876543210", City: "Rajkot", OTPProof: ok.Proof}); err != nil {
		t.Fatal(err)
	}
	if c, _ := s.FindCustomerByPhone(ctx, "", "9876543210"); c.Name != "Ramesh Shah" || c.City != "Rajkot" {
		t.Errorf("a proven visitor's corrections stand: %+v", c)
	}
	// A proof for one number cannot save another.
	if _, err := s.SendVisitorOTP(ctx, e.VisitorToken, OTPInput{Mobile: "9876500001"}, "10.0.0.2"); err != nil {
		t.Fatal(err)
	}
	ok, _ = s.CheckVisitorOTP(ctx, e.VisitorToken, OTPInput{Mobile: "9876500001", Code: lastCode(t, wa)})
	if _, err := s.SubmitVisitorForm(ctx, e.VisitorToken, CustomerInput{Name: "X", Mobile: "9876500002", OTPProof: ok.Proof}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("proof used for another number: %v", err)
	}
	// Three codes per number per quarter hour.
	if _, err := s.SendVisitorOTP(ctx, e.VisitorToken, OTPInput{Mobile: "9876543210"}, "10.0.0.3"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SendVisitorOTP(ctx, e.VisitorToken, OTPInput{Mobile: "9876543210"}, "10.0.0.3"); !errors.Is(err, ErrConflict) {
		t.Fatalf("fourth code in the window: %v", err)
	}
}

func TestCodeTriesRunOut(t *testing.T) {
	s := newTestService(t)
	wa := &fakeWA{}
	s.WhatsApp = wa
	ctx := context.Background()
	if _, err := s.SendOTP(ctx, OTPPurposeStaff, 0, "", OTPInput{Mobile: "9876543210"}, "", 0); err != nil {
		t.Fatal(err)
	}
	code := lastCode(t, wa)
	wrong := "123456"
	if code == wrong {
		wrong = "654321"
	}
	for i := 0; i < otpMaxAttempts; i++ {
		if _, err := s.CheckOTP(ctx, OTPPurposeStaff, 0, OTPInput{Mobile: "9876543210", Code: wrong}); !errors.Is(err, ErrInvalid) {
			t.Fatal(err)
		}
	}
	if _, err := s.CheckOTP(ctx, OTPPurposeStaff, 0, OTPInput{Mobile: "9876543210", Code: code}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("the right code after five wrong tries must be refused: %v", err)
	}
	// A visitor code is not a staff code.
	if _, err := s.CheckOTP(ctx, OTPPurposeVisitor, 0, OTPInput{Mobile: "9876543210", Code: code}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}

func TestStaffAddWithAndWithoutCode(t *testing.T) {
	s := newTestService(t)
	wa := &fakeWA{}
	s.WhatsApp = wa
	ctx := context.Background()
	// Skipped: saved, not checked, and the skip is noted on the customer.
	c, err := s.AddCustomer(ctx, 0, CustomerInput{Name: "Skipped", Mobile: "9876500010"}, 0)
	if err != nil || c.WhatsappVerifiedAt.Valid {
		t.Fatal(c, err)
	}
	d, err := s.GetCustomer(ctx, c.ID)
	if err != nil || len(d.Remarks) != 1 || d.Remarks[0].Body != otpSkippedNotice {
		t.Fatalf("remarks = %+v, %v", d.Remarks, err)
	}
	if _, err := s.SendOTP(ctx, OTPPurposeStaff, 0, "", OTPInput{CountryCode: "44", Mobile: "07700 900123"}, "", 0); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(wa.sent[len(wa.sent)-1], "447700900123|") {
		t.Errorf("sent as %q", wa.sent[len(wa.sent)-1])
	}
	ok, err := s.CheckOTP(ctx, OTPPurposeStaff, 0, OTPInput{CountryCode: "44", Mobile: "7700900123", Code: lastCode(t, wa)})
	if err != nil {
		t.Fatal(err)
	}
	c, err = s.AddCustomer(ctx, 0, CustomerInput{Name: "UK buyer", CountryCode: "44", Mobile: "7700900123", OTPProof: ok.Proof}, 0)
	if err != nil || !c.WhatsappVerifiedAt.Valid || c.CountryCode != "44" || c.Mobile != "7700900123" {
		t.Fatal(c, err)
	}
	// The same number typed another way is the same customer.
	again, err := s.AddCustomer(ctx, 0, CustomerInput{Name: "UK buyer", Mobile: "+44 7700 900123"}, 0)
	if err != nil || !again.Existing || again.ID != c.ID {
		t.Fatal(again, err)
	}
}

func TestOTPNeedsWhatsApp(t *testing.T) {
	s := newTestService(t)
	if _, err := s.SendOTP(context.Background(), OTPPurposeStaff, 0, "", OTPInput{Mobile: "9876543210"}, "", 0); !errors.Is(err, ErrWhatsAppOff) {
		t.Fatal(err)
	}
}
