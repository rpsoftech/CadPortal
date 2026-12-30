package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// Keyur, Dec 28: design links go through the WhatsApp server, never a wa.me link, and a failed send
// shows its reason and goes again only when staff press for it.
func TestDesignLinkGoesThroughTheSendQueue(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	now := time.Now()
	e := newExhibition(t, s)
	cat := firstCategoryID(t, s, "Pendants")
	c, err := s.AddCustomer(ctx, e.ID, CustomerInput{Name: "Mehta", Mobile: "9876543210"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	in := DesignLinkInput{ExhibitionID: e.ID, CategoryIDs: []int64{cat}, Send: true}

	s.WhatsApp = nil
	if _, err := s.CreateDesignLink(ctx, c.ID, in, 0, now); !errors.Is(err, ErrWhatsAppOff) {
		t.Errorf("send with WhatsApp off: %v", err)
	}
	wa := &fakeWA{}
	s.WhatsApp = wa
	s.AppBaseURL = ""
	if _, err := s.CreateDesignLink(ctx, c.ID, in, 0, now); !errors.Is(err, ErrConflict) {
		t.Errorf("send with no public address: %v", err)
	}
	if links, _ := s.CustomerDesignLinks(ctx, c.ID, now); len(links) != 0 {
		t.Errorf("a refused send still made %d links", len(links))
	}
	s.AppBaseURL = "https://portal.example/"

	drain := func() {
		for i := 0; i < 10; i++ {
			if more, err := s.SendNextQueued(ctx); err != nil {
				t.Fatal(err)
			} else if !more {
				return
			}
		}
	}
	drain() // anything queued for the new customer
	wa.sent = nil

	wa.fail = errors.New("whatsapp server: 502 Bad Gateway")
	l, err := s.CreateDesignLink(ctx, c.ID, in, 0, now)
	if err != nil || l.QueueID == 0 || !strings.HasPrefix(l.URL, "https://portal.example/pick/") {
		t.Fatalf("link = %+v, %v", l, err)
	}
	if m, _ := s.CustomerQueuedMessage(ctx, c.ID, l.QueueID); m.Status != "queued" || m.Kind != "design_link" {
		t.Errorf("before sending: %+v", m)
	}
	if _, err := s.RetryQueuedMessage(ctx, c.ID, l.QueueID); !errors.Is(err, ErrConflict) {
		t.Errorf("send again while still queued: %v", err)
	}
	drain()
	m, err := s.CustomerQueuedMessage(ctx, c.ID, l.QueueID)
	if err != nil || m.Status != "failed" || !strings.Contains(m.Error, "502") {
		t.Fatalf("after a failed send: %+v, %v", m, err)
	}
	drain()
	if len(wa.sent) != 1 {
		t.Errorf("a failed send was tried again on its own: %v", wa.sent)
	}
	if _, err := s.CustomerQueuedMessage(ctx, c.ID+1000, l.QueueID); !errors.Is(err, ErrNotFound) {
		t.Errorf("another customer's message: %v", err)
	}

	wa.fail = nil
	if m, err := s.RetryQueuedMessage(ctx, c.ID, l.QueueID); err != nil || m.Status != "queued" || m.Error != "" {
		t.Fatalf("send again = %+v, %v", m, err)
	}
	drain()
	if m, _ := s.CustomerQueuedMessage(ctx, c.ID, l.QueueID); m.Status != "sent" || m.SentAt == nil {
		t.Errorf("after sending again: %+v", m)
	}
	want := "919876543210|Hi Mehta, thank you for visiting us at " + e.Name + ". Pick the designs you like here and send us your order: " + l.URL
	if len(wa.sent) != 2 || wa.sent[1] != want {
		t.Errorf("sent = %q", wa.sent)
	}

	if _, err := s.SetCustomerOptOut(ctx, c.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateDesignLink(ctx, c.ID, in, 0, now); !errors.Is(err, ErrConflict) {
		t.Errorf("send to a customer who asked for no messages: %v", err)
	}
}
