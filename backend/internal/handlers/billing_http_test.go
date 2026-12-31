package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/rpsoftech/cad-portal/backend/internal/service"
)

type billMap = map[string]any

// billLine is a plain gold line: 100 g at 91.6 touch with 3% wastage, 94.600 g fine.
func billLine(change billMap) billMap {
	l := billMap{"item_name": "Ring", "metal": "gold", "gross_weight_g": "101", "net_weight_g": "100", "touch": "91.6",
		"wastage_pct": "3", "labour_type": "per_gram", "labour_value": "50"}
	for k, v := range change {
		l[k] = v
	}
	return l
}

func TestBillingOverHTTP(t *testing.T) {
	r, svc := newAuthEnv(t)
	ctx := context.Background()
	mkUser(t, svc, "admin@example.com", "admin")
	mkUser(t, svc, "designer@example.com", "designer")
	mkUser(t, svc, "production@example.com", "production")
	admin, designer := bearer(t, r, "admin@example.com"), bearer(t, r, "designer@example.com")

	designID, code, _ := mediaDesignOverHTTP(t, svc)
	lockedID, lockedCode, _ := mediaDesignOverHTTP(t, svc)
	if err := svc.SetDesignAlloyLock(ctx, lockedID, "22KY"); err != nil {
		t.Fatal(err)
	}
	cats, err := svc.ListCategories(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var rings, bangles int64
	for _, c := range cats {
		switch c.Name {
		case "Rings":
			rings = c.ID
		case "Bangles":
			bangles = c.ID
		}
	}

	send := func(method, path, tok string, body any) (int, string) {
		var b []byte
		if body != nil {
			b = jsonBody(body)
		}
		w := do(r, method, path, tok, "application/json", b)
		return w.Code, w.Body.String()
	}
	doc := func(method, path string, body any, want int) service.BillingDoc {
		t.Helper()
		code, out := send(method, path, designer, body)
		var d service.BillingDoc
		if code != want || json.Unmarshal([]byte(out), &d) != nil {
			t.Fatalf("%s %s: %d %s", method, path, code, out)
		}
		return d
	}
	const base = "/api/v1/billing/docs"
	sale := func(lines ...billMap) billMap {
		return billMap{"kind": "sale", "party_name": "Mehta Jewellers", "lines": lines}
	}

	// Roles.
	for _, p := range []struct{ method, path string }{
		{"POST", base}, {"GET", base}, {"GET", base + "/1"}, {"PUT", base + "/1"}, {"POST", base + "/1/status"},
		{"GET", base + "/1/slip.pdf"}, {"GET", "/api/v1/billing/items"},
	} {
		if c, _ := send(p.method, p.path, "", nil); c != 401 {
			t.Errorf("anonymous %s %s: %d", p.method, p.path, c)
		}
		if c, _ := send(p.method, p.path, bearer(t, r, "production@example.com"), nil); c != 403 {
			t.Errorf("production %s %s: %d", p.method, p.path, c)
		}
	}

	// A sale: the server numbers, fills design fields and computes; what the client says is fine or
	// rupees is ignored.
	d := doc("POST", base, sale(
		billLine(billMap{"design_code": strings.ToLower(code), "item_name": "", "fine_g": "1", "labour_rs": "1", "position": 9}),
		billLine(billMap{"design_code": lockedCode, "labour_type": "percent", "labour_value": "2", "purity": ""}),
		billLine(billMap{"metal": "silver", "labour_type": "fine", "labour_value": "0.5", "pieces": 4, "category_id": bangles}),
		billLine(billMap{"labour_type": "fixed", "labour_value": "1500"}),
	), 201)
	if d.Number != "EST-0001" || d.Kind != "sale" || d.Status != "active" || d.CreatedByName != "designer@example.com" ||
		d.DocDate != svc.ExhibitionDay(d.CreatedAt) || len(d.Lines) != 4 {
		t.Fatalf("sale = %+v", d)
	}
	l := d.Lines
	if l[0].Position != 1 || l[0].DesignCode != code || l[0].ItemName == "" || l[0].CategoryID == nil || *l[0].CategoryID != rings ||
		l[0].CategoryName != "Rings" || l[0].FineG.String() != "94.6" || l[0].LabourRs.String() != "5000" || l[0].Pieces != nil {
		t.Errorf("line 1 = %+v", l[0])
	}
	if l[1].Purity != "22KY" || l[1].FineG.String() != "96.6" || !l[1].LabourRs.IsZero() {
		t.Errorf("line 2 = %+v", l[1])
	}
	if l[2].FineG.String() != "95.1" || l[2].CategoryName != "Bangles" || *l[2].Pieces != 4 || l[3].LabourRs.String() != "1500" {
		t.Errorf("lines 3, 4 = %+v %+v", l[2], l[3])
	}
	tot := d.Totals
	if tot.Gross.String() != "404" || tot.Net.String() != "400" || tot.Pieces != 4 || tot.FineGold.String() != "285.8" ||
		tot.FineSilver.String() != "95.1" || tot.LabourRs.String() != "6500" {
		t.Errorf("totals = %+v", tot)
	}
	path := fmt.Sprintf("%s/%d", base, d.ID)
	if got := doc("GET", path, nil, 200); got.Number != d.Number || !got.UpdatedAt.Equal(d.UpdatedAt) {
		t.Errorf("get = %+v", got)
	}

	// Purchase and opening stock have their own numbers.
	p := doc("POST", base, billMap{"kind": "purchase", "party_name": "Supplier", "doc_date": "2026-12-01", "lines": []billMap{billLine(nil)}}, 201)
	if p.Number != "PUR-0001" || p.DocDate != "2026-12-01" {
		t.Errorf("purchase = %+v", p)
	}
	o := doc("POST", base, billMap{"kind": "opening", "party_name": "ignored",
		"lines": []billMap{billLine(billMap{"item_name": "", "category_id": rings, "pieces": 12, "purity": "925", "metal": "silver"})}}, 201)
	if o.Number != "OPN-0001" || o.PartyName != "" || o.Lines[0].ItemName != "Rings" || o.Totals.Pieces != 12 {
		t.Errorf("opening = %+v", o)
	}

	// A customer's name and mobile are copied onto the document.
	code2, out := send("POST", "/api/v1/customers", admin, billMap{"name": "Asha Shah", "mobile": "9876543210"})
	var cust struct {
		ID int64 `json:"id"`
	}
	if code2 != 201 || json.Unmarshal([]byte(out), &cust) != nil {
		t.Fatalf("customer: %d %s", code2, out)
	}
	cd := doc("POST", base, billMap{"kind": "sale", "customer_id": cust.ID, "party_name": "typed", "lines": []billMap{billLine(nil)}}, 201)
	if cd.PartyName != "Asha Shah" || cd.PartyMobile != "+91 9876543210" || cd.CustomerID == nil || cd.Number != "EST-0002" {
		t.Errorf("customer sale = %+v", cd)
	}

	// Refusals use no number.
	for name, c := range map[string]struct {
		body billMap
		code int
		want string
	}{
		"kind":             {billMap{"kind": "gift", "lines": []billMap{billLine(nil)}}, 400, "kind"},
		"no party":         {billMap{"kind": "sale", "lines": []billMap{billLine(nil)}}, 400, "party_name"},
		"no lines":         {sale(), 400, "lines"},
		"date":             {billMap{"kind": "sale", "party_name": "x", "doc_date": "31-12-2026", "lines": []billMap{billLine(nil)}}, 400, "doc_date"},
		"customer":         {billMap{"kind": "sale", "customer_id": 9999, "lines": []billMap{billLine(nil)}}, 400, "unknown customer"},
		"category":         {sale(billLine(billMap{"category_id": 9999})), 400, "unknown category"},
		"item":             {sale(billLine(billMap{"item_name": " "})), 400, "item_name"},
		"decimals":         {sale(billLine(billMap{"net_weight_g": "1.0001"})), 400, "line 1: net_weight_g"},
		"net over gross":   {sale(billLine(billMap{"net_weight_g": "102"})), 400, "gross"},
		"opening category": {billMap{"kind": "opening", "lines": []billMap{billLine(billMap{"pieces": 1})}}, 400, "category"},
		"opening pieces":   {billMap{"kind": "opening", "lines": []billMap{billLine(billMap{"category_id": rings})}}, 400, "pieces"},
		"zero pieces":      {sale(billLine(billMap{"pieces": 0})), 400, "pieces"},
		"alloy lock":       {sale(billLine(billMap{"design_code": lockedCode, "purity": "18KR"})), 400, "made only in 22KY"},
		"unknown design":   {sale(billLine(billMap{"design_code": "NOPE1"}), billLine(billMap{"design_code": "NOPE2"})), 422, `"unknown_codes":["NOPE1","NOPE2"]`},
	} {
		if code, out := send("POST", base, designer, c.body); code != c.code || !strings.Contains(out, c.want) {
			t.Errorf("%s: %d %s", name, code, out)
		}
	}

	// The most lines a document holds fit in one request.
	many := make([]billMap, service.MaxBillingLines)
	for i := range many {
		many[i] = billLine(billMap{"item_name": strings.Repeat("n", 200), "design_code": code})
	}
	if big := doc("POST", base, sale(many...), 201); big.Number != "EST-0003" || len(big.Lines) != 200 {
		t.Errorf("200 lines = %s, %d", big.Number, len(big.Lines))
	}
	if c, out := send("POST", base, designer, sale(append(many, billLine(nil))...)); c != 400 {
		t.Errorf("201 lines: %d %s", c, out)
	}

	// Edit: needs updated_at as read; kind and number stay.
	edit := billMap{"kind": "purchase", "party_name": "Mehta", "lines": []billMap{billLine(billMap{"design_code": code})}}
	if c, _ := send("PUT", path, designer, edit); c != 400 {
		t.Errorf("edit without updated_at: %d", c)
	}
	edit["updated_at"] = d.UpdatedAt
	e := doc("PUT", path, edit, 200)
	if e.Number != "EST-0001" || e.Kind != "sale" || e.PartyName != "Mehta" || e.DocDate != d.DocDate || len(e.Lines) != 1 ||
		!e.UpdatedAt.After(d.UpdatedAt) {
		t.Errorf("edited = %+v", e)
	}
	if c, out := send("PUT", path, designer, edit); c != 409 || !strings.Contains(out, "changed by someone else") {
		t.Errorf("stale edit: %d %s", c, out)
	}
	if c, _ := send("PUT", base+"/99999", designer, edit); c != 404 {
		t.Errorf("edit of a missing document: %d", c)
	}

	// A design deleted later stays on the line it was on, and cannot be put on a new one.
	if err := svc.DeleteDesign(ctx, designID); err != nil {
		t.Fatal(err)
	}
	edit["updated_at"] = e.UpdatedAt
	e = doc("PUT", path, edit, 200)
	if e.Lines[0].DesignCode != code || e.Lines[0].CategoryName != "Rings" {
		t.Errorf("deleted design = %+v", e.Lines[0])
	}
	if c, out := send("POST", base, designer, sale(billLine(billMap{"design_code": code}))); c != 422 {
		t.Errorf("deleted design on a new document: %d %s", c, out)
	}

	// Cancel and bring back; a cancelled document cannot be edited.
	for name, body := range map[string]struct {
		body billMap
		want int
	}{
		"no updated_at":  {billMap{"status": "cancelled"}, 400},
		"old updated_at": {billMap{"status": "cancelled", "updated_at": d.UpdatedAt}, 409},
	} {
		if c, out := send("POST", path+"/status", designer, body.body); c != body.want {
			t.Errorf("cancel, %s: %d %s", name, c, out)
		}
	}
	x := doc("POST", path+"/status", billMap{"status": "cancelled", "updated_at": e.UpdatedAt}, 200)
	if x.Status != "cancelled" {
		t.Errorf("cancel = %+v", x)
	}
	// A repeat after a lost answer still carries the old time stamp: nothing changes.
	if again := doc("POST", path+"/status", billMap{"status": "cancelled", "updated_at": e.UpdatedAt}, 200); !again.UpdatedAt.Equal(x.UpdatedAt) {
		t.Errorf("cancel again = %+v", again)
	}
	edit["updated_at"] = x.UpdatedAt
	if c, out := send("PUT", path, designer, edit); c != 409 || !strings.Contains(out, "cancelled") {
		t.Errorf("edit of cancelled: %d %s", c, out)
	}
	if c, _ := send("POST", path+"/status", designer, billMap{"status": "deleted"}); c != 400 {
		t.Errorf("bad status: %d", c)
	}
	if c, _ := send("POST", base+"/99999/status", designer, billMap{"status": "active", "updated_at": x.UpdatedAt}); c != 404 {
		t.Errorf("status of a missing document: %d", c)
	}

	// List: newest first, filters, totals without lines.
	list := func(query string) ([]service.BillingSummary, string, string) {
		t.Helper()
		w := do(r, "GET", base+query, designer, "", nil)
		var rows []service.BillingSummary
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &rows) != nil {
			t.Fatalf("list %s: %d %s", query, w.Code, w.Body)
		}
		return rows, w.Header().Get("X-Total-Count"), w.Body.String()
	}
	rows, total, raw := list("")
	if total != "5" || len(rows) != 5 || rows[0].Number != "EST-0003" || rows[4].Number != "EST-0001" || strings.Contains(raw, `"lines"`) {
		t.Errorf("list: %s %s", total, raw)
	}
	for query, want := range map[string]string{
		"?kind=purchase": "1", "?kind=sale": "3", "?status=cancelled": "1", "?q=asha": "1", "?q=opn-0": "1",
		"?q=9876543": "1", "?q=%25": "0", "?limit=2&offset=1": "5",
	} {
		if _, n, _ := list(query); n != want {
			t.Errorf("list %s: total %s, want %s", query, n, want)
		}
	}
	if rows, _, _ := list("?limit=2&offset=1"); len(rows) != 2 || rows[0].Number != "EST-0002" {
		t.Errorf("page = %+v", rows)
	}
	if rows, _, _ := list("?q=asha"); len(rows) != 1 || rows[0].Totals.FineGold.String() != "94.6" {
		t.Errorf("totals in the list = %+v", rows)
	}
	if _, _, raw := list("?q=zzz"); strings.TrimSpace(raw) != "[]" {
		t.Errorf("empty list = %s", raw)
	}
	for _, q := range []string{"?kind=x", "?status=x", "?limit=x", "?limit=4294967297", "?offset=2147483648", "?offset=-1"} {
		if c, _ := send("GET", base+q, designer, nil); c != 400 {
			t.Errorf("list %s: %d", q, c)
		}
	}

	// The slip.
	for _, id := range []int64{d.ID, p.ID, o.ID} {
		w := do(r, "GET", fmt.Sprintf("%s/%d/slip.pdf", base, id), designer, "", nil)
		if w.Code != 200 || w.Header().Get("Content-Type") != "application/pdf" ||
			!strings.HasPrefix(w.Header().Get("Content-Disposition"), "inline") || !strings.HasPrefix(w.Body.String(), "%PDF") {
			t.Errorf("slip %d: %d %v", id, w.Code, w.Header())
		}
	}
	if c, _ := send("GET", base+"/99999/slip.pdf", designer, nil); c != 404 {
		t.Errorf("slip of a missing document: %d", c)
	}

	// Item box.
	code3, out := send("GET", "/api/v1/billing/items?q="+strings.ToLower(lockedCode), designer, nil)
	var items []service.BillingItem
	if code3 != 200 || json.Unmarshal([]byte(out), &items) != nil || len(items) != 1 || items[0].Code != lockedCode ||
		items[0].LockedAlloy != "22KY" || items[0].CategoryID != rings {
		t.Errorf("items: %d %s", code3, out)
	}
	if c, out := send("GET", "/api/v1/billing/items?q=zzz", designer, nil); c != 200 || strings.TrimSpace(out) != "[]" {
		t.Errorf("no items: %d %s", c, out)
	}

	// Audit names the change.
	audit, _ := fetchAudit(t, r, admin, "?action=billing.")
	have := map[string]bool{}
	for _, a := range audit {
		have[a.Action] = true
		if a.EntityType != "billing_doc" {
			t.Errorf("audit row = %+v", a)
		}
	}
	for _, a := range []string{"billing.create", "billing.update", "billing.status", "billing.slip_pdf"} {
		if !have[a] {
			t.Errorf("no audit entry %s", a)
		}
	}

	if x = doc("POST", path+"/status", billMap{"status": "active", "updated_at": x.UpdatedAt}, 200); x.Status != "active" {
		t.Errorf("bring back = %+v", x)
	}

	// Concurrent creates, some failing, leave no gap.
	const n = 12
	numbers := make(chan string, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			body := billMap{"kind": "purchase", "party_name": "S", "lines": []billMap{billLine(nil)}}
			if i%3 == 0 {
				body["lines"] = []billMap{billLine(billMap{"design_code": "NOPE"})}
			}
			w := do(r, "POST", base, designer, "application/json", jsonBody(body))
			var d service.BillingDoc
			if w.Code == 201 && json.Unmarshal(w.Body.Bytes(), &d) == nil {
				numbers <- d.Number
			}
		}()
	}
	wg.Wait()
	close(numbers)
	var got []string
	for s := range numbers {
		got = append(got, s)
	}
	sort.Strings(got)
	if len(got) != 8 {
		t.Fatalf("concurrent creates: %v", got)
	}
	for i, s := range got {
		if s != fmt.Sprintf("PUR-%04d", i+2) {
			t.Errorf("numbers = %v", got)
			break
		}
	}
}

func TestBillingSecondSends(t *testing.T) {
	r, svc := newAuthEnv(t)
	ctx := context.Background()
	mkUser(t, svc, "admin@example.com", "admin")
	admin := bearer(t, r, "admin@example.com")
	const base = "/api/v1/billing/docs"
	send := func(method, path string, body any) (int, service.BillingDoc, string) {
		var b []byte
		if body != nil {
			b = jsonBody(body)
		}
		w := do(r, method, path, admin, "application/json", b)
		var d service.BillingDoc
		json.Unmarshal(w.Body.Bytes(), &d) //nolint:errcheck
		return w.Code, d, w.Body.String()
	}
	sale := func(ref any, change billMap) billMap {
		body := billMap{"kind": "sale", "party_name": "Mehta", "lines": []billMap{billLine(change)}}
		if ref != nil {
			body["client_ref"] = ref
		}
		return body
	}

	// The same client_ref again returns the first document, even if it could not be made today.
	code, first, out := send("POST", base, sale("abc-1", nil))
	if code != 201 || first.Number != "EST-0001" {
		t.Fatalf("create: %d %s", code, out)
	}
	if code, again, out := send("POST", base, sale("abc-1", billMap{"design_code": "GONE"})); code != 200 || again.ID != first.ID || len(again.Lines) != 1 {
		t.Errorf("resend: %d %s", code, out)
	}
	other := sale("abc-1", nil)
	other["kind"] = "purchase"
	if code, _, out := send("POST", base, other); code != 409 {
		t.Errorf("same ref, other kind: %d %s", code, out)
	}
	for _, bad := range []string{"", "a b", "x_y", strings.Repeat("a", 65)} {
		if code, _, out := send("POST", base, sale(bad, nil)); code != 400 {
			t.Errorf("client_ref %q: %d %s", bad, code, out)
		}
	}

	// Identical creates at once make one document and use one number.
	const n = 8
	codes, ids := make([]int, n), make([]int64, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var d service.BillingDoc
			codes[i], d, _ = send("POST", base, sale("race-1", nil))
			ids[i] = d.ID
		}()
	}
	wg.Wait()
	made := 0
	for i := range n {
		if codes[i] == 201 {
			made++
		} else if codes[i] != 200 {
			t.Errorf("race: %v", codes)
		}
		if ids[i] != ids[0] || ids[i] == 0 {
			t.Errorf("race ids: %v", ids)
		}
	}
	if made != 1 {
		t.Errorf("race: %v", codes)
	}
	code, next, out := send("POST", base, sale(nil, nil))
	if code != 201 || next.Number != "EST-0003" {
		t.Errorf("number after the race: %d %s", code, out)
	}

	// Two edits from the same reading: one wins.
	path := fmt.Sprintf("%s/%d", base, first.ID)
	edit := sale(nil, nil)
	edit["updated_at"] = first.UpdatedAt
	for i := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], _, _ = send("PUT", path, edit)
		}()
	}
	wg.Wait()
	if min(codes[0], codes[1]) != 200 || max(codes[0], codes[1]) != 409 {
		t.Errorf("two edits at once: %v", codes[:2])
	}

	// NUL characters are refused, not a server error.
	nul := "a\x00b"
	for name, body := range map[string]billMap{
		"party":  {"kind": "sale", "party_name": nul, "lines": []billMap{billLine(nil)}},
		"mobile": {"kind": "sale", "party_name": "x", "party_mobile": nul, "lines": []billMap{billLine(nil)}},
		"notes":  {"kind": "sale", "party_name": "x", "notes": nul, "lines": []billMap{billLine(nil)}},
		"item":   sale(nil, billMap{"item_name": nul}),
		"design": sale(nil, billMap{"design_code": nul}),
		"purity": sale(nil, billMap{"purity": nul}),
	} {
		if code, _, out := send("POST", base, body); code != 400 {
			t.Errorf("NUL in %s: %d %s", name, code, out)
		}
	}
	for _, p := range []string{base + "?q=a%00b", "/api/v1/billing/items?q=a%00b", base + "?q=%ff"} {
		if code, _, out := send("GET", p, nil); code != 400 {
			t.Errorf("GET %s: %d %s", p, code, out)
		}
	}

	// A customer renamed later: saving the bill again keeps the name it was made with.
	cust := func(name, mobile string) int64 {
		w := do(r, "POST", "/api/v1/customers", admin, "application/json", jsonBody(billMap{"name": name, "mobile": mobile}))
		var c struct {
			ID int64 `json:"id"`
		}
		if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &c) != nil {
			t.Fatalf("customer: %d %s", w.Code, w.Body)
		}
		return c.ID
	}
	asha, ravi := cust("Asha", "9876543210"), cust("Ravi", "9876543211")
	body := billMap{"kind": "sale", "customer_id": asha, "notes": "Deliver at counter 7", "lines": []billMap{billLine(nil)}}
	code, d, out := send("POST", base, body)
	if code != 201 {
		t.Fatalf("create: %d %s", code, out)
	}
	if w := do(r, "GET", base+"?q=counter+7", admin, "", nil); w.Header().Get("X-Total-Count") != "1" {
		t.Errorf("search notes: %s", w.Body)
	}
	if _, err := svc.Pool.Exec(ctx, "UPDATE customers SET name = 'Asha Renamed', mobile = '9000000000' WHERE id = $1", asha); err != nil {
		t.Fatal(err)
	}
	path = fmt.Sprintf("%s/%d", base, d.ID)
	body["updated_at"], body["party_name"] = d.UpdatedAt, "typed"
	code, d, out = send("PUT", path, body)
	if code != 200 || d.PartyName != "Asha" || d.PartyMobile != "+91 9876543210" {
		t.Errorf("same customer: %d %s", code, out)
	}
	body["updated_at"], body["customer_id"] = d.UpdatedAt, ravi
	code, d, out = send("PUT", path, body)
	if code != 200 || d.PartyName != "Ravi" || d.PartyMobile != "+91 9876543211" {
		t.Errorf("another customer: %d %s", code, out)
	}
	// Deleting the customer keeps the bill and its name.
	if _, err := svc.Pool.Exec(ctx, "DELETE FROM customers WHERE id = $1", ravi); err != nil {
		t.Fatal(err)
	}
	if code, got, out := send("GET", path, nil); code != 200 || got.CustomerID != nil || got.PartyName != "Ravi" || len(got.Lines) != 1 {
		t.Errorf("customer deleted: %d %s", code, out)
	}
}

// A design locked to an alloy after it was billed: the old line stays as it was.
func TestBillingLockSetAfterBilling(t *testing.T) {
	r, svc := newAuthEnv(t)
	ctx := context.Background()
	mkUser(t, svc, "admin@example.com", "admin")
	admin := bearer(t, r, "admin@example.com")
	designID, code, _ := mediaDesignOverHTTP(t, svc)
	const base = "/api/v1/billing/docs"
	line := func(purity string) billMap { return billLine(billMap{"design_code": code, "purity": purity}) }
	send := func(method, path string, body billMap) (int, service.BillingDoc, string) {
		w := do(r, method, path, admin, "application/json", jsonBody(body))
		var d service.BillingDoc
		json.Unmarshal(w.Body.Bytes(), &d) //nolint:errcheck
		return w.Code, d, w.Body.String()
	}
	purities := []string{"18KR", ""}
	var docs []service.BillingDoc
	for _, purity := range purities {
		c, d, out := send("POST", base, billMap{"kind": "sale", "party_name": "x", "lines": []billMap{line(purity)}})
		if c != 201 {
			t.Fatalf("create: %d %s", c, out)
		}
		docs = append(docs, d)
	}
	if err := svc.SetDesignAlloyLock(ctx, designID, "22KY"); err != nil {
		t.Fatal(err)
	}
	for i, purity := range purities {
		path := fmt.Sprintf("%s/%d", base, docs[i].ID)
		body := billMap{"party_name": "y", "updated_at": docs[i].UpdatedAt, "lines": []billMap{line(purity)}}
		c, d, out := send("PUT", path, body)
		if c != 200 || d.Lines[0].Purity != purity {
			t.Fatalf("unchanged %q: %d %s", purity, c, out)
		}
		// A changed line follows the lock.
		body["updated_at"], body["lines"] = d.UpdatedAt, []billMap{line("14KY")}
		if c, _, out := send("PUT", path, body); c != 400 || !strings.Contains(out, "made only in 22KY") {
			t.Errorf("changed line of %q: %d %s", purity, c, out)
		}
		// So does a new one: the other purity is refused, or filled in when empty.
		if purity == "" {
			body["lines"] = []billMap{line(purity), line("18KR")}
			if c, _, out := send("PUT", path, body); c != 400 {
				t.Errorf("new line in another alloy: %d %s", c, out)
			}
		} else {
			body["lines"] = []billMap{line(purity), line("")}
			c, d, out := send("PUT", path, body)
			if c != 200 || d.Lines[0].Purity != purity || d.Lines[1].Purity != "22KY" {
				t.Errorf("new empty line: %d %s", c, out)
			}
		}
	}
}

// A design whose number was changed: an old printed tag still bills it, and a saved bill keeps the number
// it was made with.
func TestBillingAfterDesignCodeChange(t *testing.T) {
	r, svc := newAuthEnv(t)
	ctx := context.Background()
	mkUser(t, svc, "admin@example.com", "admin")
	admin := bearer(t, r, "admin@example.com")
	designID, oldCode, _ := mediaDesignOverHTTP(t, svc)
	const base = "/api/v1/billing/docs"
	send := func(method, path string, body billMap) (int, service.BillingDoc, string) {
		w := do(r, method, path, admin, "application/json", jsonBody(body))
		var d service.BillingDoc
		json.Unmarshal(w.Body.Bytes(), &d) //nolint:errcheck
		return w.Code, d, w.Body.String()
	}
	c, before, out := send("POST", base, billMap{"kind": "sale", "party_name": "x",
		"lines": []billMap{billLine(billMap{"design_code": oldCode, "purity": "18KR"})}})
	if c != 201 {
		t.Fatalf("create: %d %s", c, out)
	}
	admins, err := svc.Q.GetUserByEmail(ctx, "admin@example.com")
	if err != nil {
		t.Fatal(err)
	}
	const newCode = "RENAMED-7"
	if _, err := svc.ChangeDesignCode(ctx, designID, newCode, admins.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetDesignAlloyLock(ctx, designID, "22KY"); err != nil {
		t.Fatal(err)
	}
	// The old tag finds the design under its number of today, and says which earlier number matched.
	for q, earlier := range map[string]string{strings.ToLower(oldCode): oldCode, newCode: ""} {
		w := do(r, "GET", "/api/v1/billing/items?q="+q, admin, "", nil)
		var items []service.BillingItem
		if json.Unmarshal(w.Body.Bytes(), &items) != nil || len(items) != 1 || items[0].Code != newCode || items[0].EarlierCode != earlier {
			t.Errorf("items %q: %d %s", q, w.Code, w.Body.String())
		}
	}
	c, d, out := send("POST", base, billMap{"kind": "sale", "party_name": "x",
		"lines": []billMap{billLine(billMap{"design_code": oldCode, "purity": ""})}})
	if c != 201 || d.Lines[0].DesignCode != newCode || d.Lines[0].Purity != "22KY" {
		t.Errorf("new bill from an old tag: %d %s", c, out)
	}
	c, d, out = send("PUT", fmt.Sprintf("%s/%d", base, before.ID), billMap{"party_name": "y", "updated_at": before.UpdatedAt,
		"lines": []billMap{billLine(billMap{"design_code": oldCode, "purity": "18KR"})}})
	if c != 200 || d.Lines[0].DesignCode != oldCode || d.Lines[0].Purity != "18KR" {
		t.Errorf("edit of a bill made before the change: %d %s", c, out)
	}
}

// Reception makes, changes, cancels and prints bills; purchases and opening stock are closed to it.
func TestBillingReception(t *testing.T) {
	r, svc := newAuthEnv(t)
	mkUser(t, svc, "admin@example.com", "admin")
	mkUser(t, svc, "reception@example.com", "reception")
	admin, reception := bearer(t, r, "admin@example.com"), bearer(t, r, "reception@example.com")
	const base = "/api/v1/billing/docs"
	send := func(tok, method, path string, body billMap, want int) service.BillingDoc {
		t.Helper()
		var b []byte
		if body != nil {
			b = jsonBody(body)
		}
		w := do(r, method, path, tok, "application/json", b)
		if w.Code != want {
			t.Errorf("%s %s: %d, want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		var d service.BillingDoc
		json.Unmarshal(w.Body.Bytes(), &d) //nolint:errcheck
		return d
	}
	body := func(kind string) billMap {
		return billMap{"kind": kind, "party_name": "Mehta", "lines": []billMap{billLine(nil)}}
	}

	bill := send(reception, "POST", base, body("sale"), 201)
	path := fmt.Sprintf("%s/%d", base, bill.ID)
	send(reception, "GET", path, nil, 200)
	edit := body("sale")
	edit["updated_at"] = bill.UpdatedAt
	bill = send(reception, "PUT", path, edit, 200)
	bill = send(reception, "POST", path+"/status", billMap{"status": "cancelled", "updated_at": bill.UpdatedAt}, 200)
	if bill = send(reception, "POST", path+"/status", billMap{"status": "active", "updated_at": bill.UpdatedAt}, 200); bill.Status != "active" {
		t.Errorf("reception brings back: %+v", bill)
	}
	send(reception, "GET", path+"/slip.pdf", nil, 200)
	send(reception, "GET", "/api/v1/billing/items?q=x", nil, 200)
	send(reception, "GET", base+"/99999", nil, 404)

	send(reception, "POST", base, body("purchase"), 403)
	send(reception, "POST", base, body("opening"), 403)
	send(reception, "POST", base, body("gift"), 400) // unknown, for every role
	send(reception, "POST", base, body(""), 400)
	cats, err := svc.ListCategories(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	opening := body("opening")
	opening["lines"] = []billMap{billLine(billMap{"category_id": cats[0].ID, "pieces": 2})}
	for _, closed := range []billMap{body("purchase"), opening} {
		made := send(admin, "POST", base, closed, 201)
		path := fmt.Sprintf("%s/%d", base, made.ID)
		edit["updated_at"] = made.UpdatedAt
		send(reception, "GET", path, nil, 403)
		send(reception, "PUT", path, edit, 403)
		send(reception, "POST", path+"/status", billMap{"status": "cancelled", "updated_at": made.UpdatedAt}, 403)
		send(reception, "GET", path+"/slip.pdf", nil, 403)
		if d := send(admin, "GET", path, nil, 200); d.Status != "active" || !d.UpdatedAt.Equal(made.UpdatedAt) {
			t.Errorf("the %s changed: %+v", made.Kind, d)
		}
	}

	send(reception, "GET", base+"?kind=purchase", nil, 403)
	send(reception, "GET", base+"?kind=opening", nil, 403)
	w := do(r, "GET", base, reception, "", nil)
	var rows []service.BillingSummary
	if json.Unmarshal(w.Body.Bytes(), &rows) != nil || w.Code != 200 || len(rows) != 1 || rows[0].Kind != "sale" ||
		w.Header().Get("X-Total-Count") != "1" {
		t.Errorf("list: %d %s", w.Code, w.Body.String())
	}
}
