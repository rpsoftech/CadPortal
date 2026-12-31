package export

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/go-pdf/fpdf"
	"github.com/shopspring/decimal"
)

// The estimate slip of a sale, a purchase or an opening stock entry. It is not a tax invoice.

// SlipDoc is everything printed on one estimate slip. The totals are the sums of the rounded lines.
type SlipDoc struct {
	Kind        string // "sale", "purchase" or "opening"
	Number      string
	Date        string // printed as given
	Generated   string
	PartyName   string
	PartyMobile string
	Notes       string
	Cancelled   bool
	Lines       []SlipLine
	Gross       decimal.Decimal
	Net         decimal.Decimal
	FineGold    decimal.Decimal
	FineSilver  decimal.Decimal
	LabourRs    decimal.Decimal
	Pieces      int
}

// SlipLine is one row of the slip.
type SlipLine struct {
	No          int
	Item        string
	Category    string
	Purity      string
	Metal       string
	Pieces      int // 0 = not given
	Gross       decimal.Decimal
	Net         decimal.Decimal
	Touch       decimal.Decimal
	Wastage     decimal.Decimal
	LabourType  string // "per_gram", "fine", "percent" or "fixed"
	LabourValue decimal.Decimal
	Fine        decimal.Decimal
	LabourRs    decimal.Decimal
}

const (
	billMargin = 10.0
	billWidth  = 297 - 2*billMargin // A4 landscape
	billBottom = 210 - 18           // rows stop above the footer
	billLineH  = 4.5
	billNotice = "Estimate only. Not a tax invoice."
)

type billCol struct {
	h     string
	w     float64
	align string
	wrap  bool // text wraps; a number shrinks to fit instead
	val   func(SlipLine) string
}

// RenderEstimateSlip draws one estimate slip on A4 landscape: the header, a row per line (the table
// heading repeats on every page) and the totals in weight, fine weight and rupees.
func RenderEstimateSlip(brand Brand, d SlipDoc) ([]byte, error) {
	title, notice := "ESTIMATE", billNotice
	switch d.Kind {
	case "purchase":
		title = "PURCHASE ESTIMATE"
	case "opening":
		title, notice = "OPENING STOCK", ""
	}
	footer := joinNonEmpty(d.Number, "printed "+d.Generated, notice)
	if d.Cancelled {
		footer = joinNonEmpty("CANCELLED", footer)
	}
	pdf, tr := newExPDF(title+" "+d.Number, footer)
	pdf.SetMargins(billMargin, billMargin, billMargin)
	pdf.SetHeaderFunc(func() {
		if d.Cancelled {
			billWatermark(pdf)
		}
		if pdf.PageNo() > 1 {
			pdf.SetFont("Helvetica", "B", 10)
			text := title + " " + d.Number + " (continued)"
			if d.Cancelled {
				text += " - CANCELLED"
			}
			pdf.CellFormat(0, 7, tr(text), "", 1, "L", false, 0, "")
		}
	})
	// newExPDF is portrait; each page is turned here.
	a4 := pdf.GetPageSizeStr("A4")
	addPage := func() { pdf.AddPageFormat("L", a4) }
	addPage()

	placeJobBagBrand(pdf, brand)
	pdf.SetFont("Helvetica", "B", 18)
	pdf.CellFormat(pdf.GetStringWidth(title)+8, 9, title, "", 0, "L", false, 0, "")
	if d.Cancelled {
		pdf.SetTextColor(200, 0, 0)
		pdf.CellFormat(50, 9, "CANCELLED", "1", 0, "C", false, 0, "")
		pdf.SetTextColor(0, 0, 0)
	}
	pdf.Ln(9)
	if notice != "" {
		pdf.SetFont("Helvetica", "I", 9)
		pdf.CellFormat(0, 5, notice, "", 1, "L", false, 0, "")
	}
	pdf.Ln(1)
	kv := func(k, v string) {
		if v == "" {
			return
		}
		pdf.SetFont("Helvetica", "B", 10)
		pdf.CellFormat(20, 5.5, k, "", 0, "L", false, 0, "")
		pdf.SetFont("Helvetica", "", 10)
		pdf.MultiCell(0, 5.5, tr(v), "", "L", false)
	}
	kv("Number", d.Number)
	kv("Date", d.Date)
	kv("Party", d.PartyName)
	kv("Mobile", d.PartyMobile)
	billNotes(pdf, tr, d.Notes, addPage)
	pdf.Ln(2)

	billTable(pdf, tr, d, addPage)
	billTotals(pdf, d, addPage)
	return output(pdf)
}

// billNotes prints the notes line by line, going to a new page when one is full.
func billNotes(pdf *fpdf.Fpdf, tr func(string) string, notes string, addPage func()) {
	if strings.TrimSpace(notes) == "" {
		return
	}
	const labelW = 20.0
	pdf.SetFont("Helvetica", "", 10)
	var lines []string
	for _, para := range strings.Split(strings.ReplaceAll(notes, "\r", ""), "\n") {
		parts := pdf.SplitLines([]byte(tr(para)), billWidth-labelW)
		if len(parts) == 0 {
			lines = append(lines, "")
		}
		for _, p := range parts {
			lines = append(lines, string(p))
		}
	}
	label := "Notes"
	for _, line := range lines {
		if pdf.GetY()+5.5 > billBottom {
			addPage()
		}
		pdf.SetFont("Helvetica", "B", 10)
		pdf.CellFormat(labelW, 5.5, label, "", 0, "L", false, 0, "")
		pdf.SetFont("Helvetica", "", 10)
		pdf.CellFormat(0, 5.5, line, "", 1, "L", false, 0, "")
		label = ""
	}
}

func billColumns(d SlipDoc) []billCol {
	stock := d.Kind == "opening"
	for _, l := range d.Lines {
		if l.Pieces > 0 {
			stock = true
		}
	}
	cols := []billCol{
		{h: "No", w: 9, align: "R", val: func(l SlipLine) string { return strconv.Itoa(l.No) }},
		{h: "Item", align: "L", wrap: true, val: func(l SlipLine) string { return l.Item }},
	}
	if stock {
		cols = append(cols,
			billCol{h: "Category", w: 24, align: "L", wrap: true, val: func(l SlipLine) string { return l.Category }},
			billCol{h: "Pcs", w: 11, align: "R", val: func(l SlipLine) string {
				if l.Pieces == 0 {
					return ""
				}
				return strconv.Itoa(l.Pieces)
			}})
	}
	cols = append(cols,
		billCol{h: "Purity", w: 17, align: "L", wrap: true, val: func(l SlipLine) string { return l.Purity }},
		billCol{h: "Metal", w: 13, align: "L", val: func(l SlipLine) string { return metalName(l.Metal) }},
		billCol{h: "Gross g", w: 19, align: "R", val: func(l SlipLine) string { return l.Gross.StringFixed(3) }},
		billCol{h: "Net g", w: 19, align: "R", val: func(l SlipLine) string { return l.Net.StringFixed(3) }},
		billCol{h: "Touch %", w: 15, align: "R", val: func(l SlipLine) string { return l.Touch.String() }},
		billCol{h: "Wastage %", w: 18, align: "R", val: func(l SlipLine) string { return l.Wastage.String() }},
		billCol{h: "Labour", w: 30, align: "R", val: labourText},
		billCol{h: "Fine g", w: 20, align: "R", val: func(l SlipLine) string { return l.Fine.StringFixed(3) }},
		billCol{h: "Labour Rs", w: 24, align: "R", val: func(l SlipLine) string { return indianNumber(l.LabourRs, 2) }},
	)
	// The item name gets whatever the other columns leave.
	rest := billWidth
	for _, c := range cols {
		rest -= c.w
	}
	cols[1].w = rest
	return cols
}

func billTable(pdf *fpdf.Fpdf, tr func(string) string, d SlipDoc, addPage func()) {
	cols := billColumns(d)
	header := func() {
		pdf.SetFont("Helvetica", "B", 9)
		pdf.SetFillColor(230, 230, 230)
		for _, c := range cols {
			pdf.CellFormat(c.w, 7, c.h, "1", 0, c.align, true, 0, "")
		}
		pdf.Ln(-1)
	}
	for i, l := range d.Lines {
		pdf.SetFont("Helvetica", "", 9)
		cells := make([][]string, len(cols))
		rows := 1
		for j, c := range cols {
			text := tr(strings.Join(strings.Fields(c.val(l)), " "))
			if !c.wrap || text == "" {
				cells[j] = []string{text}
				continue
			}
			// SplitLines, not SplitText: the translated text is single bytes, not UTF-8.
			for _, part := range pdf.SplitLines([]byte(text), c.w) {
				cells[j] = append(cells[j], string(part))
			}
			rows = max(rows, len(cells[j]))
		}
		h := float64(rows)*billLineH + 1.5
		need := h
		if i == 0 {
			need += 7 // the heading is never left alone at the foot of a page
		}
		if pdf.GetY()+need > billBottom {
			addPage()
			header()
		} else if i == 0 {
			header()
		}
		pdf.SetFont("Helvetica", "", 9)
		x, y := pdf.GetX(), pdf.GetY()
		for j, c := range cols {
			pdf.Rect(x, y, c.w, h, "D")
			for k, text := range cells[j] {
				pdf.SetFontSize(9)
				if !c.wrap {
					billShrink(pdf, text, 9, c.w)
				}
				pdf.SetXY(x, y+0.75+float64(k)*billLineH)
				pdf.CellFormat(c.w, billLineH, text, "", 0, c.align, false, 0, "")
			}
			x += c.w
		}
		pdf.SetXY(billMargin, y+h)
	}
}

// billShrink sets the largest font size, from size down to 4, at which text fits a cell w wide.
func billShrink(pdf *fpdf.Fpdf, text string, size, w float64) {
	pdf.SetFontSize(size)
	for size > 4 && pdf.GetStringWidth(text) > w-2 {
		size -= 0.5
		pdf.SetFontSize(size)
	}
}

// billTotals keeps the totals and their heading on one page.
func billTotals(pdf *fpdf.Fpdf, d SlipDoc, addPage func()) {
	rows := [][2]string{
		{"Gross weight", d.Gross.StringFixed(3) + " g"},
		{"Net weight", d.Net.StringFixed(3) + " g"},
	}
	if d.Pieces > 0 {
		rows = append(rows, [2]string{"Pieces", strconv.Itoa(d.Pieces)})
	}
	if d.FineGold.IsPositive() {
		rows = append(rows, [2]string{"Fine gold", d.FineGold.StringFixed(3) + " g"})
	}
	if d.FineSilver.IsPositive() {
		rows = append(rows, [2]string{"Fine silver", d.FineSilver.StringFixed(3) + " g"})
	}
	rows = append(rows, [2]string{"Labour", "Rs " + indianNumber(d.LabourRs, 2)})

	const labelW, valueW = 40.0, 50.0
	if pdf.GetY()+3+7+float64(len(rows))*6 > billBottom {
		addPage()
	}
	pdf.Ln(3)
	x := billMargin + billWidth - labelW - valueW
	pdf.SetX(x)
	pdf.SetFont("Helvetica", "B", 11)
	pdf.SetFillColor(230, 230, 230)
	pdf.CellFormat(labelW+valueW, 7, "Totals", "1", 1, "L", true, 0, "")
	for _, r := range rows {
		pdf.SetX(x)
		pdf.SetFont("Helvetica", "", 10)
		pdf.CellFormat(labelW, 6, r[0], "1", 0, "L", false, 0, "")
		pdf.SetFont("Helvetica", "B", 10)
		billShrink(pdf, r[1], 10, valueW)
		pdf.CellFormat(valueW, 6, r[1], "1", 1, "R", false, 0, "")
	}
}

// billWatermark writes a pale CANCELLED across the page, under the content.
func billWatermark(pdf *fpdf.Fpdf) {
	x, y := pdf.GetXY()
	pdf.SetFont("Helvetica", "B", 90)
	pdf.SetTextColor(245, 200, 200)
	w := pdf.GetStringWidth("CANCELLED")
	pdf.TransformBegin()
	pdf.TransformRotate(25, 297.0/2, 210.0/2)
	pdf.Text((297-w)/2, 210.0/2+12, "CANCELLED")
	pdf.TransformEnd()
	pdf.SetTextColor(0, 0, 0)
	pdf.SetXY(x, y)
}

func metalName(metal string) string {
	switch metal {
	case "gold":
		return "Gold"
	case "silver":
		return "Silver"
	}
	return metal
}

// labourText says how the labour of a line is charged; no labour prints as a dash.
func labourText(l SlipLine) string {
	if l.LabourValue.IsZero() {
		return "-"
	}
	switch l.LabourType {
	case "per_gram":
		return rupeeRate(l.LabourValue) + "/g"
	case "percent":
		return l.LabourValue.String() + " %"
	case "fine":
		return l.LabourValue.String() + " g fine"
	case "fixed":
		return "Rs " + rupeeRate(l.LabourValue) + " fixed"
	}
	return l.LabourValue.String()
}

// rupeeRate is an amount with Indian grouping, with paise only when there are any.
func rupeeRate(v decimal.Decimal) string {
	if v.IsInteger() {
		return indianNumber(v, 0)
	}
	return indianNumber(v, 2)
}

// indianNumber formats v with the last three digits together and the rest in pairs: 1,23,456.00.
func indianNumber(v decimal.Decimal, places int32) string {
	s := v.StringFixed(places)
	sign := ""
	if strings.HasPrefix(s, "-") {
		sign, s = "-", s[1:]
	}
	whole, frac, hasFrac := strings.Cut(s, ".")
	if len(whole) > 3 {
		head, tail := whole[:len(whole)-3], whole[len(whole)-3:]
		for i := len(head) - 2; i > 0; i -= 2 {
			head = head[:i] + "," + head[i:]
		}
		whole = head + "," + tail
	}
	if hasFrac {
		whole = fmt.Sprintf("%s.%s", whole, frac)
	}
	return sign + whole
}
