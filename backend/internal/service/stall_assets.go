package service

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/rpsoftech/cad-portal/backend/internal/db"
)

// StallAsset is a labelled picture reception shows a visitor at the stall (Keyur, Dec 26), such as a QR
// code for the announcement group, for saving our contact card, or for a WhatsApp chat with us. An asset
// with no exhibition is a default, shown at every exhibition. ViewURL shows the picture for a while.
type StallAsset struct {
	ID           int64  `json:"id"`
	ExhibitionID int64  `json:"exhibition_id,omitempty"`
	Title        string `json:"title"`
	Default      bool   `json:"default"`
	ViewURL      string `json:"view_url"`
}

// StallAssetLinkTTL is how long a stall picture's link stays the same: the pictures are QR codes and
// banners shown again and again, so the phone keeps them for this long instead of fetching them each time.
const StallAssetLinkTTL = 12 * time.Hour

func (s *Service) stallAssetView(ctx context.Context, a db.StallAsset) StallAsset {
	v := StallAsset{ID: a.ID, ExhibitionID: a.ExhibitionID.Int64, Title: a.Title, Default: !a.ExhibitionID.Valid}
	if s.Store != nil {
		if u, err := s.Store.PresignView(ctx, a.MediaKey, a.MediaType, StallAssetLinkTTL); err == nil {
			v.ViewURL = u
		}
	}
	return v
}

// StallAssetInput is what an admin adds: a label, the picture, and the exhibition (0 for every one).
type StallAssetInput struct {
	ExhibitionID int64
	Title        string
	Data         []byte
}

// AddStallAsset stores a labelled picture (JPEG, PNG or WebP, at most 8 MB) for one exhibition or, with
// no exhibition, for every one.
func (s *Service) AddStallAsset(ctx context.Context, in StallAssetInput, uid int64) (StallAsset, error) {
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" || utf8.RuneCountInString(in.Title) > 80 {
		return StallAsset{}, invalid("a label is required (at most 80 characters)")
	}
	if s.Store == nil {
		return StallAsset{}, conflictf("file storage is not set up on this server")
	}
	if len(in.Data) == 0 || len(in.Data) > maxCardPhoto {
		return StallAsset{}, invalid("the picture must be at most 8 MB")
	}
	ct := http.DetectContentType(in.Data)
	if ct != "image/jpeg" && ct != "image/png" && ct != "image/webp" {
		return StallAsset{}, invalid("the picture must be a JPEG, PNG or WebP image")
	}
	if in.ExhibitionID > 0 {
		if _, err := s.Q.GetExhibition(ctx, in.ExhibitionID); err != nil {
			return StallAsset{}, mapErr(err)
		}
	}
	key := "stall-assets/" + randomHex(12)
	if err := s.Store.PutMedia(ctx, key, ct, bytes.NewReader(in.Data)); err != nil {
		return StallAsset{}, err
	}
	a, err := s.Q.AddStallAsset(ctx, db.AddStallAssetParams{
		ExhibitionID: pgtype.Int8{Int64: in.ExhibitionID, Valid: in.ExhibitionID > 0}, Title: in.Title,
		MediaKey: key, MediaType: ct, CreatedBy: pgtype.Int8{Int64: uid, Valid: uid > 0},
	})
	if err != nil {
		_ = s.Store.Delete(ctx, key)
		return StallAsset{}, mapErr(err)
	}
	return s.stallAssetView(ctx, a), nil
}

// DeleteStallAsset removes a picture and its file.
func (s *Service) DeleteStallAsset(ctx context.Context, id int64) error {
	a, err := s.Q.DeleteStallAsset(ctx, id)
	if err != nil {
		return mapErr(err)
	}
	if s.Store != nil {
		_ = s.Store.Delete(ctx, a.MediaKey)
	}
	return nil
}

// DefaultStallAssets lists the pictures shown at every exhibition.
func (s *Service) DefaultStallAssets(ctx context.Context) ([]StallAsset, error) {
	return s.stallAssets(ctx, db.ListStallAssetsParams{OnlyDefaults: true})
}

// ExhibitionStallAssets is what reception can show at this exhibition: its own pictures first, then the
// defaults.
func (s *Service) ExhibitionStallAssets(ctx context.Context, exhibitionID int64) ([]StallAsset, error) {
	if _, err := s.Q.GetExhibition(ctx, exhibitionID); err != nil {
		return nil, mapErr(err)
	}
	return s.stallAssets(ctx, db.ListStallAssetsParams{ExhibitionID: exhibitionID})
}

func (s *Service) stallAssets(ctx context.Context, p db.ListStallAssetsParams) ([]StallAsset, error) {
	rows, err := s.Q.ListStallAssets(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]StallAsset, 0, len(rows))
	for _, a := range rows {
		out = append(out, s.stallAssetView(ctx, a))
	}
	return out, nil
}
