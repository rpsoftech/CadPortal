package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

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
