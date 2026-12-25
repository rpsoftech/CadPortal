package service

import (
	"context"
	"errors"
	"fmt"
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

// proveVisitor runs the visitor's WhatsApp code check for a number and returns the proof.
func proveVisitor(t *testing.T, s *Service, wa *fakeWA, token, mobile string) string {
	t.Helper()
	ctx := context.Background()
	if _, err := s.SendVisitorOTP(ctx, token, OTPInput{Mobile: mobile}, "10.9.9.9"); err != nil {
		t.Fatal(err)
	}
	ok, err := s.CheckVisitorOTP(ctx, token, OTPInput{Mobile: mobile, Code: lastCode(t, wa)})
	if err != nil {
		t.Fatal(err)
	}
	return ok.Proof
}

func TestVisitorCodeWithoutWhatsApp(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	e := newExhibition(t, s)
	_, err := s.SendVisitorOTP(ctx, e.VisitorToken, OTPInput{Mobile: "9876543210"}, "10.0.0.1")
	if !errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), "ask our staff") || strings.Contains(err.Error(), "Settings") {
		t.Fatalf("visitor sees a plain message: %v", err)
	}
	log, err := s.WhatsAppLog(ctx, true, "otp", 0)
	if err != nil || len(log) != 1 || log[0].ToNumber != "919876543210" || !strings.Contains(log[0].Error, "not set up") {
		t.Fatalf("the admin's log shows why: %+v, %v", log, err)
	}
	if strings.Contains(log[0].Body, "0") && sixDigits.MatchString(log[0].Body) {
		t.Errorf("the log never shows a code: %q", log[0].Body)
	}
}

func TestStaffCodeSwitch(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	e := newExhibition(t, s)
	on := true
	if _, err := s.UpdateSettings(ctx, SettingsInput{StaffOTPRequired: &on}, 0); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.GetSettings(ctx); !v.StaffOTPRequired {
		t.Fatal("switch not saved")
	}
	// Without WhatsApp no code can be sent, so staff may still add people.
	if _, err := s.AddCustomer(ctx, e.ID, CustomerInput{Name: "Offline", Mobile: "9876500080"}, 0); err != nil {
		t.Fatal(err)
	}
	wa := &fakeWA{}
	s.WhatsApp = wa
	if _, err := s.AddCustomer(ctx, e.ID, CustomerInput{Name: "New", Mobile: "9876500081"}, 0); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "WhatsApp code") {
		t.Fatalf("a new number without a code: %v", err)
	}
	// A known number is still saved, so staff can record the visit.
	if _, err := s.AddCustomer(ctx, e.ID, CustomerInput{Name: "Offline", Mobile: "9876500080"}, 0); err != nil {
		t.Fatalf("known number: %v", err)
	}
	if _, err := s.SendOTP(ctx, OTPPurposeStaff, 0, "", OTPInput{Mobile: "9876500081"}, "", 0); err != nil {
		t.Fatal(err)
	}
	ok, err := s.CheckOTP(ctx, OTPPurposeStaff, 0, OTPInput{Mobile: "9876500081", Code: lastCode(t, wa)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddCustomer(ctx, e.ID, CustomerInput{Name: "New", Mobile: "9876500081", OTPProof: ok.Proof}, 0); err != nil {
		t.Fatal(err)
	}
	off := false
	s.UpdateSettings(ctx, SettingsInput{StaffOTPRequired: &off}, 0)
	if _, err := s.AddCustomer(ctx, e.ID, CustomerInput{Name: "Skipped", Mobile: "9876500082"}, 0); err != nil {
		t.Fatalf("switch off allows a save without the code: %v", err)
	}
	checked, n, _ := s.ListCustomers(ctx, CustomerFilter{Checked: "yes"})
	unchecked, m, _ := s.ListCustomers(ctx, CustomerFilter{Checked: "no"})
	if n != 1 || checked[0].Name != "New" || m != 2 {
		t.Errorf("checked filter: %d %+v / %d %+v", n, checked, m, unchecked)
	}
}

func TestWhatsAppTestMessage(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	if out, err := s.SendWhatsAppTest(ctx, OTPInput{Mobile: "9876543210"}); err != nil || out.Sent || !strings.Contains(out.Error, "not set up") {
		t.Fatalf("no settings: %+v, %v", out, err)
	}
	wa := &fakeWA{}
	s.WhatsApp = wa
	if out, err := s.SendWhatsAppTest(ctx, OTPInput{CountryCode: "+91", Mobile: "98765 43210"}); err != nil || !out.Sent || out.To != "919876543210" {
		t.Fatalf("test message: %+v, %v", out, err)
	}
	wa.notOn = map[string]bool{"919876500000": true}
	if out, _ := s.SendWhatsAppTest(ctx, OTPInput{Mobile: "9876500000"}); out.Sent || !strings.Contains(out.Error, "not be on WhatsApp") {
		t.Errorf("a number the server refuses: %+v", out)
	}
	if _, err := s.SendWhatsAppTest(ctx, OTPInput{Mobile: "12"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad number: %v", err)
	}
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
	// Five codes per number per five minutes: two went above, three more go, the sixth waits.
	for i := 0; i < 3; i++ {
		if _, err := s.SendVisitorOTP(ctx, e.VisitorToken, OTPInput{Mobile: "9876543210"}, "10.0.0.3"); err != nil {
			t.Fatalf("code %d: %v", i+3, err)
		}
	}
	if _, err := s.SendVisitorOTP(ctx, e.VisitorToken, OTPInput{Mobile: "9876543210"}, "10.0.0.3"); !errors.Is(err, ErrConflict) {
		t.Fatalf("sixth code in the window: %v", err)
	}
	// Codes older than five minutes no longer count for the number.
	if _, err := s.Pool.Exec(ctx, `UPDATE otp_challenges SET created_at = now() - interval '6 minutes' WHERE mobile = '9876543210'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SendVisitorOTP(ctx, e.VisitorToken, OTPInput{Mobile: "9876543210"}, "10.0.0.3"); err != nil {
		t.Fatalf("after five minutes: %v", err)
	}
}

// One address on the public form gets 60 codes per quarter hour across numbers; staff are not
// limited by address, and visitors on other addresses are not held up.
func TestCodesPerAddress(t *testing.T) {
	s := newTestService(t)
	s.WhatsApp = &fakeWA{}
	ctx := context.Background()
	e := newExhibition(t, s)
	for i := 0; i < otpPerIP; i++ {
		if _, err := s.SendVisitorOTP(ctx, e.VisitorToken, OTPInput{Mobile: fmt.Sprintf("98765%05d", i)}, "203.0.113.7"); err != nil {
			t.Fatalf("code %d: %v", i+1, err)
		}
	}
	if _, err := s.SendVisitorOTP(ctx, e.VisitorToken, OTPInput{Mobile: "9876599999"}, "203.0.113.7"); !errors.Is(err, ErrConflict) {
		t.Fatalf("code %d from one address: %v", otpPerIP+1, err)
	}
	if _, err := s.SendVisitorOTP(ctx, e.VisitorToken, OTPInput{Mobile: "9876599999"}, "203.0.113.8"); err != nil {
		t.Fatalf("another address: %v", err)
	}
	if _, err := s.SendOTP(ctx, OTPPurposeStaff, 0, "", OTPInput{Mobile: "9876599998"}, "203.0.113.7", 0); err != nil {
		t.Fatalf("staff: %v", err)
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
