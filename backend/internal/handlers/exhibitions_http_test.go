package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/rpsoftech/cad-portal/backend/internal/service"
	"github.com/rpsoftech/cad-portal/backend/internal/whatsapp"
)

type waRecorder struct{ to, msgs []string }

func (w *waRecorder) SendText(_ context.Context, to []string, msg string) (whatsapp.Results, error) {
	r := whatsapp.Results{}
	w.msgs = append(w.msgs, msg)
	for _, n := range to {
		w.to, r[n] = append(w.to, n), nil
	}
	return r, nil
}
func (w *waRecorder) SendDocument(_ context.Context, to []string, _ string, data []byte, _ string) (whatsapp.Results, error) {
	if !bytes.HasPrefix(data, []byte("%PDF")) {
		return nil, fmt.Errorf("not a PDF")
	}
	return w.SendText(context.Background(), to, "")
}

func TestExhibitionsOverHTTP(t *testing.T) {
	r, svc := newAuthEnv(t)
	ctx := context.Background()
	mkUser(t, svc, "admin@example.com", "admin")
	mkUser(t, svc, "stall@example.com", "reception")
	mkUser(t, svc, "prod@example.com", "production")
	admin := bearer(t, r, "admin@example.com")
	stall := bearer(t, r, "stall@example.com")
	prod := bearer(t, r, "prod@example.com")
	cats, _ := svc.ListCategories(ctx)
	if _, err := svc.CreateDesign(ctx, service.DesignInput{Code: "Lakshmiji-1-1", Name: "Lakshmi ji", CategoryID: cats[0].ID}); err != nil {
		t.Fatal(err)
	}

	// Stall staff sign in and read the catalog, but get nothing of the CAD side.
	for path, want := range map[string]int{
		"/api/v1/auth/me": 200, "/api/v1/designs": 403, "/api/v1/designs/Lakshmiji-1-1": 403, "/api/v1/masters/metals": 200,
		"/api/v1/stall/designs?q=lakshmiji": 200, "/api/v1/variations/1/download": 403, "/api/v1/exports/designs-csv": 403,
		"/api/v1/orders": 403, "/api/v1/costing-sheets": 403, "/api/v1/masters/stone-matrix": 403, "/api/v1/trash": 403,
		"/api/v1/exhibitions": 200, "/api/v1/customers": 200,
	} {
		if w := do(r, "GET", path, stall, "", nil); w.Code != want {
			t.Errorf("reception GET %s: %d, want %d", path, w.Code, want)
		}
	}
	// The stall lookup has gross weights only: no net weight, CAD file or stone figure.
	if w := do(r, "GET", "/api/v1/stall/designs?q=lakshmiji", stall, "", nil); !strings.Contains(w.Body.String(), `"code":"Lakshmiji-1-1"`) ||
		strings.Contains(w.Body.String(), "net") || strings.Contains(w.Body.String(), "file") || strings.Contains(w.Body.String(), "stone") {
		t.Errorf("stall lookup: %s", w.Body)
	}
	// Production keeps its catalog but never sees the customer list.
	for path, want := range map[string]int{"/api/v1/designs": 200, "/api/v1/customers": 403, "/api/v1/exhibitions": 403} {
		if w := do(r, "GET", path, prod, "", nil); w.Code != want {
			t.Errorf("production GET %s: %d, want %d", path, w.Code, want)
		}
	}

	body := jsonBody(map[string]any{"name": "GGJS 2026", "place": "Mumbai", "starts_on": "2026-12-26", "ends_on": "2026-12-28",
		"announcement_link": "https://chat.whatsapp.com/abc"})
	if w := do(r, "POST", "/api/v1/exhibitions", stall, "application/json", body); w.Code != 403 {
		t.Errorf("reception creates an exhibition: %d", w.Code)
	}
	w := do(r, "POST", "/api/v1/exhibitions", admin, "application/json", body)
	if w.Code != 201 {
		t.Fatalf("create exhibition: %d %s", w.Code, w.Body)
	}
	var ex service.ExhibitionView
	json.Unmarshal(w.Body.Bytes(), &ex)
	base := "/api/v1/exhibitions/" + itoa(ex.ID)

	// The public form: no login; shows the exhibition only; same answer for new and known numbers.
	w = do(r, "GET", "/api/v1/public/visit/"+ex.VisitorToken, "", "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "GGJS 2026") || strings.Contains(w.Body.String(), "chat.whatsapp") {
		t.Errorf("public GET: %d %s", w.Code, w.Body)
	}
	unchecked := jsonBody(map[string]any{"name": "Ramesh", "mobile": "98765 43210", "city": "Surat", "whatsapp_consent": true})
	if w := do(r, "POST", "/api/v1/public/visit/"+ex.VisitorToken, "", "application/json", unchecked); w.Code != 400 || !strings.Contains(w.Body.String(), "WhatsApp code") {
		t.Fatalf("public POST without a WhatsApp code: %d %s", w.Code, w.Body)
	}
	if w := do(r, "POST", "/api/v1/public/visit/"+ex.VisitorToken+"/otp", "", "application/json", jsonBody(map[string]any{"mobile": "9876543210"})); w.Code != 409 || !strings.Contains(w.Body.String(), "ask our staff") {
		t.Errorf("code with WhatsApp off: %d %s", w.Code, w.Body)
	}
	codes := &waRecorder{}
	svc.WhatsApp = codes
	prove := func() string {
		t.Helper()
		if w := do(r, "POST", "/api/v1/public/visit/"+ex.VisitorToken+"/otp", "", "application/json", jsonBody(map[string]any{"mobile": "9876543210"})); w.Code != 200 {
			t.Fatalf("send code: %d %s", w.Code, w.Body)
		}
		code := regexp.MustCompile(`\b\d{6}\b`).FindString(codes.msgs[len(codes.msgs)-1])
		w := do(r, "POST", "/api/v1/public/visit/"+ex.VisitorToken+"/otp/check", "", "application/json", jsonBody(map[string]any{"mobile": "9876543210", "code": code}))
		var ok struct {
			Proof string `json:"otp_proof"`
		}
		if json.Unmarshal(w.Body.Bytes(), &ok); w.Code != 200 || ok.Proof == "" {
			t.Fatalf("check code: %d %s", w.Code, w.Body)
		}
		return ok.Proof
	}
	formWith := func(proof string) []byte {
		return jsonBody(map[string]any{"name": "Ramesh", "mobile": "98765 43210", "city": "Surat", "whatsapp_consent": true, "otp_proof": proof})
	}
	w = do(r, "POST", "/api/v1/public/visit/"+ex.VisitorToken, "", "application/json", formWith(prove()))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "chat.whatsapp.com/abc") {
		t.Fatalf("public POST: %d %s", w.Code, w.Body)
	}
	again := do(r, "POST", "/api/v1/public/visit/"+ex.VisitorToken, "", "application/json", formWith(prove()))
	if again.Code != 200 || again.Body.String() != w.Body.String() {
		t.Errorf("same number again: %d %s", again.Code, again.Body)
	}
	// The admin's log and test message; reception sees neither.
	if w := do(r, "GET", "/api/v1/whatsapp/log?kind=otp", stall, "", nil); w.Code != 403 {
		t.Errorf("reception reads the WhatsApp log: %d", w.Code)
	}
	if w := do(r, "GET", "/api/v1/whatsapp/log?failed=1", admin, "", nil); w.Code != 200 || !strings.Contains(w.Body.String(), "not set up") || !strings.Contains(w.Body.String(), "•••••• is your code") {
		t.Errorf("failed sends in the log: %d %s", w.Code, w.Body)
	}
	if w := do(r, "POST", "/api/v1/settings/whatsapp-test", admin, "application/json", jsonBody(map[string]any{"mobile": "9876543210"})); w.Code != 200 || !strings.Contains(w.Body.String(), `"sent":true`) {
		t.Errorf("test message: %d %s", w.Code, w.Body)
	}
	if w := do(r, "POST", "/api/v1/settings/whatsapp-test?card=1", admin, "application/json", jsonBody(map[string]any{"mobile": "9876543210"})); w.Code != 200 || !strings.Contains(w.Body.String(), "no contact card is set") {
		t.Errorf("test card without a card: %d %s", w.Code, w.Body)
	}
	if w := do(r, "POST", "/api/v1/settings/whatsapp-test", stall, "application/json", jsonBody(map[string]any{"mobile": "9876543210"})); w.Code != 403 {
		t.Errorf("reception sends a test message: %d", w.Code)
	}
	svc.WhatsApp = nil
	bot := jsonBody(map[string]any{"name": "Bot", "mobile": "9000000001", "website": "http://spam"})
	if w := do(r, "POST", "/api/v1/public/visit/"+ex.VisitorToken, "", "application/json", bot); w.Code != 200 {
		t.Errorf("honeypot: %d", w.Code)
	}
	if w := do(r, "GET", "/api/v1/public/visit/0123456789abcdef0123456789abcdef", "", "", nil); w.Code != 404 {
		t.Errorf("unknown token: %d", w.Code)
	}

	w = do(r, "GET", base+"/visitors", stall, "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Ramesh") || strings.Contains(w.Body.String(), "Bot") {
		t.Fatalf("visitors: %d %s", w.Code, w.Body)
	}
	var visitors []struct {
		ID int64 `json:"id"`
	}
	json.Unmarshal(w.Body.Bytes(), &visitors)
	cid := visitors[0].ID

	// Orders: unknown codes are listed together; a good order prints and sends once.
	bad := jsonBody(map[string]any{"customer_id": cid, "lines": []map[string]any{{"design_code": "Nope-1", "pieces": 1, "purity": "999"}}})
	if w := do(r, "POST", base+"/orders", stall, "application/json", bad); w.Code != 422 || !strings.Contains(w.Body.String(), `"unknown_codes":["Nope-1"]`) {
		t.Errorf("unknown code: %d %s", w.Code, w.Body)
	}
	good := jsonBody(map[string]any{"customer_id": cid, "lines": []map[string]any{{"design_code": "LAKSHMIJI-1-1", "pieces": 2, "purity": "999"}}})
	w = do(r, "POST", base+"/orders", stall, "application/json", good)
	if w.Code != 201 || !strings.Contains(w.Body.String(), `"number":"EXO-0001"`) {
		t.Fatalf("create order: %d %s", w.Code, w.Body)
	}
	if !strings.Contains(w.Body.String(), `"auto_send":"WhatsApp sending is not set up`) {
		t.Errorf("with WhatsApp off the new order says the slip was not sent: %s", w.Body)
	}
	var o service.ExOrderDetail
	json.Unmarshal(w.Body.Bytes(), &o)
	opath := "/api/v1/exhibition-orders/" + itoa(o.ID)

	for _, p := range []string{opath + "/slip.pdf", base + "/orders.pdf", base + "/visitor-poster.pdf"} {
		w := do(r, "GET", p, stall, "", nil)
		if w.Code != 200 || !bytes.HasPrefix(w.Body.Bytes(), []byte("%PDF")) {
			t.Errorf("GET %s: %d", p, w.Code)
		}
	}
	if w := do(r, "GET", base+"/orders", stall, "", nil); w.Code != 200 || !strings.Contains(w.Body.String(), "EXO-0001") {
		t.Errorf("list orders: %d %s", w.Code, w.Body)
	}

	if w := do(r, "POST", opath+"/whatsapp", stall, "application/json", nil); w.Code != 409 || !strings.Contains(w.Body.String(), "not set up") {
		t.Errorf("send with WhatsApp off: %d %s", w.Code, w.Body)
	}
	rec := &waRecorder{}
	svc.WhatsApp = rec
	if w := do(r, "POST", opath+"/whatsapp", stall, "application/json", nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"sent"`) {
		t.Errorf("send: %d %s", w.Code, w.Body)
	}
	if w := do(r, "POST", opath+"/whatsapp", stall, "application/json", nil); w.Code != 409 || !strings.Contains(w.Body.String(), "already sent") {
		t.Errorf("second send: %d %s", w.Code, w.Body)
	}
	if w := do(r, "POST", opath+"/whatsapp", stall, "application/json", jsonBody(map[string]bool{"again": true})); w.Code != 200 {
		t.Errorf("send again: %d %s", w.Code, w.Body)
	}
	if strings.Join(rec.to, ",") != "919876543210,919876543210" {
		t.Errorf("sent to %v", rec.to)
	}
	// With WhatsApp on, a new order's slip goes to the customer straight after it is saved, once.
	w = do(r, "POST", base+"/orders", stall, "application/json", good)
	if w.Code != 201 || !strings.Contains(w.Body.String(), `"auto_send":"sending"`) {
		t.Fatalf("new order with WhatsApp on: %d %s", w.Code, w.Body)
	}
	var o2 service.ExOrderDetail
	json.Unmarshal(w.Body.Bytes(), &o2)
	deadline := time.Now().Add(10 * time.Second)
	for {
		d, err := svc.GetExhibitionOrder(ctx, o2.ID)
		if err == nil && d.WhatsappSentAt != nil && len(d.Messages) == 1 && d.Messages[0].Status == "sent" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the new order's slip was not sent: %+v %v", d, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(rec.to) != 3 {
		t.Errorf("slip sends = %d, want 3", len(rec.to))
	}
	if w := do(r, "POST", "/api/v1/exhibition-orders/"+itoa(o2.ID)+"/whatsapp", stall, "application/json", nil); w.Code != 409 {
		t.Errorf("the button after the automatic send: %d", w.Code)
	}
	// Staff can switch the send off for one order; nothing goes and the answer says so.
	off := jsonBody(map[string]any{"customer_id": cid, "send_whatsapp": false, "lines": []map[string]any{{"design_code": "LAKSHMIJI-1-1", "pieces": 1, "purity": "999"}}})
	w = do(r, "POST", base+"/orders", stall, "application/json", off)
	if w.Code != 201 || !strings.Contains(w.Body.String(), `"auto_send":"Send on WhatsApp was off`) {
		t.Fatalf("order with the send switched off: %d %s", w.Code, w.Body)
	}
	var o3 service.ExOrderDetail
	json.Unmarshal(w.Body.Bytes(), &o3)
	time.Sleep(300 * time.Millisecond)
	if d, _ := svc.GetExhibitionOrder(ctx, o3.ID); d.WhatsappSentAt != nil || len(rec.to) != 3 {
		t.Errorf("an order with the send off was sent: %v %v", d.WhatsappSentAt, rec.to)
	}

	// Item tags (81 x 12 mm by default) for stall staff; unknown codes listed.
	if w := do(r, "POST", "/api/v1/exports/item-tags-pdf", stall, "application/json", jsonBody(map[string]any{"codes": []string{"lakshmiji-1-1"}, "copies": 2})); w.Code != 200 || !bytes.HasPrefix(w.Body.Bytes(), []byte("%PDF")) {
		t.Errorf("item tags: %d %s", w.Code, w.Body)
	}
	if w := do(r, "POST", "/api/v1/exports/item-tags-pdf", stall, "application/json", jsonBody(map[string]any{"codes": []string{"Nope"}})); w.Code != 422 {
		t.Errorf("tags for an unknown code: %d", w.Code)
	}
	if w := do(r, "POST", "/api/v1/exports/item-tags-pdf", stall, "application/json", jsonBody(map[string]any{"codes": []string{"Lakshmiji-1-1"}, "width_mm": 5})); w.Code != 400 {
		t.Errorf("a 5 mm tag: %d", w.Code)
	}

	w = do(r, "GET", "/api/v1/customers/"+itoa(cid), stall, "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "EXO-0001") {
		t.Errorf("customer detail: %d %s", w.Code, w.Body)
	}
	if w := do(r, "GET", "/api/v1/customers?q=98765", stall, "", nil); w.Code != 200 || w.Header().Get("X-Total-Count") != "1" {
		t.Errorf("customer search: %d %s", w.Code, w.Header().Get("X-Total-Count"))
	}

	// The reception role can be given to a user.
	w = do(r, "POST", "/api/v1/users", admin, "application/json", jsonBody(map[string]any{
		"email": "stall2@example.com", "name": "Stall 2", "role": "reception", "password": "a-long-password-123"}))
	if w.Code != 201 {
		t.Errorf("create reception user: %d %s", w.Code, w.Body)
	}
}

func TestVisitLimiter(t *testing.T) {
	l := &rateLimiter{burst: 3, every: 1e9, tokens: map[string]*bucket{}}
	now := timeNowForTest()
	for i := 0; i < 3; i++ {
		if !l.allow("a", now) {
			t.Fatalf("request %d refused", i)
		}
	}
	if l.allow("a", now) {
		t.Error("fourth request at once allowed")
	}
	if !l.allow("b", now) {
		t.Error("another address refused")
	}
	if !l.allow("a", now.Add(1500*1e6)) {
		t.Error("refill after a second refused")
	}
}

func timeNowForTest() (t time.Time) { return time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC) }
