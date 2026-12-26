package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/rpsoftech/cad-portal/backend/internal/db"
)

// A new order's slip goes out on its own only when it can reach the customer (Keyur, Dec 26).
func TestOrderAutoSend(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	d := ExOrderDetail{Status: "asked", Customer: db.Customer{Mobile: "9876543210"}}
	if ok, why := s.OrderAutoSend(ctx, d); ok || !strings.Contains(why, "not set up") {
		t.Errorf("WhatsApp off: %v %q", ok, why)
	}
	s.WhatsApp = &fakeWA{}
	if ok, why := s.OrderAutoSend(ctx, d); !ok || why != "" {
		t.Errorf("ready: %v %q", ok, why)
	}
	now := time.Now()
	for name, x := range map[string]ExOrderDetail{
		"no mobile number": {Status: "asked"},
		"no WhatsApp":      {Status: "asked", Customer: db.Customer{Mobile: "9876543210", WhatsappOptOut: true}},
		"dropped":          {Status: ExOrderDropped, Customer: db.Customer{Mobile: "9876543210"}},
		"already sent":     {Status: "asked", Customer: db.Customer{Mobile: "9876543210"}, WhatsappSentAt: &now},
	} {
		if ok, why := s.OrderAutoSend(ctx, x); ok || why == "" {
			t.Errorf("%s: %v %q", name, ok, why)
		}
	}
}
