package service

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/rpsoftech/cad-portal/backend/chatbot"
	"github.com/rpsoftech/cad-portal/backend/internal/db"
)

const hiPattern = `(?i)^\s*(hi+|hello+|hey+|namaste)[\s!.,]*$`

// hiFlow is the ready flow from docs/chatbot-flows, on and without dates, as its steps say to set it up.
func hiFlow(t *testing.T, s *Service) chatbot.Flow {
	t.Helper()
	raw, err := os.ReadFile("../../../docs/chatbot-flows/hi-without-exhibition.json")
	if err != nil {
		t.Fatal(err)
	}
	in := chatbot.FlowInput{Name: "Hi", On: true, TriggerPattern: hiPattern, TZ: "Asia/Kolkata"}
	if err := json.Unmarshal(raw, &in.Graph); err != nil {
		t.Fatal(err)
	}
	f, err := s.Bot.SaveFlow(context.Background(), 0, in)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// chat sends one message after another and answers the bot's last text to the number.
func chat(t *testing.T, s *Service, num string, texts ...string) string {
	t.Helper()
	var n int
	if err := s.Pool.QueryRow(context.Background(), `SELECT count(*) FROM chatbot_inbound`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	for i, text := range texts {
		botSays(t, s, fmt.Sprintf("hi-%d", n+i), num, text)
	}
	var last string
	if err := s.Pool.QueryRow(context.Background(), `SELECT body FROM whatsapp_outbox WHERE $1 = ANY (to_numbers) ORDER BY id DESC LIMIT 1`, num).Scan(&last); err != nil {
		t.Fatal(err)
	}
	return last
}

func customerByMobile(t *testing.T, s *Service, mobile string) db.Customer {
	t.Helper()
	c, err := s.Q.GetCustomerByPhone(context.Background(), db.GetCustomerByPhoneParams{CountryCode: "91", Mobile: mobile})
	if err != nil {
		t.Fatalf("customer %s: %v", mobile, err)
	}
	return c
}

// savesOnly fails when a visit was counted or a welcome or card was queued.
func savesOnly(t *testing.T, s *Service) {
	t.Helper()
	var visits, welcomes int
	if err := s.Pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM exhibition_visits),
		(SELECT count(*) FROM whatsapp_outbox WHERE kind <> 'chat')`).Scan(&visits, &welcomes); err != nil {
		t.Fatal(err)
	}
	if visits != 0 || welcomes != 0 {
		t.Errorf("%d visits and %d welcomes or cards, want none", visits, welcomes)
	}
}

func TestHiFlowSavesACustomerWithoutAnExhibition(t *testing.T) {
	s, _, _ := botService(t)
	ctx := context.Background()
	hiFlow(t, s)

	// New: saved at once, then asked one detail at a time.
	if got := chat(t, s, "919876500051", "Hi"); !strings.Contains(got, "your name") {
		t.Errorf("first answer %q", got)
	}
	c := customerByMobile(t, s, "9876500051")
	if c.Name != "WA name" || c.Source != "whatsapp" || !c.WhatsappConsent || !c.WhatsappVerifiedAt.Valid || c.FirstExhibitionID.Valid {
		t.Errorf("saved as %+v", c)
	}
	if got := chat(t, s, "919876500051", "Asha", "Asha Gold", "Pune"); !strings.Contains(got, "noted your details") {
		t.Errorf("last answer %q", got)
	}
	if c = customerByMobile(t, s, "9876500051"); c.Name != "Asha" || c.ShopName != "Asha Gold" || c.City != "Pune" {
		t.Errorf("details %q, %q, %q", c.Name, c.ShopName, c.City)
	}
	if got := chat(t, s, "919876500051", "hello!"); !strings.Contains(got, "Hello Asha, we already have") {
		t.Errorf("writing again: %q", got)
	}
	rows, err := s.Q.ListCustomers(ctx, db.ListCustomersParams{Q: "Asha", Lim: 10})
	if err != nil || len(rows) != 1 {
		t.Errorf("customers list: %d rows, %v", len(rows), err)
	}

	// Stopped half way: the next hi asks only what is still missing.
	chat(t, s, "919876500053", "hi", "Mehta")
	if got := chat(t, s, "919876500053", "hi"); !strings.Contains(got, "shop or firm") {
		t.Errorf("after a stop half way: %q", got)
	}
	savesOnly(t, s)
}

func TestSaveCustomerKeepsAKnownCustomersDetails(t *testing.T) {
	s, _, _ := botService(t)
	hiFlow(t, s)
	was, err := s.Q.CreateCustomer(context.Background(), db.CreateCustomerParams{Name: "Ramesh", CountryCode: "91", Mobile: "9876500052",
		ShopName: "Ramesh Jewels", City: "Surat", Source: "staff"})
	if err != nil {
		t.Fatal(err)
	}
	if got := chat(t, s, "919876500052", "hi"); !strings.Contains(got, "Hello Ramesh, we already have") {
		t.Errorf("answer %q", got)
	}
	c := customerByMobile(t, s, "9876500052")
	if c.ID != was.ID || c.Name != "Ramesh" || c.ShopName != "Ramesh Jewels" || c.City != "Surat" || c.Source != "staff" {
		t.Errorf("changed to %+v", c)
	}
	if !c.WhatsappConsent || !c.WhatsappVerifiedAt.Valid {
		t.Error("writing to us did not mark the number as theirs, with consent")
	}
	savesOnly(t, s)
}

func TestSaveCustomerFromAShopsOtherContact(t *testing.T) {
	s, _, _ := botService(t)
	ctx := context.Background()
	hiFlow(t, s)
	owner, err := s.Q.CreateCustomer(ctx, db.CreateCustomerParams{Name: "Owner", CountryCode: "91", Mobile: "9876500060",
		ShopName: "Shop", City: "Surat", Source: "staff"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddContacts(ctx, owner.ID, []ContactInput{{Name: "Manager", Mobile: "9876500061"}}, false, 0); err != nil {
		t.Fatal(err)
	}
	was := customerByMobile(t, s, "9876500060")
	if got := chat(t, s, "919876500061", "hi"); !strings.Contains(got, "Hello Manager") {
		t.Errorf("answer %q", got)
	}
	if now := customerByMobile(t, s, "9876500060"); now != was {
		t.Errorf("the shop changed from %+v to %+v", was, now)
	}
	var n int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM customers`).Scan(&n); err != nil || n != 1 {
		t.Errorf("%d customers, want 1 (%v)", n, err)
	}
	savesOnly(t, s)
}

// A country code the portal does not list cannot be saved, but the chat runs to its end.
func TestSaveCustomerWithAnUnlistedCountryCode(t *testing.T) {
	s, _, _ := botService(t)
	hiFlow(t, s)
	if got := chat(t, s, "4915112345678", "hi", "Hans", "Hans Gold", "Berlin"); !strings.Contains(got, "noted your details") {
		t.Errorf("last answer %q", got)
	}
	var n int
	if err := s.Pool.QueryRow(context.Background(), `SELECT count(*) FROM customers`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d customers, want none (%v)", n, err)
	}
}

// In an exhibition's own flow the step only saves. Two running flows with the same pattern: the one made
// first answers.
func TestSaveCustomerInAnExhibitionFlow(t *testing.T) {
	s, _, e := botService(t)
	ctx := context.Background()
	hi := hiFlow(t, s)
	f, err := s.Bot.FlowByKey(ctx, ExhibitionFlowKey(e.ID))
	if err != nil {
		t.Fatal(err)
	}
	in := chatbot.FlowInput{Key: f.Key, Name: f.Name, On: true, TriggerCode: f.TriggerCode, TriggerPattern: hiPattern,
		StartsOn: f.StartsOn, EndsOn: f.EndsOn, TZ: f.TZ, Graph: hi.Graph}
	if _, err := s.Bot.SaveFlow(ctx, f.ID, in); err != nil {
		t.Fatal(err)
	}
	chat(t, s, "919876500070", "hi")
	var flow int64
	if err := s.Pool.QueryRow(ctx, `SELECT flow_id FROM chatbot_conversations WHERE number = '919876500070'`).Scan(&flow); err != nil || flow != f.ID {
		t.Errorf("flow %d answered, want the older %d (%v)", flow, f.ID, err)
	}
	if c := customerByMobile(t, s, "9876500070"); c.FirstExhibitionID.Valid {
		t.Error("saved with an exhibition")
	}
	savesOnly(t, s)
}
