package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/rpsoftech/cad-portal/backend/internal/storage"
)

// A small real JPEG header is enough for the type check; the store never decodes it.
var jpegBytes = append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}, make([]byte, 64)...)

func TestPhotoOrderLines(t *testing.T) {
	s := newTestService(t)
	s.Store = storage.NewMemory()
	ctx := context.Background()
	e := newExhibition(t, s)
	other := newExhibition(t, s)
	cat := firstCategoryID(t, s, "Pendants")
	if _, err := s.CreateDesign(ctx, DesignInput{Code: "Ganesh-2-1", Name: "Ganesh", CategoryID: cat}); err != nil {
		t.Fatal(err)
	}
	c, err := s.AddCustomer(ctx, e.ID, CustomerInput{Name: "Ramesh", Mobile: "9876543210"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddOrderPhoto(ctx, e.ID, []byte("not a picture"), 0); !errors.Is(err, ErrInvalid) {
		t.Errorf("a text file as a photo: %v", err)
	}
	p, err := s.AddOrderPhoto(ctx, e.ID, jpegBytes, 0)
	if err != nil || !strings.HasPrefix(p.Key, "ex-order-photos/") {
		t.Fatalf("photo = %+v, %v", p, err)
	}
	theirs, err := s.AddOrderPhoto(ctx, other.ID, jpegBytes, 0)
	if err != nil {
		t.Fatal(err)
	}

	// A line needs a code or a photo; a photo from another exhibition is refused.
	for _, l := range []ExOrderLineInput{
		{Pieces: 1, Purity: "999"},
		{PhotoKey: theirs.Key, Pieces: 1, Purity: "999"},
		{PhotoKey: "ex-order-photos/made-up", Pieces: 1, Purity: "999"},
	} {
		if _, err := s.CreateExhibitionOrder(ctx, e.ID, ExOrderInput{CustomerID: c.ID, Lines: []ExOrderLineInput{l}}, 0); !errors.Is(err, ErrInvalid) {
			t.Errorf("line %+v: %v", l, err)
		}
	}

	o, err := s.CreateExhibitionOrder(ctx, e.ID, ExOrderInput{CustomerID: c.ID, Lines: []ExOrderLineInput{
		{DesignCode: "Ganesh-2-1", Pieces: 2, Purity: "999"},
		{PhotoKey: p.Key, Pieces: 5, Purity: "999", Notes: " small Ganesh, blue box "},
	}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	l := o.Lines[1]
	if o.NeedsDesign != 1 || !l.NeedsDesign || l.DesignCode != "" || l.DesignID != nil || l.PhotoURL == "" || l.Notes != "small Ganesh, blue box" || o.Pieces != 7 {
		t.Fatalf("order = %+v, photo line = %+v", o, l)
	}
	rows, err := s.ListExhibitionOrders(ctx, e.ID, ExOrderFilter{})
	if err != nil || len(rows) != 1 || rows[0].NeedsDesign != 1 {
		t.Fatalf("list = %+v, %v", rows, err)
	}
	if b := s.OrderLinePhoto(ctx, p.Key); len(b) != len(jpegBytes) {
		t.Errorf("slip photo is %d bytes", len(b))
	}

	// Staff match the photo to a design later: the photo stays with the line.
	up, err := s.UpdateExhibitionOrder(ctx, o.ID, ExOrderInput{Lines: []ExOrderLineInput{
		{DesignCode: "Ganesh-2-1", Pieces: 2, Purity: "999"},
		{DesignCode: "ganesh-2-1", PhotoKey: p.Key, Pieces: 5, Purity: "999", Notes: "small Ganesh, blue box"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if up.NeedsDesign != 0 || up.Lines[1].DesignCode != "Ganesh-2-1" || up.Lines[1].PhotoKey != p.Key || up.Lines[1].NeedsDesign {
		t.Fatalf("matched = %+v", up.Lines[1])
	}
}

func TestDesignLinks(t *testing.T) {
	s := newTestService(t)
	s.Store = storage.NewMemory()
	ctx := context.Background()
	now := time.Now()
	e := newExhibition(t, s)
	shown := firstCategoryID(t, s, "Pendants")
	hidden := firstCategoryID(t, s, "Rings")
	for _, d := range []DesignInput{
		{Code: "Lakshmiji-1-1", Name: "Lakshmi", CategoryID: shown},
		{Code: "Ring-9", Name: "Ring", CategoryID: hidden},
	} {
		if _, err := s.CreateDesign(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	c, err := s.AddCustomer(ctx, e.ID, CustomerInput{Name: "Mehta", Mobile: "9876543210"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []DesignLinkInput{
		{ExhibitionID: e.ID},
		{ExhibitionID: e.ID, CategoryIDs: []int64{shown}, Days: 31},
		{ExhibitionID: e.ID, CategoryIDs: []int64{987654}},
	} {
		if _, err := s.CreateDesignLink(ctx, c.ID, in, 0, now); !errors.Is(err, ErrInvalid) {
			t.Errorf("link %+v: %v", in, err)
		}
	}
	l, err := s.CreateDesignLink(ctx, c.ID, DesignLinkInput{ExhibitionID: e.ID, CategoryIDs: []int64{shown, shown}}, 0, now)
	if err != nil || !strings.HasPrefix(l.Path, "/pick/") || !l.Active || len(l.CategoryIDs) != 1 {
		t.Fatalf("link = %+v, %v", l, err)
	}
	token := strings.TrimPrefix(l.Path, "/pick/")
	if !l.ExpiresAt.After(now.Add(6*24*time.Hour)) || l.ExpiresAt.After(now.Add(8*24*time.Hour)) {
		t.Errorf("expires %v, want 7 days", l.ExpiresAt)
	}

	page, err := s.OpenDesignLink(ctx, token, now)
	if err != nil {
		t.Fatal(err)
	}
	if page.Name != "Mehta" || len(page.Designs) != 1 || page.Designs[0].Code != "Lakshmiji-1-1" || len(page.Alloys) == 0 {
		t.Fatalf("page = %+v", page)
	}
	alloy := page.Alloys[0]
	if _, err := s.OpenDesignLink(ctx, token+"x", now); !errors.Is(err, ErrNotFound) {
		t.Errorf("a wrong token: %v", err)
	}
	if _, err := s.OpenDesignLink(ctx, token, now.Add(8*24*time.Hour)); !errors.Is(err, ErrNotFound) {
		t.Errorf("an expired link: %v", err)
	}

	order := func(code, purity string) error {
		in := LinkOrderInput{Notes: "for Diwali"}
		in.Lines = append(in.Lines, struct {
			DesignCode string `json:"design_code"`
			Pieces     int32  `json:"pieces"`
			Purity     string `json:"purity"`
		}{code, 3, purity})
		_, err := s.SendLinkOrder(ctx, token, in, now)
		return err
	}
	if err := order("Ring-9", alloy); !errors.Is(err, ErrInvalid) {
		t.Errorf("a design not on the link: %v", err)
	}
	if err := order("Lakshmiji-1-1", "made-up"); !errors.Is(err, ErrInvalid) {
		t.Errorf("an alloy not on the list: %v", err)
	}
	for i := 0; i < maxLinkRequests; i++ {
		if err := order("Lakshmiji-1-1", alloy); err != nil {
			t.Fatalf("request %d: %v", i+1, err)
		}
	}
	if err := order("Lakshmiji-1-1", alloy); !errors.Is(err, ErrConflict) {
		t.Errorf("one request too many: %v", err)
	}
	rows, err := s.ListExhibitionOrders(ctx, e.ID, ExOrderFilter{})
	if err != nil || len(rows) != maxLinkRequests || rows[0].Status != ExOrderRequested {
		t.Fatalf("requests = %d, %v", len(rows), err)
	}
	d, err := s.GetExhibitionOrder(ctx, rows[0].ID)
	if err != nil || !d.FromLink || d.Pieces != 3 || d.Notes != "for Diwali" {
		t.Fatalf("request = %+v, %v", d, err)
	}
	// Staff confirm the request.
	ok, err := s.UpdateExhibitionOrder(ctx, d.ID, ExOrderInput{Status: ExOrderAsked, Notes: d.Notes})
	if err != nil || ok.Status != ExOrderAsked {
		t.Fatalf("confirm = %+v, %v", ok, err)
	}

	if _, err := s.RevokeDesignLink(ctx, l.ID, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenDesignLink(ctx, token, now); !errors.Is(err, ErrNotFound) {
		t.Errorf("a turned off link: %v", err)
	}
	list, err := s.CustomerDesignLinks(ctx, c.ID, now)
	if err != nil || len(list) != 1 || list[0].Active || list[0].Opens != 1 || list[0].Requests != maxLinkRequests || list[0].Path != "" {
		t.Fatalf("links = %+v, %v", list, err)
	}
}
