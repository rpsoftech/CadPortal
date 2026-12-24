package whatsapp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNewNeedsURLAndToken(t *testing.T) {
	if New("", "t") != nil || New("https://x", " ") != nil {
		t.Error("a client without URL or token must be nil (sending off)")
	}
	if c := New("https://wa.example.com/ ", "tok"); c == nil || c.BaseURL != "https://wa.example.com" {
		t.Errorf("client = %+v", c)
	}
}

func TestSendTextAndDocument(t *testing.T) {
	var got []map[string]any
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Token") != "secret" {
			w.WriteHeader(401)
			w.Write([]byte(`{"message":"Invalid Token"}`))
			return
		}
		var b map[string]any
		json.NewDecoder(r.Body).Decode(&b)
		got = append(got, b)
		paths = append(paths, r.URL.Path)
		to := b["to"].([]any)[0].(string)
		if to == "910000000000" {
			w.Write([]byte(`{"910000000000": false}`))
			return
		}
		w.Write([]byte(`{"` + to + `": {"ID": "abc"}}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "secret")
	ctx := context.Background()

	if err := c.SendText(ctx, "919876543210", "hello"); err != nil {
		t.Fatal(err)
	}
	if err := c.SendDocument(ctx, "919876543210", "EXO-0001.pdf", []byte("%PDF"), "your order"); err != nil {
		t.Fatal(err)
	}
	if paths[0] != "/v1/send_message" || paths[1] != "/v1/send_media_64" {
		t.Errorf("paths = %v", paths)
	}
	if got[0]["msg"] != "hello" || got[1]["fileName"] != "EXO-0001.pdf" || got[1]["msg"] != "your order" {
		t.Errorf("bodies = %v", got)
	}
	if raw, _ := base64.StdEncoding.DecodeString(got[1]["base64"].(string)); string(raw) != "%PDF" {
		t.Errorf("base64 = %v", got[1]["base64"])
	}
	if err := c.SendText(ctx, "910000000000", "x"); !errors.Is(err, ErrNotOnWhatsApp) {
		t.Errorf("not on WhatsApp: %v", err)
	}
	bad := New(srv.URL, "wrong")
	if err := bad.SendText(ctx, "919876543210", "x"); err == nil || !strings.Contains(err.Error(), "Invalid Token") || strings.Contains(err.Error(), "wrong") {
		t.Errorf("bad token: %v", err)
	}
}
