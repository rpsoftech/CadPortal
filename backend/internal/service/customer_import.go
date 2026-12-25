package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/rpsoftech/cad-portal/backend/internal/db"
)

// Importing the customer list from a sheet (saved as CSV). The admin maps the sheet's columns to the
// portal's fields, sees a preview with every problem row, then imports. A number already in the
// list is updated, never added twice; imported numbers are not WhatsApp-checked.

const MaxCustomerImportRows = 5000

// ImportFields are the fields a sheet column can fill.
var ImportFields = []string{"name", "country_code", "mobile", "city", "shop_name", "customer_type", "gst_number"}

type CustomerImportInput struct {
	CSV string `json:"csv"`
	// Mapping is field -> the sheet's column heading. Empty asks for the headings and a guess.
	Mapping map[string]string `json:"mapping"`
	Commit  bool              `json:"commit"`
}

type CustomerImportRow struct {
	Line         int    `json:"line"`
	Name         string `json:"name"`
	CountryCode  string `json:"country_code"`
	Mobile       string `json:"mobile"`
	City         string `json:"city"`
	ShopName     string `json:"shop_name"`
	CustomerType string `json:"customer_type"`
	GSTNumber    string `json:"gst_number"`
	Existing     bool   `json:"existing"`
}

type CustomerImportProblem struct {
	Line    int    `json:"line"`
	Message string `json:"message"`
}

type CustomerImportResult struct {
	Headings  []string                `json:"headings"`
	Guess     map[string]string       `json:"guess"`
	Rows      int                     `json:"rows"`
	New       int                     `json:"new"`
	Updated   int                     `json:"updated"`
	Problems  []CustomerImportProblem `json:"problems"`
	Preview   []CustomerImportRow     `json:"preview"` // the first 20 good rows
	Committed bool                    `json:"committed"`
}

// guessColumn matches common headings to a field.
func guessColumn(field string, headings []string) string {
	words := map[string][]string{
		"name":          {"name", "customer name", "contact name", "person"},
		"country_code":  {"country code", "code", "isd", "country"},
		"mobile":        {"mobile", "mobile number", "phone", "phone number", "whatsapp", "contact", "number", "mobile no"},
		"city":          {"city", "town", "place", "location"},
		"shop_name":     {"shop", "shop name", "firm", "firm name", "company", "business"},
		"customer_type": {"type", "customer type", "retail/wholesale"},
		"gst_number":    {"gst", "gstin", "gst number", "gst no"},
	}[field]
	for _, w := range words {
		for _, h := range headings {
			if strings.EqualFold(strings.TrimSpace(h), w) {
				return h
			}
		}
	}
	return ""
}

func importType(v string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "":
		return "", true
	case "retail", "retailer":
		return "retail", true
	case "wholesale", "wholesaler":
		return "wholesale", true
	}
	return "", false
}

func (s *Service) ImportCustomers(ctx context.Context, in CustomerImportInput, uid int64) (CustomerImportResult, error) {
	data := strings.TrimPrefix(in.CSV, "\ufeff")
	if strings.TrimSpace(data) == "" {
		return CustomerImportResult{}, invalid("the sheet is empty; save it as CSV and choose it again")
	}
	if !utf8.ValidString(data) {
		return CustomerImportResult{}, invalid("the file is not text; in Excel or Google Sheets save or download it as CSV first")
	}
	r := csv.NewReader(bytes.NewReader([]byte(data)))
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true
	head, err := r.Read()
	if err != nil {
		return CustomerImportResult{}, invalid("could not read the sheet's first row: %v", err)
	}
	out := CustomerImportResult{Headings: head, Guess: map[string]string{}, Problems: []CustomerImportProblem{}, Preview: []CustomerImportRow{}}
	for _, f := range ImportFields {
		if g := guessColumn(f, head); g != "" {
			out.Guess[f] = g
		}
	}
	if len(in.Mapping) == 0 {
		return out, nil
	}
	col := map[string]int{}
	for f, h := range in.Mapping {
		if h == "" {
			continue
		}
		known := false
		for _, k := range ImportFields {
			known = known || k == f
		}
		if !known {
			return out, invalid("%q is not a field the import fills", f)
		}
		idx := -1
		for i, x := range head {
			if x == h {
				idx = i
			}
		}
		if idx < 0 {
			return out, invalid("the sheet has no column called %q", h)
		}
		col[f] = idx
	}
	if _, ok := col["mobile"]; !ok {
		return out, invalid("choose the column that holds the mobile number")
	}
	cell := func(rec []string, f string) string {
		if i, ok := col[f]; ok && i < len(rec) {
			return strings.TrimSpace(rec[i])
		}
		return ""
	}
	var rows []CustomerImportRow
	seen := map[string]int{}
	line := 1
	for {
		rec, err := r.Read()
		line++
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			out.Problems = append(out.Problems, CustomerImportProblem{line, "this row could not be read: " + err.Error()})
			continue
		}
		if strings.TrimSpace(strings.Join(rec, "")) == "" {
			continue
		}
		if len(rows)+len(out.Problems) >= MaxCustomerImportRows {
			return out, invalid("the sheet has more than %d rows; split it", MaxCustomerImportRows)
		}
		row := CustomerImportRow{Line: line, Name: cell(rec, "name"), City: cell(rec, "city"), ShopName: cell(rec, "shop_name"),
			GSTNumber: strings.ToUpper(cell(rec, "gst_number"))}
		var okType bool
		if row.CustomerType, okType = importType(cell(rec, "customer_type")); !okType {
			out.Problems = append(out.Problems, CustomerImportProblem{line, "type must be retail or wholesale (or empty)"})
			continue
		}
		cc, m, err := NormalizePhone(cell(rec, "country_code"), cell(rec, "mobile"))
		if err != nil {
			out.Problems = append(out.Problems, CustomerImportProblem{line, strings.TrimPrefix(err.Error(), ErrInvalid.Error()+": ")})
			continue
		}
		row.CountryCode, row.Mobile = cc, m
		if row.Name == "" {
			row.Name = row.ShopName
		}
		if prev, dup := seen[cc+m]; dup {
			out.Problems = append(out.Problems, CustomerImportProblem{line, "the same number is on line " + strconv.Itoa(prev) + "; only that line is imported"})
			continue
		}
		if _, err := checkCustomer(CustomerInput{Name: row.Name, City: row.City, ShopName: row.ShopName, CustomerType: row.CustomerType, GSTNumber: row.GSTNumber, Mobile: m}); err != nil && row.Name != "" {
			out.Problems = append(out.Problems, CustomerImportProblem{line, strings.TrimPrefix(err.Error(), ErrInvalid.Error()+": ")})
			continue
		}
		seen[cc+m] = line
		rows = append(rows, row)
	}
	out.Rows = len(rows)
	err = s.inTx(ctx, func(q *db.Queries) error {
		for i := range rows {
			row := &rows[i]
			c, err := q.GetCustomerByPhone(ctx, db.GetCustomerByPhoneParams{CountryCode: row.CountryCode, Mobile: row.Mobile})
			switch {
			case err == nil:
				row.Existing = true
				out.Updated++
				if in.Commit {
					if _, err := q.UpdateCustomerFromImport(ctx, db.UpdateCustomerFromImportParams{ID: c.ID, Name: row.Name, City: row.City,
						ShopName: row.ShopName, CustomerType: row.CustomerType, GstNumber: row.GSTNumber}); err != nil {
						return err
					}
				}
			case errors.Is(err, pgx.ErrNoRows):
				if row.Name == "" {
					out.Problems = append(out.Problems, CustomerImportProblem{row.Line, "a new number needs a name or shop name"})
					row.Line = -1
					continue
				}
				out.New++
				if in.Commit {
					if _, _, err := upsertCustomer(ctx, q, CustomerInput{Name: row.Name, CountryCode: row.CountryCode, Mobile: row.Mobile,
						City: row.City, ShopName: row.ShopName, CustomerType: row.CustomerType, GSTNumber: row.GSTNumber}, 0, "import", uid); err != nil {
						return err
					}
				}
			default:
				return err
			}
		}
		return nil
	})
	if err != nil {
		return out, mapErr(err)
	}
	for _, row := range rows {
		if row.Line > 0 && len(out.Preview) < 20 {
			out.Preview = append(out.Preview, row)
		}
	}
	out.Rows = out.New + out.Updated
	out.Committed = in.Commit
	return out, nil
}
