package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/rpsoftech/cad-portal/backend/internal/db"
)

// The stall extras: the day-end top designs, the designs a visitor liked (sent to them as a list),
// and the paper backup slip (in export).

// TopDesigns ranks an exhibition's designs by pieces asked for; day "" counts every day.
func (s *Service) TopDesigns(ctx context.Context, exhibitionID int64, day string) ([]db.TopExhibitionDesignsRow, error) {
	d, err := parseDueDate(day)
	if err != nil {
		return nil, invalid("day must be a date like 2026-12-26")
	}
	if _, err := s.Q.GetExhibition(ctx, exhibitionID); err != nil {
		return nil, mapErr(err)
	}
	return nonNil(s.Q.TopExhibitionDesigns(ctx, db.TopExhibitionDesignsParams{
		ExhibitionID: exhibitionID, Day: d, Tz: s.exhibitionTZ().String(),
	}))
}

// LikeDesign marks a design as liked by a customer (typed or scanned code).
func (s *Service) LikeDesign(ctx context.Context, customerID int64, code string, exhibitionID int64, uid int64) ([]db.ListLikedDesignsRow, error) {
	if _, err := s.Q.GetCustomer(ctx, customerID); err != nil {
		return nil, mapErr(err)
	}
	d, err := s.Q.FindDesignForOrder(ctx, strings.TrimSpace(code))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, &UnknownDesignsError{Codes: []string{strings.TrimSpace(code)}}
	}
	if err != nil {
		return nil, mapErr(err)
	}
	if err := s.Q.AddLikedDesign(ctx, db.AddLikedDesignParams{
		CustomerID: customerID, DesignID: d.ID, ExhibitionID: pgtype.Int8{Int64: exhibitionID, Valid: exhibitionID > 0},
		CreatedBy: pgtype.Int8{Int64: uid, Valid: uid > 0},
	}); err != nil {
		return nil, mapErr(err)
	}
	return nonNil(s.Q.ListLikedDesigns(ctx, customerID))
}

func (s *Service) UnlikeDesign(ctx context.Context, customerID, designID int64) ([]db.ListLikedDesignsRow, error) {
	if _, err := s.Q.RemoveLikedDesign(ctx, db.RemoveLikedDesignParams{CustomerID: customerID, DesignID: designID}); err != nil {
		return nil, mapErr(err)
	}
	return nonNil(s.Q.ListLikedDesigns(ctx, customerID))
}

func (s *Service) LikedDesigns(ctx context.Context, customerID int64) ([]db.ListLikedDesignsRow, error) {
	return nonNil(s.Q.ListLikedDesigns(ctx, customerID))
}

// LikedDesignsMessage is the list as it goes on WhatsApp.
func LikedDesignsMessage(name string, rows []db.ListLikedDesignsRow) string {
	var b strings.Builder
	if strings.TrimSpace(name) != "" {
		fmt.Fprintf(&b, "Dear %s,\n", strings.TrimSpace(name))
	}
	b.WriteString("The designs you liked at our stall:\n")
	for i, r := range rows {
		size := ""
		if r.Size != "" {
			size = " - size " + r.Size
		}
		fmt.Fprintf(&b, "%d. %s %s%s\n", i+1, r.Code, r.Name, size)
	}
	b.WriteString("Reply with the design numbers to order.")
	return b.String()
}

// SendLikedDesigns queues the liked list for the customer's own number. It goes out with the other
// queued messages, after the pause; a customer who opted out gets nothing.
func (s *Service) SendLikedDesigns(ctx context.Context, customerID int64, uid int64) error {
	if s.whatsApp(ctx) == nil {
		return ErrWhatsAppOff
	}
	c, err := s.Q.GetCustomer(ctx, customerID)
	if err != nil {
		return mapErr(err)
	}
	if c.WhatsappOptOut {
		return conflictf("%s asked for no WhatsApp messages", c.Name)
	}
	rows, err := s.Q.ListLikedDesigns(ctx, customerID)
	if err != nil {
		return mapErr(err)
	}
	if len(rows) == 0 {
		return invalid("mark the designs they liked first")
	}
	_, err = s.Q.QueueWhatsapp(ctx, db.QueueWhatsappParams{
		CustomerID: pgtype.Int8{Int64: c.ID, Valid: true}, Kind: "liked_designs",
		ToNumbers: []string{WhatsAppNumber(c.CountryCode, c.Mobile)}, Body: LikedDesignsMessage(c.Name, rows),
		CreatedBy: pgtype.Int8{Int64: uid, Valid: uid > 0},
	})
	return mapErr(err)
}

// TopDesignsMessage is the day's top designs as they go on WhatsApp: the ten most asked for.
func TopDesignsMessage(exhibition, day string, rows []db.TopExhibitionDesignsRow) string {
	var b strings.Builder
	when := "so far"
	if day != "" {
		if t, err := time.Parse("2006-01-02", day); err == nil {
			when = "on " + t.Format("2 Jan")
		}
	}
	fmt.Fprintf(&b, "Our most asked-for designs at %s %s:\n", exhibition, when)
	for i, r := range rows {
		if i == 10 {
			break
		}
		fmt.Fprintf(&b, "%d. %s %s\n", i+1, r.DesignCode, r.DesignName)
	}
	b.WriteString("Reply with the design numbers to order.")
	return b.String()
}

// TopDesignsSend says who the top designs list would go to, and whether it was queued.
type TopDesignsSend struct {
	Recipients int    `json:"recipients"`
	Message    string `json:"message"`
	Queued     bool   `json:"queued"`
}

// SendTopDesigns queues the top designs list for the exhibition's visitors who agreed to WhatsApp
// updates, have not opted out, and are not known to be off WhatsApp. With preview it only counts
// them and shows the message. Numbers go 50 to a call, each call after the Settings pause.
func (s *Service) SendTopDesigns(ctx context.Context, exhibitionID int64, day string, preview bool, uid int64) (TopDesignsSend, error) {
	e, err := s.Q.GetExhibition(ctx, exhibitionID)
	if err != nil {
		return TopDesignsSend{}, mapErr(err)
	}
	rows, err := s.TopDesigns(ctx, exhibitionID, day)
	if err != nil {
		return TopDesignsSend{}, err
	}
	if len(rows) == 0 {
		return TopDesignsSend{}, invalid("there are no orders to rank yet")
	}
	nums, err := s.Q.ExhibitionBroadcastNumbers(ctx, exhibitionID)
	if err != nil {
		return TopDesignsSend{}, mapErr(err)
	}
	out := TopDesignsSend{Recipients: len(nums), Message: TopDesignsMessage(e.Name, day, rows)}
	if preview {
		return out, nil
	}
	if s.whatsApp(ctx) == nil {
		return out, ErrWhatsAppOff
	}
	if len(nums) == 0 {
		return out, invalid("no visitor of this exhibition agreed to WhatsApp updates")
	}
	err = s.inTx(ctx, func(q *db.Queries) error {
		for i := 0; i < len(nums); i += 50 {
			var to []string
			for _, n := range nums[i:min(i+50, len(nums))] {
				to = append(to, n.Number)
			}
			if _, err := q.QueueWhatsapp(ctx, db.QueueWhatsappParams{
				ExhibitionID: pgtype.Int8{Int64: exhibitionID, Valid: true}, Kind: "top_designs", ToNumbers: to,
				Body: out.Message, CreatedBy: pgtype.Int8{Int64: uid, Valid: uid > 0},
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return out, mapErr(err)
	}
	out.Queued = true
	return out, nil
}

// DayStats is the reception dashboard for one day of an exhibition (Day "" counts every day). Returning
// visitors were already in the customer list before the day they were first marked here.
type DayStats struct {
	Day         string `json:"day"`
	Visitors    int32  `json:"visitors"`
	NewVisitors int32  `json:"new_visitors"`
	Returning   int32  `json:"returning"`
	Interested  int32  `json:"interested"`
	NoCard      int32  `json:"no_card"`
	Orders      int32  `json:"orders"`
	Pieces      int32  `json:"pieces"`
}

// ExhibitionDayStats counts the day's visitors (new and returning), interested visitors, visitors still
// without a visiting card photo, and orders with their pieces. Counts only: no prices, costing or weights.
func (s *Service) ExhibitionDayStats(ctx context.Context, exhibitionID int64, day string) (DayStats, error) {
	if _, err := s.Q.GetExhibition(ctx, exhibitionID); err != nil {
		return DayStats{}, mapErr(err)
	}
	d, err := parseDueDate(day)
	if err != nil {
		return DayStats{}, invalid("day must be a date like 2026-12-26")
	}
	r, err := s.Q.ExhibitionDayStats(ctx, db.ExhibitionDayStatsParams{ExhibitionID: exhibitionID, Day: d, Tz: s.exhibitionTZ().String()})
	if err != nil {
		return DayStats{}, err
	}
	return DayStats{Day: day, Visitors: r.Visitors, NewVisitors: r.NewVisitors, Returning: r.Visitors - r.NewVisitors,
		Interested: r.Interested, NoCard: r.NoCard, Orders: r.Orders, Pieces: r.Pieces}, nil
}

// customerCitiesLimit is how many cities the city field's suggestions carry.
const customerCitiesLimit = 500

// CustomerCities is the list of cities already saved on customers, for the staff form's suggestions
// (Keyur, Dec 27: "show them the previous unique list of cities so they don't need to type"). Spellings
// that differ only in capitals or spaces count as one, shown the way staff typed it most often.
func (s *Service) CustomerCities(ctx context.Context) ([]string, error) {
	rows, err := s.Q.CustomerCities(ctx, customerCitiesLimit)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.City)
	}
	return out, nil
}
