package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/rpsoftech/cad-portal/backend/internal/service"
)

// Stock is opening stock + purchases - bills, and follows every edit, cancel and change of number.
func TestBillingStock(t *testing.T) {
	r, svc := newAuthEnv(t)
	mkUser(t, svc, "admin@example.com", "admin")
	mkUser(t, svc, "reception@example.com", "reception")
	mkUser(t, svc, "production@example.com", "production")
	admin := bearer(t, r, "admin@example.com")
	designID, code, _ := mediaDesignOverHTTP(t, svc)
	const base, stockPath = "/api/v1/billing/docs", "/api/v1/billing/stock"

	send := func(method, path string, body billMap, want int) service.BillingDoc {
		t.Helper()
		w := do(r, method, path, admin, "application/json", jsonBody(body))
		var d service.BillingDoc
		if w.Code != want || json.Unmarshal(w.Body.Bytes(), &d) != nil {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		return d
	}
	line := func(code string, pieces any, gross, net string, change billMap) billMap {
		l := billLine(billMap{"design_code": code, "item_name": "", "purity": "22KY", "pieces": pieces, "gross_weight_g": gross, "net_weight_g": net})
		for k, v := range change {
			l[k] = v
		}
		return l
	}
	body := func(kind string, lines ...billMap) billMap {
		return billMap{"kind": kind, "party_name": "Mehta", "lines": lines}
	}
	// check compares every row, as "code|name|metal|purity|pieces|missing|gross|net|fine".
	check := func(step string, want ...string) {
		t.Helper()
		w := do(r, "GET", stockPath, admin, "", nil)
		var rows []service.StockRow
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &rows) != nil {
			t.Fatalf("%s: %d %s", step, w.Code, w.Body.String())
		}
		var got []string
		for _, s := range rows {
			name := s.ItemName
			if s.DesignCode != "" {
				name = "" // the fixture's name does not matter
			}
			got = append(got, fmt.Sprintf("%s|%s|%s|%s|%d|%d|%s|%s|%s", s.DesignCode, name, s.Metal, s.Purity, s.Pieces,
				s.LinesWithoutPieces, s.GrossWeightG.StringFixed(3), s.NetWeightG.StringFixed(3), s.FineG.StringFixed(3)))
		}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("%s:\n%s\nwant:\n%s", step, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}

	if w := do(r, "GET", stockPath, "", "", nil); w.Code != 401 {
		t.Errorf("anonymous: %d", w.Code)
	}
	for _, who := range []string{"reception@example.com", "production@example.com"} {
		if w := do(r, "GET", stockPath, bearer(t, r, who), "", nil); w.Code != 403 {
			t.Errorf("%s: %d", who, w.Code)
		}
	}
	if w := do(r, "GET", stockPath, admin, "", nil); w.Code != 200 || w.Body.String() != "[]" {
		t.Errorf("empty: %d %s", w.Code, w.Body.String())
	}

	send("POST", base, body("opening", line(code, 10, "101", "100", nil)), 201)
	send("POST", base, body("purchase", line(code, 5, "50.5", "50", nil)), 201)
	// Fine is net x (91.6 touch + 3 wastage); the bill's labour in fine is left out.
	bill := send("POST", base, body("sale", line(code, 3, "30.3", "30", billMap{"labour_type": "fine", "labour_value": "2"})), 201)
	billPath := fmt.Sprintf("%s/%d", base, bill.ID)
	check("10 + 5 - 3", code+"||gold|22KY|12|0|121.200|120.000|113.520")

	edit := body("sale", line(code, 4, "40.4", "40", nil))
	edit["updated_at"] = bill.UpdatedAt
	bill = send("PUT", billPath, edit, 200)
	check("edited bill", code+"||gold|22KY|11|0|111.100|110.000|104.060")
	bill = send("POST", billPath+"/status", billMap{"status": "cancelled", "updated_at": bill.UpdatedAt}, 200)
	check("cancelled bill", code+"||gold|22KY|15|0|151.500|150.000|141.900")
	send("POST", billPath+"/status", billMap{"status": "active", "updated_at": bill.UpdatedAt}, 200)

	// A new number stays the same item; another purity is another row; capitals do not count. A bill
	// without pieces is counted as missing, and more billed than put in goes below zero.
	if _, err := svc.ChangeDesignCode(context.Background(), designID, "Idol-9", 0); err != nil {
		t.Fatal(err)
	}
	send("POST", base, body("sale", line("Idol-9", 1, "1", "1", billMap{"purity": "22ky"}), line(code, 1, "10", "10", billMap{"purity": "18KY", "touch": "75"}),
		line("", nil, "5", "5", billMap{"item_name": "chain", "metal": "silver", "purity": "", "touch": "92.5"})), 201)
	send("POST", base, body("purchase", line("", 6, "20", "20", billMap{"item_name": "Chain", "metal": "silver", "purity": "", "touch": "92.5"})), 201)
	check("numbers, purities and names",
		"Idol-9||gold|18KY|-1|0|-10.000|-10.000|-7.800",
		"Idol-9||gold|22KY|10|0|110.100|109.000|103.114",
		"|Chain|silver||6|1|15.000|15.000|14.325")

	// The owner's example: touch 100 + wastage 2 is net x 102%.
	coin := send("POST", base, body("purchase", line("", 1, "100", "100", billMap{"item_name": "Coin", "purity": "24K", "touch": "100", "wastage_pct": "2"})), 201)
	check("touch 100, wastage 2",
		"Idol-9||gold|18KY|-1|0|-10.000|-10.000|-7.800",
		"Idol-9||gold|22KY|10|0|110.100|109.000|103.114",
		"|Chain|silver||6|1|15.000|15.000|14.325",
		"|Coin|gold|24K|1|0|100.000|100.000|102.000")
	send("POST", fmt.Sprintf("%s/%d/status", base, coin.ID), billMap{"status": "cancelled", "updated_at": coin.UpdatedAt}, 200)

	// A deleted design's stock is still there.
	if err := svc.DeleteDesign(context.Background(), designID); err != nil {
		t.Fatal(err)
	}
	check("deleted design",
		"Idol-9||gold|18KY|-1|0|-10.000|-10.000|-7.800",
		"Idol-9||gold|22KY|10|0|110.100|109.000|103.114",
		"|Chain|silver||6|1|15.000|15.000|14.325")
}
