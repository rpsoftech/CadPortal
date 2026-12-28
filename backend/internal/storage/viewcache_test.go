package storage

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestViewLinksStayTheSameWithinAWindow(t *testing.T) {
	r, err := NewR2(Config{Endpoint: "https://example.r2.test", Bucket: "b", AccessKeyID: "id", SecretAccessKey: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	at := time.Date(2026, 12, 27, 10, 5, 0, 0, time.UTC)
	link := func(now time.Time) string {
		r.nowFn = func() time.Time { return now }
		u, err := r.PresignView(ctx, "stall-assets/abc", "image/png", time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	a, b, c := link(at), link(at.Add(50*time.Minute)), link(at.Add(56*time.Minute))
	if a != b {
		t.Fatalf("links in one window differ:\n%s\n%s", a, b)
	}
	if a == c {
		t.Fatal("the next window should sign a new link")
	}
	q, _ := url.Parse(a)
	if got := q.Query().Get("X-Amz-Date"); got != "20261227T100000Z" {
		t.Errorf("signed at %s, want the window's start", got)
	}
	if got := q.Query().Get("X-Amz-Expires"); got != "7200" {
		t.Errorf("expires %s, want two windows (7200)", got)
	}
	if got := q.Query().Get("response-cache-control"); !strings.Contains(got, "immutable") {
		t.Errorf("cache control %q, want the picture kept", got)
	}
}

func TestLocalViewLinksStayTheSameAndStayGood(t *testing.T) {
	l, err := NewLocal(t.TempDir(), testSecret)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	at := time.Date(2026, 12, 27, 10, 59, 0, 0, time.UTC)
	l.now = func() time.Time { return at }
	a, _ := l.PresignView(ctx, "k1", "image/jpeg", time.Hour)
	l.now = func() time.Time { return at.Add(-30 * time.Minute) }
	b, _ := l.PresignView(ctx, "k1", "image/jpeg", time.Hour)
	if a != b {
		t.Fatalf("links in one window differ:\n%s\n%s", a, b)
	}
	// Handed out at 10:59, the link is still good an hour later.
	l.now = func() time.Time { return at.Add(time.Hour) }
	u, _ := url.Parse(a)
	q := u.Query()
	if !l.Verify("k1", q.Get("filename"), q.Get("expires"), q.Get("sig")) {
		t.Fatal("the link should still work an hour after it was handed out")
	}
}
