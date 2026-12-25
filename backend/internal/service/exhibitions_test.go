package service

import (
	"context"
	"errors"
	"github.com/rpsoftech/cad-portal/backend/internal/whatsapp"
	"strings"
	"testing"
	"time"
)

func TestNormalizePhone(t *testing.T) {
	for _, c := range []struct{ cc, in, wantCC, want string }{
		{"", "9876543210", "91", "9876543210"},
		{"91", "+91 98765 43210", "91", "9876543210"},
		{"+91", "098765-43210", "91", "9876543210"},
		{"91", "0091 9876543210", "91", "9876543210"},
		{"91", "919876543210", "91", "9876543210"},
		{"44", "07700 900123", "44", "7700900123"},
		{"91", "(+44) 7700 900123", "44", "7700900123"}, // a typed + code wins over the picker
		{"971", "50 123 4567", "971", "501234567"},
	} {
		cc, got, err := NormalizePhone(c.cc, c.in)
		if err != nil || cc != c.wantCC || got != c.want {
			t.Errorf("NormalizePhone(%q, %q) = %q %q, %v; want %q %q", c.cc, c.in, cc, got, err, c.wantCC, c.want)
		}
	}
	for _, c := range [][2]string{{"", ""}, {"", "12345"}, {"", "98765abc10"}, {"", "1234567890"},
		{"91", "9198765432101234567"}, {"abc", "9876543210"}, {"", "+999 1234 5678"}} {
		if _, _, err := NormalizePhone(c[0], c[1]); !errors.Is(err, ErrInvalid) {
			t.Errorf("NormalizePhone(%q, %q) should be refused, got %v", c[0], c[1], err)
		}
	}
	if WhatsAppNumber("91", "9876543210") != "919876543210" {
		t.Error("the WhatsApp number is the code and number joined, no +")
	}
}

type fakeWA struct {
	sent  []string
	fail  error
	notOn map[string]bool // numbers the fake server answers false for
}

func (f *fakeWA) results(to []string) (whatsapp.Results, error) {
	if f.fail != nil {
		return nil, f.fail
	}
	r := whatsapp.Results{}
	for _, n := range to {
		r[n] = nil
		if f.notOn[n] {
			r[n] = whatsapp.ErrNotOnWhatsApp
		}
	}
	return r, nil
}

func (f *fakeWA) SendText(_ context.Context, to []string, msg string) (whatsapp.Results, error) {
	f.sent = append(f.sent, strings.Join(to, ",")+"|"+msg)
	return f.results(to)
}

func (f *fakeWA) SendDocument(_ context.Context, to []string, name string, _ []byte, caption string) (whatsapp.Results, error) {
	f.sent = append(f.sent, strings.Join(to, ",")+"|"+name+"|"+caption)
	return f.results(to)
}

func newExhibition(t *testing.T, s *Service) ExhibitionView {
	t.Helper()
	e, err := s.CreateExhibition(context.Background(), ExhibitionInput{
		Name: "GGJS 2026", Place: "Mumbai", StartsOn: "2026-12-26", EndsOn: "2026-12-28",
		AnnouncementLink: "https://chat.whatsapp.com/abc",
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestExhibitionAndVisitorForm(t *testing.T) {
	s := newTestService(t)
	s.AppBaseURL = "https://cad.example.com/"
	ctx := context.Background()

	if _, err := s.CreateExhibition(ctx, ExhibitionInput{Name: "x", StartsOn: "2026-12-28", EndsOn: "2026-12-26"}, 0); !errors.Is(err, ErrInvalid) {
		t.Errorf("ends before starts: %v", err)
	}
	if _, err := s.CreateExhibition(ctx, ExhibitionInput{Name: "x", StartsOn: "2026-12-26", EndsOn: "2026-12-26", AnnouncementLink: "javascript:alert(1)"}, 0); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad link: %v", err)
	}
	e := newExhibition(t, s)
	if !e.FormOpen || len(e.VisitorToken) != 32 || e.VisitorURL != "https://cad.example.com/visit/"+e.VisitorToken {
		t.Fatalf("exhibition = %+v", e)
	}

	pub, err := s.GetPublicExhibition(ctx, e.VisitorToken)
	if err != nil || pub.Name != "GGJS 2026" || !pub.Open {
		t.Fatalf("public = %+v, %v", pub, err)
	}
	if _, err := s.GetPublicExhibition(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("bad token: %v", err)
	}

	if !pub.OTPRequired {
		t.Error("the public form always asks for a WhatsApp code")
	}
	// Without WhatsApp nobody can add a number from the open form: staff add the visitor.
	if _, err := s.SubmitVisitorForm(ctx, e.VisitorToken, CustomerInput{Name: "Ramesh", Mobile: "98765 43210", City: "Surat"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unchecked number with WhatsApp off: %v", err)
	}
	wa := &fakeWA{}
	s.WhatsApp = wa
	res, err := s.SubmitVisitorForm(ctx, e.VisitorToken, CustomerInput{Name: "Ramesh", Mobile: "98765 43210", City: "Surat",
		OTPProof: proveVisitor(t, s, wa, e.VisitorToken, "9876543210")})
	if err != nil || res.AnnouncementLink != "https://chat.whatsapp.com/abc" {
		t.Fatalf("submit = %+v, %v", res, err)
	}
	// The same number again: a consent tick is kept once given.
	if _, err := s.SubmitVisitorForm(ctx, e.VisitorToken, CustomerInput{Name: "Ramesh", Mobile: "+919876543210", WhatsappConsent: true,
		OTPProof: proveVisitor(t, s, wa, e.VisitorToken, "9876543210")}); err != nil {
		t.Fatal(err)
	}
	s.WhatsApp = nil
	list, total, err := s.ListCustomers(ctx, CustomerFilter{Query: "98765 43210"})
	if err != nil || total != 1 || list[0].Name != "Ramesh" || !list[0].WhatsappConsent || list[0].Source != "visitor_form" {
		t.Fatalf("customers = %+v (%d), %v", list, total, err)
	}
	visitors, err := s.ListExhibitionVisitors(ctx, e.ID)
	if err != nil || len(visitors) != 1 || visitors[0].VisitSource != "visitor_form" {
		t.Errorf("visitors = %+v, %v", visitors, err)
	}

	closed := false
	if _, err := s.UpdateExhibition(ctx, e.ID, ExhibitionInput{Name: e.Name, StartsOn: e.StartsOn, EndsOn: e.EndsOn, FormOpen: &closed}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SubmitVisitorForm(ctx, e.VisitorToken, CustomerInput{Name: "Late", Mobile: "9876500000"}); !errors.Is(err, ErrConflict) {
		t.Errorf("closed form: %v", err)
	}
	ne, err := s.NewVisitorToken(ctx, e.ID)
	if err != nil || ne.VisitorToken == e.VisitorToken {
		t.Fatalf("new token = %+v, %v", ne, err)
	}
	if _, err := s.GetPublicExhibition(ctx, e.VisitorToken); !errors.Is(err, ErrNotFound) {
		t.Errorf("old token still works: %v", err)
	}
}

func TestExhibitionOrders(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	e := newExhibition(t, s)
	cat := firstCategoryID(t, s, "Pendants")
	for _, code := range []string{"Lakshmiji-1-1", "Lakshmiji-1-2", "Ganesh-2-1"} {
		if _, err := s.CreateDesign(ctx, DesignInput{Code: code, Name: strings.Split(code, "-")[0], CategoryID: cat}); err != nil {
			t.Fatal(err)
		}
	}
	c, err := s.AddCustomer(ctx, e.ID, CustomerInput{Name: "Ramesh", Mobile: "9876543210"}, 0)
	if err != nil || c.Existing {
		t.Fatalf("customer = %+v, %v", c, err)
	}
	again, err := s.AddCustomer(ctx, e.ID, CustomerInput{Name: "Other", Mobile: "+91 98765 43210"}, 0)
	if err != nil || !again.Existing || again.ID != c.ID || again.Name != "Ramesh" {
		t.Errorf("same number again = %+v, %v", again, err)
	}

	_, err = s.CreateExhibitionOrder(ctx, e.ID, ExOrderInput{CustomerID: c.ID, Lines: []ExOrderLineInput{
		{DesignCode: "lakshmiji-1-1", Pieces: 2, Purity: "999"}, {DesignCode: "Nope-1", Pieces: 1, Purity: "999"}, {DesignCode: "Nope-2", Pieces: 1, Purity: "999"},
	}}, 0)
	var ude *UnknownDesignsError
	if !errors.As(err, &ude) || strings.Join(ude.Codes, ",") != "Nope-1,Nope-2" {
		t.Fatalf("unknown codes: %v", err)
	}
	if _, err := s.CreateExhibitionOrder(ctx, e.ID, ExOrderInput{CustomerID: c.ID, Lines: []ExOrderLineInput{{DesignCode: "Ganesh-2-1", Pieces: 0, Purity: "999"}}}, 0); !errors.Is(err, ErrInvalid) {
		t.Errorf("zero pieces: %v", err)
	}
	if _, err := s.CreateExhibitionOrder(ctx, e.ID, ExOrderInput{CustomerID: c.ID}, 0); !errors.Is(err, ErrInvalid) {
		t.Errorf("no lines: %v", err)
	}

	o, err := s.CreateExhibitionOrder(ctx, e.ID, ExOrderInput{CustomerID: c.ID, Notes: " rush ", Lines: []ExOrderLineInput{
		{DesignCode: "lakshmiji-1-1", Pieces: 2, Purity: "999"}, {DesignCode: " Ganesh-2-1 ", Pieces: 3, Purity: "92.5"},
	}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if o.Number != "EXO-0001" || o.Pieces != 5 || o.Notes != "rush" || len(o.Lines) != 2 || o.Lines[0].DesignCode != "Lakshmiji-1-1" || o.Lines[1].Purity != "92.5" {
		t.Fatalf("order = %+v", o)
	}
	o2, err := s.CreateExhibitionOrder(ctx, e.ID, ExOrderInput{CustomerID: c.ID, Lines: []ExOrderLineInput{{DesignCode: "Lakshmiji-1-2", Pieces: 1, Purity: "999"}}}, 0)
	if err != nil || o2.Number != "EXO-0002" {
		t.Fatalf("second order = %+v, %v", o2, err)
	}

	up, err := s.UpdateExhibitionOrder(ctx, o2.ID, ExOrderInput{Status: ExOrderDropped, Notes: "changed mind"})
	if err != nil || up.Status != ExOrderDropped || len(up.Lines) != 1 {
		t.Fatalf("drop = %+v, %v", up, err)
	}
	if _, err := s.UpdateExhibitionOrder(ctx, o2.ID, ExOrderInput{Lines: []ExOrderLineInput{{DesignCode: "Ganesh-2-1", Pieces: 1, Purity: "999"}}}); !errors.Is(err, ErrInvalid) {
		t.Errorf("lines of a dropped order: %v", err)
	}

	today := s.ExhibitionDay(time.Now())
	rows, err := s.ListExhibitionOrders(ctx, e.ID, ExOrderFilter{Day: today})
	if err != nil || len(rows) != 2 || rows[0].Number != "EXO-0001" || rows[0].Pieces != 5 || rows[0].CustomerName != "Ramesh" {
		t.Fatalf("today's orders = %+v, %v", rows, err)
	}
	if rows, _ := s.ListExhibitionOrders(ctx, e.ID, ExOrderFilter{Day: "2020-01-01"}); len(rows) != 0 {
		t.Errorf("another day: %+v", rows)
	}

	// WhatsApp: off, then sent once, a second send needs "again", a failure hands the claim back.
	if _, err := s.SendExhibitionOrder(ctx, o.ID, 0, []byte("%PDF"), false); !errors.Is(err, ErrWhatsAppOff) {
		t.Errorf("sending off: %v", err)
	}
	wa := &fakeWA{}
	s.WhatsApp = wa
	sent, err := s.SendExhibitionOrder(ctx, o.ID, 0, []byte("%PDF"), false)
	if err != nil || sent.WhatsappSentAt == nil || len(sent.Messages) != 1 || sent.Messages[0].Status != "sent" {
		t.Fatalf("send = %+v, %v", sent, err)
	}
	if len(wa.sent) != 1 || !strings.HasPrefix(wa.sent[0], "919876543210|EXO-0001.pdf|Dear Ramesh,") ||
		!strings.Contains(wa.sent[0], "1. Lakshmiji-1-1 - 2 pc - 999") || !strings.Contains(wa.sent[0], "Total: 5 pc.") {
		t.Errorf("message = %q", wa.sent)
	}
	if _, err := s.SendExhibitionOrder(ctx, o.ID, 0, nil, false); !errors.Is(err, ErrConflict) || len(wa.sent) != 1 {
		t.Errorf("second send without again: %v (%d sent)", err, len(wa.sent))
	}
	if _, err := s.SendExhibitionOrder(ctx, o2.ID, 0, nil, false); !errors.Is(err, ErrInvalid) {
		t.Errorf("dropped order sent: %v", err)
	}
	o3, err := s.CreateExhibitionOrder(ctx, e.ID, ExOrderInput{CustomerID: c.ID, Lines: []ExOrderLineInput{{DesignCode: "Ganesh-2-1", Pieces: 1, Purity: "999"}}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	wa.fail = errors.New("not on whatsapp")
	failed, err := s.SendExhibitionOrder(ctx, o3.ID, 0, nil, false)
	if !errors.Is(err, ErrConflict) || failed.WhatsappSentAt != nil || len(failed.Messages) != 1 || failed.Messages[0].Status != "failed" {
		t.Errorf("failed send = %+v, %v", failed, err)
	}
	wa.fail = nil
	if ok, err := s.SendExhibitionOrder(ctx, o3.ID, 0, nil, false); err != nil || ok.WhatsappSentAt == nil {
		t.Errorf("send after a failure = %+v, %v", ok, err)
	}

	d, err := s.GetCustomer(ctx, c.ID)
	if err != nil || len(d.Orders) != 3 || len(d.Visits) != 1 || len(d.Messages) != 3 {
		t.Errorf("customer detail: %d orders, %d visits, %d messages, %v", len(d.Orders), len(d.Visits), len(d.Messages), err)
	}
	if _, err := s.AddCustomerRemark(ctx, c.ID, e.ID, "likes Ganesh", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetVisitInterest(ctx, e.ID, c.ID, "interested"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetVisitInterest(ctx, e.ID, c.ID, "maybe"); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad interest: %v", err)
	}
}

func TestDesignAlloyLock(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	e := newExhibition(t, s)
	cat := firstCategoryID(t, s, "Pendants")
	d, err := s.CreateDesign(ctx, DesignInput{Code: "Ganesh-9-1", Name: "Ganesh", CategoryID: cat})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetDesignAlloyLock(ctx, d.ID, "NOPE"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown alloy: %v", err)
	}
	if err := s.SetDesignAlloyLock(ctx, d.ID, "18KY"); err != nil {
		t.Fatal(err)
	}
	found, _ := s.StallDesigns(ctx, "Ganesh-9-1", 5)
	if len(found) != 1 || found[0].LockedAlloy != "18KY" {
		t.Fatalf("stall lookup: %+v", found)
	}
	c, _ := s.AddCustomer(ctx, e.ID, CustomerInput{Name: "Mehul", Mobile: "9876543211"}, 0)
	if _, err := s.CreateExhibitionOrder(ctx, e.ID, ExOrderInput{CustomerID: c.ID, Lines: []ExOrderLineInput{{DesignCode: "Ganesh-9-1", Pieces: 1, Purity: "22KY"}}}, 0); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "only in 18KY") {
		t.Fatalf("another alloy on a locked design: %v", err)
	}
	if _, err := s.CreateExhibitionOrder(ctx, e.ID, ExOrderInput{CustomerID: c.ID, Lines: []ExOrderLineInput{{DesignCode: "ganesh-9-1", Pieces: 1, Purity: "18ky"}}}, 0); err != nil {
		t.Fatalf("the locked alloy: %v", err)
	}
	if err := s.SetDesignAlloyLock(ctx, d.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateExhibitionOrder(ctx, e.ID, ExOrderInput{CustomerID: c.ID, Lines: []ExOrderLineInput{{DesignCode: "Ganesh-9-1", Pieces: 1, Purity: "22KY"}}}, 0); err != nil {
		t.Fatalf("unlocked: %v", err)
	}
}
