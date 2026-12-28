package service

import (
	"context"
	"strings"
	"testing"
	"time"
)

// The reception summary carries the visitor's history: the newest remarks (not the automatic
// "saved without a code" note), liked designs and orders with what was asked for.
func TestReceptionLookupShowsHistory(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	cats, _ := s.ListCategories(ctx)
	for _, code := range []string{"Lakshmiji-1-1", "Ganesh-1-1"} {
		if _, err := s.CreateDesign(ctx, DesignInput{Code: code, Name: code, CategoryID: cats[0].ID}); err != nil {
			t.Fatal(err)
		}
	}
	e := newExhibition(t, s)
	c, err := s.AddCustomer(ctx, e.ID, CustomerInput{Name: "Mehta", Mobile: "9876511111"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []string{"first", "second", "third", "fourth"} {
		if _, err := s.AddCustomerRemark(ctx, c.ID, e.ID, r, 0); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.LikeDesign(ctx, c.ID, "Ganesh-1-1", e.ID, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateExhibitionOrder(ctx, e.ID, ExOrderInput{CustomerID: c.ID, Lines: []ExOrderLineInput{
		{DesignCode: "Lakshmiji-1-1", Pieces: 2, Purity: "999"}, {DesignCode: "Ganesh-1-1", Pieces: 1, Purity: "22K"},
	}}, 0); err != nil {
		t.Fatal(err)
	}

	m, err := s.LookupVisitor(ctx, "91", "9876511111", e.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Remarks) != 3 || m.Remarks[0].Body != "fourth" || m.Remarks[2].Body != "second" {
		t.Errorf("remarks: %+v", m.Remarks)
	}
	for _, r := range m.Remarks {
		if r.Body == otpSkippedNotice {
			t.Errorf("the automatic note is not history: %+v", m.Remarks)
		}
	}
	if len(m.Liked) != 1 || m.Liked[0].Code != "Ganesh-1-1" {
		t.Errorf("liked: %+v", m.Liked)
	}
	if len(m.Orders) != 1 || m.Orders[0].Pieces != 3 || !strings.Contains(m.Orders[0].Items, "Lakshmiji-1-1 × 2 999") ||
		!strings.HasSuffix(m.Orders[0].Items, "Ganesh-1-1 × 1 22K") || m.Orders[0].Number == "" {
		t.Errorf("orders: %+v", m.Orders)
	}

	// The day's counter: one visitor, new today, with no card photo yet, and one order of 3 pieces.
	today := s.ExhibitionDay(time.Now())
	st, err := s.ExhibitionDayStats(ctx, e.ID, today)
	if err != nil {
		t.Fatal(err)
	}
	if st.Visitors != 1 || st.NewVisitors != 1 || st.Returning != 0 || st.NoCard != 1 || st.Orders != 1 || st.Pieces != 3 {
		t.Errorf("today: %+v", st)
	}
	// A customer saved before the day they come is returning.
	old, err := s.AddCustomer(ctx, 0, CustomerInput{Name: "Old Shop", Mobile: "9876522222"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pool.Exec(ctx, `UPDATE customers SET created_at = now() - interval '30 days' WHERE id = $1`, old.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MarkVisit(ctx, e.ID, old.ID, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetVisitInterest(ctx, e.ID, old.ID, "interested"); err != nil {
		t.Fatal(err)
	}
	st, _ = s.ExhibitionDayStats(ctx, e.ID, today)
	if st.Visitors != 2 || st.NewVisitors != 1 || st.Returning != 1 || st.Interested != 1 {
		t.Errorf("with a returning visitor: %+v", st)
	}
	if all, _ := s.ExhibitionDayStats(ctx, e.ID, ""); all.Visitors != 2 || all.Day != "" {
		t.Errorf("every day: %+v", all)
	}
	if other, _ := s.ExhibitionDayStats(ctx, e.ID, "2020-01-01"); other.Visitors != 0 || other.Orders != 0 {
		t.Errorf("another day: %+v", other)
	}
	if _, err := s.ExhibitionDayStats(ctx, e.ID, "26-12-2026"); err == nil {
		t.Error("a bad day must be refused")
	}
}
