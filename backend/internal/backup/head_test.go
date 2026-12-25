package backup

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Head maps the bucket's answers: 200 readable, 403 the token may not read, 404 missing.
func TestS3Head(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/ok.dump.age"):
			w.Header().Set("Content-Length", "4")
			w.WriteHeader(http.StatusOK)
		case strings.HasSuffix(r.URL.Path, "/locked.dump.age"):
			w.WriteHeader(http.StatusForbidden)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	s, err := NewS3(S3Config{Endpoint: srv.URL, Bucket: "backups", AccessKeyID: "k", SecretAccessKey: "s"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := s.Head(ctx, "db/ok.dump.age"); err != nil {
		t.Errorf("readable: %v", err)
	}
	if err := s.Head(ctx, "db/locked.dump.age"); !errors.Is(err, ErrForbidden) {
		t.Errorf("forbidden: %v", err)
	}
	if err := s.Head(ctx, "db/gone.dump.age"); !errors.Is(err, ErrNoObject) {
		t.Errorf("missing: %v", err)
	}
}
