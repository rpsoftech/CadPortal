package calc

import (
	"fmt"

	"github.com/shopspring/decimal"
)

// Bare billing (estimate slips): fine weight and labour of one line.

// Metals of a billing line; fine totals are kept apart per metal.
const (
	MetalGold   = "gold"
	MetalSilver = "silver"
)

// How labour is charged. Percent and fine labour add to the fine weight; per gram and fixed are rupees.
const (
	LabourPerGram = "per_gram"
	LabourFine    = "fine"
	LabourPercent = "percent"
	LabourFixed   = "fixed"
)

var (
	maxBillingWeight = decimal.NewFromInt(1_000_000) // grams on one line
	maxBillingFixed  = decimal.NewFromInt(1_000_000_000)
)

// BillingInput is what staff enter on one line.
type BillingInput struct {
	Metal       string
	Gross       decimal.Decimal
	Net         decimal.Decimal
	Touch       decimal.Decimal
	Wastage     decimal.Decimal
	LabourType  string
	LabourValue decimal.Decimal
}

// decimalsOK says whether v has at most places decimals. The exponent is checked first: rescaling a
// number like 1e999999999 would use huge amounts of memory.
func decimalsOK(v decimal.Decimal, places int32) bool {
	if v.Exponent() > 12 || v.Exponent() < -30 {
		return false
	}
	return v.Equal(v.Round(places))
}

// Check refuses a line that is out of range or has more decimals than are kept.
func (in BillingInput) Check() error {
	if in.Metal != MetalGold && in.Metal != MetalSilver {
		return fmt.Errorf("metal is gold or silver")
	}
	var maxLabour decimal.Decimal
	places := int32(3)
	switch in.LabourType {
	case LabourPercent:
		maxLabour = hundred
	case LabourFine:
		maxLabour = maxBillingWeight
	case LabourPerGram:
		maxLabour, places = maxBillingWeight, 2
	case LabourFixed:
		maxLabour, places = maxBillingFixed, 2
	default:
		return fmt.Errorf("labour_type is per_gram, fine, percent or fixed")
	}
	for _, f := range []struct {
		name     string
		v, max   decimal.Decimal
		places   int32
		zeroIsOK bool
	}{
		{"gross_weight_g", in.Gross, maxBillingWeight, 3, false},
		{"net_weight_g", in.Net, maxBillingWeight, 3, false},
		{"touch", in.Touch, hundred, 3, false},
		{"wastage_pct", in.Wastage, hundred, 3, true},
		{"labour_value", in.LabourValue, maxLabour, places, true},
	} {
		switch {
		case !decimalsOK(f.v, f.places):
			return fmt.Errorf("%s takes at most %d decimals", f.name, f.places)
		case f.v.IsNegative() || (!f.zeroIsOK && f.v.IsZero()):
			if f.zeroIsOK {
				return fmt.Errorf("%s cannot be negative", f.name)
			}
			return fmt.Errorf("%s must be more than 0", f.name)
		case f.v.GreaterThan(f.max):
			return fmt.Errorf("%s is at most %s", f.name, f.max)
		}
	}
	if in.Net.GreaterThan(in.Gross) {
		return fmt.Errorf("net_weight_g cannot be more than gross_weight_g")
	}
	return nil
}

// Amounts returns the line's fine weight (3 dp) and labour in rupees (2 dp), each rounded once, half
// away from zero.
func (in BillingInput) Amounts() (fineG, labourRs decimal.Decimal) {
	pct := in.Touch.Add(in.Wastage)
	if in.LabourType == LabourPercent {
		pct = pct.Add(in.LabourValue)
	}
	fineG = in.Net.Mul(pct).Shift(-2)
	switch in.LabourType {
	case LabourFine:
		fineG = fineG.Add(in.LabourValue)
	case LabourPerGram:
		labourRs = in.Net.Mul(in.LabourValue)
	case LabourFixed:
		labourRs = in.LabourValue
	}
	return RoundGrams(fineG), labourRs.Round(2)
}

// BillingTotals are the sums of a document's rounded lines, so a printed slip adds up.
type BillingTotals struct {
	Gross      decimal.Decimal `json:"gross_weight_g"`
	Net        decimal.Decimal `json:"net_weight_g"`
	Pieces     int64           `json:"pieces"`
	FineGold   decimal.Decimal `json:"fine_gold_g"`
	FineSilver decimal.Decimal `json:"fine_silver_g"`
	LabourRs   decimal.Decimal `json:"labour_rs"`
}

// Add puts one computed line into the totals.
func (t *BillingTotals) Add(metal string, gross, net, fineG, labourRs decimal.Decimal, pieces int32) {
	t.Gross = t.Gross.Add(gross)
	t.Net = t.Net.Add(net)
	t.Pieces += int64(pieces)
	switch metal { // any other metal is refused by Check and never counted as gold
	case MetalGold:
		t.FineGold = t.FineGold.Add(fineG)
	case MetalSilver:
		t.FineSilver = t.FineSilver.Add(fineG)
	}
	t.LabourRs = t.LabourRs.Add(labourRs)
}
