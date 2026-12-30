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
	mkUser(t, svc, "reception@example.com", "reception")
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
		for _, who := range []string{"production@example.com", "reception@example.com"} {
			if c, _ := send(p.method, p.path, bearer(t, r, who), nil); c != 403 {
				t.Errorf("%s %s %s: %d", who, p.method, p.path, c)
			}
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
	x := doc("POST", path+"/status", billMap{"status": "cancelled"}, 200)
	if x.Status != "cancelled" {
		t.Errorf("cancel = %+v", x)
	}
	edit["updated_at"] = x.UpdatedAt
	if c, out := send("PUT", path, designer, edit); c != 409 || !strings.Contains(out, "cancelled") {
		t.Errorf("edit of cancelled: %d %s", c, out)
	}
	if c, _ := send("POST", path+"/status", designer, billMap{"status": "deleted"}); c != 400 {
		t.Errorf("bad status: %d", c)
	}
	if c, _ := send("POST", base+"/99999/status", designer, billMap{"status": "active"}); c != 404 {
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
	for _, q := range []string{"?kind=x", "?status=x", "?limit=x"} {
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
	for _, a := range []string{"billing.create", "billing.update", "billing.status"} {
		if !have[a] {
			t.Errorf("no audit entry %s", a)
		}
	}

	if x = doc("POST", path+"/status", billMap{"status": "active"}, 200); x.Status != "active" {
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
