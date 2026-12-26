package service

import (
	"context"
	"errors"
	"testing"

	"github.com/rpsoftech/cad-portal/backend/internal/storage"
)

// Labelled pictures for the stall: an exhibition's own first, then the defaults shown at every one;
// another exhibition sees only the defaults.
func TestStallAssets(t *testing.T) {
	s := newTestService(t)
	s.Store = storage.NewMemory()
	ctx := context.Background()
	png := []byte("\x89PNG\r\n\x1a\n0000000000000000")
	a := newExhibition(t, s)
	b, err := s.CreateExhibition(ctx, ExhibitionInput{Name: "Jan show", StartsOn: "2027-01-01", EndsOn: "2027-01-03"}, 0)
	if err != nil {
		t.Fatal(err)
	}

	def, err := s.AddStallAsset(ctx, StallAssetInput{Title: " Save our contact ", Data: png}, 0)
	if err != nil || !def.Default || def.Title != "Save our contact" || def.ViewURL == "" {
		t.Fatalf("default: %+v %v", def, err)
	}
	own, err := s.AddStallAsset(ctx, StallAssetInput{ExhibitionID: a.ID, Title: "Announcement group", Data: png}, 0)
	if err != nil || own.Default {
		t.Fatalf("own: %+v %v", own, err)
	}

	got, err := s.ExhibitionStallAssets(ctx, a.ID)
	if err != nil || len(got) != 2 || got[0].ID != own.ID || got[1].ID != def.ID {
		t.Fatalf("exhibition a: %+v %v", got, err)
	}
	if got, _ := s.ExhibitionStallAssets(ctx, b.ID); len(got) != 1 || got[0].ID != def.ID {
		t.Errorf("exhibition b sees only the default: %+v", got)
	}
	if got, _ := s.DefaultStallAssets(ctx); len(got) != 1 || got[0].ID != def.ID {
		t.Errorf("defaults: %+v", got)
	}

	for _, bad := range []StallAssetInput{
		{Title: "", Data: png},
		{Title: "x", Data: []byte("not a picture")},
		{Title: "x"},
	} {
		if _, err := s.AddStallAsset(ctx, bad, 0); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v, want invalid", bad.Title, err)
		}
	}
	if _, err := s.AddStallAsset(ctx, StallAssetInput{ExhibitionID: b.ID + 99, Title: "x", Data: png}, 0); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown exhibition: %v", err)
	}

	if err := s.DeleteStallAsset(ctx, own.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.ExhibitionStallAssets(ctx, a.ID); len(got) != 1 {
		t.Errorf("after delete: %+v", got)
	}
	if err := s.DeleteStallAsset(ctx, own.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete twice: %v", err)
	}
}
