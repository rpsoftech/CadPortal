package calc

import (
	"strings"
	"testing"
)

func billing(net, touch, wastage, typ, value string) BillingInput {
	return BillingInput{Metal: MetalGold, Gross: d(net), Net: d(net), Touch: d(touch), Wastage: d(wastage), LabourType: typ, LabourValue: d(value)}
}

func TestBillingAmounts(t *testing.T) {
	for _, c := range []struct {
		name         string
		in           BillingInput
		fine, rupees string
	}{
		{"no labour", billing("100", "91.6", "3", LabourPercent, "0"), "94.600", "0.00"},
		{"percent", billing("100", "91.6", "3", LabourPercent, "2"), "96.600", "0.00"},
		{"fine", billing("100", "91.6", "3", LabourFine, "0.5"), "95.100", "0.00"},
		{"per gram", billing("100", "91.6", "3", LabourPerGram, "50"), "94.600", "5000.00"},
		{"fixed", billing("100", "91.6", "3", LabourFixed, "1500"), "94.600", "1500.00"},
		{"zero wastage", billing("10", "91.6", "0", LabourFixed, "0"), "9.160", "0.00"},
		{"over 100 percent", billing("10", "100", "100", LabourPercent, "100"), "30.000", "0.00"},
		{"half rounds up", billing("0.005", "50", "0", LabourPerGram, "1"), "0.003", "0.01"}, // 0.0025 g, Rs 0.005
		{"below half", billing("0.001", "49.999", "0", LabourPerGram, "0.01"), "0.000", "0.00"},
		{"silver", BillingInput{Metal: MetalSilver, Gross: d("50"), Net: d("50"), Touch: d("92.5"), LabourType: LabourFixed}, "46.250", "0.00"},
		{"most allowed", billing("1000000", "100", "100", LabourPerGram, "1000000"), "2000000.000", "1000000000000.00"},
		{"most fixed labour", billing("1", "100", "0", LabourFixed, "1000000000"), "1.000", "1000000000.00"},
		{"long product", billing("12.345", "91.6", "3.125", LabourPerGram, "33.33"), "11.694", "411.46"},
	} {
		if err := c.in.Check(); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		fine, rs := c.in.Amounts()
		if fine.StringFixed(3) != c.fine || rs.StringFixed(2) != c.rupees {
			t.Errorf("%s: fine %s Rs %s, want %s / %s", c.name, fine.StringFixed(3), rs.StringFixed(2), c.fine, c.rupees)
		}
	}
}

func TestBillingCheck(t *testing.T) {
	ok := billing("10", "91.6", "3", LabourFixed, "100")
	for name, c := range map[string]struct {
		change func(*BillingInput)
		want   string
	}{
		"metal":               {func(i *BillingInput) { i.Metal = "brass" }, "metal"},
		"type":                {func(i *BillingInput) { i.LabourType = "" }, "labour_type"},
		"gross decimals":      {func(i *BillingInput) { i.Gross = d("10.0001") }, "gross_weight_g takes"},
		"net decimals":        {func(i *BillingInput) { i.Net = d("9.0001") }, "net_weight_g takes"},
		"touch decimals":      {func(i *BillingInput) { i.Touch = d("91.6001") }, "touch takes"},
		"wastage decimals":    {func(i *BillingInput) { i.Wastage = d("0.0001") }, "wastage_pct takes"},
		"rupee decimals":      {func(i *BillingInput) { i.LabourValue = d("1.001") }, "at most 2 decimals"},
		"per gram decimals":   {func(i *BillingInput) { i.LabourType, i.LabourValue = LabourPerGram, d("1.001") }, "at most 2 decimals"},
		"net over the most":   {func(i *BillingInput) { i.Gross, i.Net = d("1000000"), d("1000000.001") }, "net_weight_g is at most"},
		"fixed over the most": {func(i *BillingInput) { i.LabourValue = d("1000000000.01") }, "labour_value is at most"},
		"huge exponent":       {func(i *BillingInput) { i.Net = d("1e9999") }, "net_weight_g"},
		"tiny exponent":       {func(i *BillingInput) { i.Net = d("1e-9999") }, "net_weight_g"},
		"zero gross":          {func(i *BillingInput) { i.Gross = d("0") }, "gross_weight_g must be"},
		"zero net":            {func(i *BillingInput) { i.Net = d("0") }, "net_weight_g must be"},
		"net over gross":      {func(i *BillingInput) { i.Net = d("10.001") }, "more than gross"},
		"zero touch":          {func(i *BillingInput) { i.Touch = d("0") }, "touch must be"},
		"touch over 100":      {func(i *BillingInput) { i.Touch = d("100.001") }, "touch is at most"},
		"negative wastage":    {func(i *BillingInput) { i.Wastage = d("-1") }, "cannot be negative"},
		"wastage over 100":    {func(i *BillingInput) { i.Wastage = d("101") }, "wastage_pct is at most"},
		"negative labour":     {func(i *BillingInput) { i.LabourValue = d("-1") }, "cannot be negative"},
		"percent over 100":    {func(i *BillingInput) { i.LabourType, i.LabourValue = LabourPercent, d("101") }, "labour_value is at most"},
	} {
		in := ok
		c.change(&in)
		if err := in.Check(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Trailing zeros are not extra decimals; percent and fine labour take 3.
	in := ok
	in.Net, in.LabourType, in.LabourValue = d("9.5000"), LabourFine, d("0.125")
	if err := in.Check(); err != nil {
		t.Error(err)
	}
}

// Each line is rounded before it is added: two lines of 0.0025 g are 0.006 g, not 0.005 g.
func TestBillingTotalsAddRoundedLines(t *testing.T) {
	var tot BillingTotals
	in := billing("0.005", "50", "0", LabourPerGram, "1")
	for range 2 {
		fine, rs := in.Amounts()
		tot.Add(in.Metal, in.Gross, in.Net, fine, rs, 0)
	}
	if tot.FineGold.String() != "0.006" || tot.LabourRs.String() != "0.02" {
		t.Errorf("totals = %+v", tot)
	}
}

func TestBillingTotals(t *testing.T) {
	var tot BillingTotals
	tot.Add(MetalGold, d("10"), d("9"), d("8.244"), d("100"), 2)
	tot.Add(MetalSilver, d("20"), d("20"), d("18.5"), d("0.50"), 0)
	tot.Add(MetalGold, d("1"), d("1"), d("0.916"), d("0"), 1)
	unknown := tot
	unknown.Add("brass", d("0"), d("0"), d("5"), d("0"), 0)
	if !unknown.FineGold.Equal(tot.FineGold) || !unknown.FineSilver.Equal(tot.FineSilver) {
		t.Errorf("an unknown metal was counted as gold or silver: %+v", unknown)
	}
	if tot.Gross.String() != "31" || tot.Net.String() != "30" || tot.Pieces != 3 || tot.FineGold.String() != "9.16" ||
		tot.FineSilver.String() != "18.5" || tot.LabourRs.String() != "100.5" {
		t.Errorf("totals = %+v", tot)
	}
}
