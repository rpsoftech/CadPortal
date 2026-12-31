package export

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image/jpeg"
	"sort"
	"strconv"
	"time"

	"github.com/go-pdf/fpdf"

	"github.com/rpsoftech/cad-portal/backend/internal/service"
)

// Exhibition printouts: one order slip (sent to the customer on WhatsApp and printed at the stall),
// the day-end list of a day's orders with the pieces per design, and the poster with the visitor
// form QR code. No prices are on any of them.

// slipTZ is the time zone slips print times in (India; a fixed offset if the image has no zone data).
var slipTZ = func() *time.Location {
	if loc, err := time.LoadLocation("Asia/Kolkata"); err == nil {
		return loc
	}
	return time.FixedZone("IST", 5*3600+1800)
}()

const (
	slipPhotoMM = 22.0
	slipRowH    = slipPhotoMM + 2
)

func newExPDF(title, footer string) (*fpdf.Fpdf, func(string) string) {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetCompression(compress)
	pdf.SetMargins(15, 15, 15)
	pdf.SetAutoPageBreak(false, 0)
	pdf.SetTitle(title, false)
	pdf.AliasNbPages("{nb}")
	tr := pdf.UnicodeTranslatorFromDescriptor("")
	pdf.SetFooterFunc(func() {
		pdf.SetY(-15)
		pdf.SetFont("Helvetica", "I", 8)
		pdf.CellFormat(120, 5, tr(footer), "", 0, "L", false, 0, "")
		pdf.CellFormat(0, 5, fmt.Sprintf("Page %d of {nb}", pdf.PageNo()), "", 0, "R", false, 0, "")
	})
	return pdf, tr
}

// placePhotoAt draws a JPEG scaled into a square box at (x, y); unreadable data draws nothing.
func placePhotoAt(pdf *fpdf.Fpdf, jpg []byte, x, y, box float64) {
	if len(jpg) == 0 {
		return
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(jpg))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return
	}
	w, h := box, box*float64(cfg.Height)/float64(cfg.Width)
	if h > box {
		h, w = box, box*float64(cfg.Width)/float64(cfg.Height)
	}
	opts := fpdf.ImageOptions{ImageType: "JPG"}
	name := fmt.Sprintf("slip-photo-%x", sha256.Sum256(jpg))
	if pdf.GetImageInfo(name) == nil {
		pdf.RegisterImageOptionsReader(name, opts, bytes.NewReader(jpg))
	}
	if pdf.Err() {
		pdf.ClearError()
		return
	}
	pdf.ImageOptions(name, x+(box-w)/2, y+(box-h)/2, w, h, false, opts, 0, "")
	if pdf.Err() {
		pdf.ClearError()
	}
}

// RenderExOrderSlip draws one exhibition order: number, exhibition, customer, then a row per line
// with its photo, code and name, pieces and purity, and the total pieces. photos maps a line's
// position to its photo (missing ones are left blank). A photo line with no design code yet says so,
// with its notes. qr is the text of the QR code (the
// order number).
func RenderExOrderSlip(brand Brand, d service.ExOrderDetail, photos map[int32][]byte, generated string) ([]byte, error) {
	pdf, tr := newExPDF("Order "+d.Number, fmt.Sprintf("%s - %s - printed %s", d.Number, d.ExhibitionName, generated))
	pdf.AddPage()
	if err := placeQR(pdf, d.Number, d.Number, tr); err != nil {
		return nil, err
	}
	pdf.SetXY(15, 15)
	pdf.SetRightMargin(15 + qrBoxMM + 3)
	placeJobBagBrand(pdf, brand)
	pdf.SetFont("Helvetica", "B", 18)
	pdf.CellFormat(0, 9, "ORDER "+tr(d.Number), "", 1, "L", false, 0, "")
	kv := func(k, v string) {
		if v == "" {
			return
		}
		pdf.SetFont("Helvetica", "B", 10)
		pdf.CellFormat(28, 6, k, "", 0, "L", false, 0, "")
		pdf.SetFont("Helvetica", "", 10)
		pdf.MultiCell(0, 6, tr(v), "", "L", false)
	}
	kv("Exhibition", d.ExhibitionName)
	kv("Customer", d.Customer.Name)
	kv("Mobile", "+"+d.Customer.CountryCode+" "+d.Customer.Mobile)
	kv("City", d.Customer.City)
	kv("Shop", d.Customer.ShopName)
	kv("Date", d.CreatedAt.In(slipTZ).Format("02 Jan 2006 15:04"))
	if d.Status == service.ExOrderDropped {
		kv("Status", "DROPPED")
	}
	kv("Notes", d.Notes)
	pdf.SetRightMargin(15)
	if y := qrY + qrBoxMM + 6; pdf.GetY() < y {
		pdf.SetY(y)
	}
	pdf.Ln(2)

	cols := []struct {
		h     string
		w     float64
		align string
	}{{"#", 8, "R"}, {"Photo", slipPhotoMM + 2, "C"}, {"Design", 66, "L"}, {"Size", 28, "L"}, {"Pieces", 22, "R"}, {"Purity", 32, "L"}}
	header := func() {
		pdf.SetFont("Helvetica", "B", 10)
		pdf.SetFillColor(230, 230, 230)
		for _, c := range cols {
			pdf.CellFormat(c.w, 7, c.h, "1", 0, c.align, true, 0, "")
		}
		pdf.Ln(-1)
	}
	header()
	for _, l := range d.Lines {
		if pdf.GetY()+slipRowH > 297-25 {
			pdf.AddPage()
			header()
		}
		x, y := pdf.GetX(), pdf.GetY()
		pdf.SetFont("Helvetica", "", 10)
		pdf.CellFormat(cols[0].w, slipRowH, strconv.Itoa(int(l.Position)), "1", 0, "R", false, 0, "")
		pdf.CellFormat(cols[1].w, slipRowH, "", "1", 0, "C", false, 0, "")
		placePhotoAt(pdf, photos[l.Position], x+cols[0].w+1, y+1, slipPhotoMM)
		pdf.SetXY(x+cols[0].w+cols[1].w, y)
		pdf.SetFont("Helvetica", "B", 11)
		label := l.DesignCode
		if l.NeedsDesign {
			label = "Photo item, design code to follow"
		}
		if l.DesignName != "" {
			label += "\n" + l.DesignName
		}
		if l.Notes != "" {
			label += "\n" + clip(l.Notes, 70)
		}
		pdf.CellFormat(cols[2].w, slipRowH, "", "1", 0, "L", false, 0, "")
		pdf.SetXY(x+cols[0].w+cols[1].w+1, y+slipRowH/2-5)
		pdf.MultiCell(cols[2].w-2, 5, tr(label), "", "L", false)
		pdf.SetXY(x+cols[0].w+cols[1].w+cols[2].w, y)
		pdf.SetFont("Helvetica", "", 11)
		pdf.CellFormat(cols[3].w, slipRowH, tr(l.Size), "1", 0, "L", false, 0, "")
		pdf.SetFont("Helvetica", "B", 12)
		pdf.CellFormat(cols[4].w, slipRowH, strconv.Itoa(int(l.Pieces)), "1", 0, "R", false, 0, "")
		pdf.SetFont("Helvetica", "", 11)
		pdf.CellFormat(cols[5].w, slipRowH, tr(l.Purity), "1", 1, "L", false, 0, "")
	}
	pdf.SetFont("Helvetica", "B", 11)
	pdf.CellFormat(cols[0].w+cols[1].w+cols[2].w+cols[3].w, 8, "Total pieces", "1", 0, "R", false, 0, "")
	pdf.CellFormat(cols[4].w, 8, strconv.Itoa(int(d.Pieces)), "1", 0, "R", false, 0, "")
	pdf.CellFormat(cols[5].w, 8, "", "1", 1, "L", false, 0, "")
	return output(pdf)
}

// RenderExOrdersDay draws the day-end sheet of one exhibition: first the pieces per design and purity
// over all orders that are not dropped, then every order with its customer and lines.
func RenderExOrdersDay(brand Brand, exhibition, day string, orders []service.ExOrderDetail, generated string) ([]byte, error) {
	pdf, tr := newExPDF(exhibition+" orders "+day, fmt.Sprintf("%s - orders of %s - printed %s", exhibition, day, generated))
	pdf.AddPage()
	placeJobBagBrand(pdf, brand)
	pdf.SetFont("Helvetica", "B", 16)
	pdf.CellFormat(0, 9, tr(exhibition+": orders of "+day), "", 1, "L", false, 0, "")
	live, pieces := 0, int32(0)
	type key struct{ code, size, purity string }
	byDesign := map[key]int32{}
	for _, o := range orders {
		if o.Status == service.ExOrderDropped {
			continue
		}
		live++
		for _, l := range o.Lines {
			byDesign[key{l.DesignCode, l.Size, l.Purity}] += l.Pieces
			pieces += l.Pieces
		}
	}
	pdf.SetFont("Helvetica", "", 10)
	pdf.CellFormat(0, 6, fmt.Sprintf("%d orders, %d pieces (dropped orders are listed but not counted)", live, pieces), "", 1, "L", false, 0, "")
	pdf.Ln(2)

	ensure := func(h float64, header func()) {
		if pdf.GetY()+h > 297-25 {
			pdf.AddPage()
			if header != nil {
				header()
			}
		}
	}
	sumHeader := func() {
		pdf.SetFont("Helvetica", "B", 10)
		pdf.SetFillColor(230, 230, 230)
		pdf.CellFormat(70, 7, "Design", "1", 0, "L", true, 0, "")
		pdf.CellFormat(30, 7, "Size", "1", 0, "L", true, 0, "")
		pdf.CellFormat(40, 7, "Purity", "1", 0, "L", true, 0, "")
		pdf.CellFormat(40, 7, "Pieces", "1", 1, "R", true, 0, "")
	}
	pdf.SetFont("Helvetica", "B", 12)
	pdf.CellFormat(0, 7, "Pieces per design", "", 1, "L", false, 0, "")
	sumHeader()
	keys := make([]key, 0, len(byDesign))
	for k := range byDesign {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].code != keys[j].code {
			return keys[i].code < keys[j].code
		}
		if keys[i].size != keys[j].size {
			return keys[i].size < keys[j].size
		}
		return keys[i].purity < keys[j].purity
	})
	pdf.SetFont("Helvetica", "", 10)
	for _, k := range keys {
		ensure(6, sumHeader)
		pdf.SetFont("Helvetica", "", 10)
		name := k.code
		if name == "" {
			name = "Photo items (no code yet)"
		}
		pdf.CellFormat(70, 6, tr(name), "1", 0, "L", false, 0, "")
		pdf.CellFormat(30, 6, tr(k.size), "1", 0, "L", false, 0, "")
		pdf.CellFormat(40, 6, tr(k.purity), "1", 0, "L", false, 0, "")
		pdf.CellFormat(40, 6, strconv.Itoa(int(byDesign[k])), "1", 1, "R", false, 0, "")
	}
	pdf.Ln(4)

	pdf.SetFont("Helvetica", "B", 12)
	ensure(14, nil)
	pdf.CellFormat(0, 7, "Orders", "", 1, "L", false, 0, "")
	for _, o := range orders {
		ensure(14+6*float64(len(o.Lines)), nil)
		pdf.SetFillColor(240, 240, 240)
		pdf.SetFont("Helvetica", "B", 10)
		title := fmt.Sprintf("%s  %s  +%s %s", o.Number, o.Customer.Name, o.Customer.CountryCode, o.Customer.Mobile)
		if o.Customer.City != "" {
			title += "  " + o.Customer.City
		}
		if o.Status == service.ExOrderDropped {
			title += "  (DROPPED)"
		}
		sent := "not sent"
		if o.WhatsappSentAt != nil {
			sent = "sent on WhatsApp"
		}
		pdf.CellFormat(140, 7, tr(title), "1", 0, "L", true, 0, "")
		pdf.SetFont("Helvetica", "", 9)
		pdf.CellFormat(40, 7, sent, "1", 1, "R", true, 0, "")
		pdf.SetFont("Helvetica", "", 10)
		for _, l := range o.Lines {
			ensure(6, nil)
			what := l.DesignCode + "  " + l.DesignName
			if l.NeedsDesign {
				what = "Photo item: " + clip(l.Notes, 40)
			}
			pdf.CellFormat(70, 6, tr(what), "1", 0, "L", false, 0, "")
			pdf.CellFormat(30, 6, tr(l.Size), "1", 0, "L", false, 0, "")
			pdf.CellFormat(40, 6, tr(l.Purity), "1", 0, "L", false, 0, "")
			pdf.CellFormat(40, 6, strconv.Itoa(int(l.Pieces))+" pc", "1", 1, "R", false, 0, "")
		}
		if o.Notes != "" {
			pdf.SetFont("Helvetica", "I", 9)
			pdf.MultiCell(180, 5, tr("Notes: "+o.Notes), "1", "L", false)
		}
		pdf.Ln(2)
	}
	return output(pdf)
}

// RenderVisitorPoster draws an A4 sheet for the stall: the exhibition name, a large QR code that opens
// the visitor form, and the address written out for anyone who cannot scan.
func RenderVisitorPoster(brand Brand, exhibition, place, dates, link string) ([]byte, error) {
	pdf, tr := newExPDF(exhibition+" visitor form", exhibition)
	pdf.AddPage()
	placeJobBagBrand(pdf, brand)
	pdf.Ln(6)
	pdf.SetFont("Helvetica", "B", 26)
	pdf.MultiCell(0, 12, tr(exhibition), "", "C", false)
	pdf.SetFont("Helvetica", "", 13)
	if line := joinNonEmpty(place, dates); line != "" {
		pdf.MultiCell(0, 7, tr(line), "", "C", false)
	}
	pdf.Ln(6)
	pdf.SetFont("Helvetica", "B", 20)
	pdf.MultiCell(0, 10, "Scan to share your details", "", "C", false)
	pdf.SetFont("Helvetica", "", 12)
	pdf.MultiCell(0, 6, "and get our new designs on WhatsApp", "", "C", false)

	bc, err := qrMatrix(link)
	if err != nil {
		return nil, fmt.Errorf("qr code: %w", err)
	}
	const box = 120.0
	n := bc.Bounds().Dx()
	mod := box / float64(n+2*qrQuiet)
	ox, oy := (210-box)/2+qrQuiet*mod, pdf.GetY()+6+qrQuiet*mod
	pdf.SetFillColor(0, 0, 0)
	dark := func(x, y int) bool { r, _, _, _ := bc.At(x, y).RGBA(); return r == 0 }
	for y := 0; y < n; y++ {
		for x := 0; x < n; {
			if !dark(x, y) {
				x++
				continue
			}
			start := x
			for x < n && dark(x, y) {
				x++
			}
			pdf.Rect(ox+float64(start)*mod, oy+float64(y)*mod, float64(x-start)*mod, mod, "F")
		}
	}
	pdf.SetY(oy - qrQuiet*mod + box + 6)
	pdf.SetFont("Courier", "", 10)
	pdf.MultiCell(0, 5, tr(link), "", "C", false)
	return output(pdf)
}

func joinNonEmpty(parts ...string) string {
	out := ""
	for _, p := range parts {
		if p == "" {
			continue
		}
		if out != "" {
			out += " - "
		}
		out += p
	}
	return out
}

func output(pdf *fpdf.Fpdf) ([]byte, error) {
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// RenderBackupSlips prints blank order slips for when the internet is down: two per A4 page, each
// with the visitor's details and lines for design code, size, pieces and purity. Staff enter them
// in the portal later, on the order screen, by typing the codes.
func RenderBackupSlips(exhibition string, pages int) ([]byte, error) {
	if pages < 1 {
		pages = 1
	}
	pdf, tr := newExPDF(exhibition+" backup order slips", exhibition+" - paper backup slip")
	const left, width = 15.0, 180.0
	slip := func(top float64) {
		pdf.SetXY(left, top)
		pdf.SetFont("Helvetica", "B", 13)
		pdf.CellFormat(width-40, 7, tr(exhibition+" - order"), "", 0, "L", false, 0, "")
		pdf.SetFont("Helvetica", "", 9)
		pdf.CellFormat(40, 7, "Slip no. ________", "", 1, "R", false, 0, "")
		pdf.SetFont("Helvetica", "", 10)
		line := func(label string, w float64, ln int) {
			pdf.CellFormat(w, 8, tr(label), "B", ln, "L", false, 0, "")
		}
		pdf.SetX(left)
		line("Name:", 100, 0)
		pdf.CellFormat(5, 8, "", "", 0, "", false, 0, "")
		line("Mobile: +____", 75, 1)
		pdf.SetX(left)
		line("Shop / firm:", 100, 0)
		pdf.CellFormat(5, 8, "", "", 0, "", false, 0, "")
		line("City:", 75, 1)
		pdf.Ln(3)
		cols := []struct {
			h string
			w float64
		}{{"#", 10}, {"Design code", 70}, {"Size", 35}, {"Pieces", 25}, {"Purity", 40}}
		pdf.SetX(left)
		pdf.SetFont("Helvetica", "B", 9)
		for _, c := range cols {
			pdf.CellFormat(c.w, 7, c.h, "1", 0, "C", false, 0, "")
		}
		pdf.Ln(-1)
		pdf.SetFont("Helvetica", "", 9)
		for i := 1; i <= 10; i++ {
			pdf.SetX(left)
			for j, c := range cols {
				txt := ""
				if j == 0 {
					txt = strconv.Itoa(i)
				}
				pdf.CellFormat(c.w, 8, txt, "1", 0, "C", false, 0, "")
			}
			pdf.Ln(-1)
		}
		pdf.SetX(left)
		pdf.SetFont("Helvetica", "I", 8)
		pdf.CellFormat(width, 6, "Staff: ____________   Time: ____________   Entered in the portal:  [  ]", "", 1, "L", false, 0, "")
	}
	for p := 0; p < pages; p++ {
		pdf.AddPage()
		slip(15)
		pdf.SetDrawColor(160, 160, 160)
		pdf.SetDashPattern([]float64{2, 2}, 0)
		pdf.Line(10, 148.5, 200, 148.5)
		pdf.SetDashPattern([]float64{}, 0)
		pdf.SetDrawColor(0, 0, 0)
		slip(152)
	}
	return output(pdf)
}

// clip shortens text to at most n characters, with an ellipsis when cut.
func clip(text string, n int) string {
	r := []rune(text)
	if len(r) <= n {
		return text
	}
	return string(r[:n-1]) + "…"
}
