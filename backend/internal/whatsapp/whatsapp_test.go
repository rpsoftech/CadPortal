package whatsapp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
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

func TestDigits(t *testing.T) {
	for in, want := range map[string]string{
		"+91 98765-43210": "919876543210", "0091 98765 43210": "919876543210", "919876543210": "919876543210",
		"(44) 7700 900123": "447700900123",
	} {
		if got := Digits(in); got != want {
			t.Errorf("Digits(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSendTextAndDocument(t *testing.T) {
	var got []map[string]any
	var raw []string
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Token") != "secret" {
			w.WriteHeader(401)
			w.Write([]byte(`{"message":"Invalid Token"}`))
			return
		}
		body, _ := io.ReadAll(r.Body)
		raw = append(raw, string(body))
		var b map[string]any
		json.Unmarshal(body, &b)
		got = append(got, b)
		paths = append(paths, r.URL.Path)
		out := map[string]any{}
		for _, n := range b["to"].([]any) {
			if n == "910000000000" {
				out[n.(string)] = false
			} else {
				out[n.(string)] = map[string]any{"ID": "abc"}
			}
		}
		json.NewEncoder(w).Encode(out)
	}))
	defer srv.Close()
	c := New(srv.URL, "secret")
	ctx := context.Background()

	if res, err := c.SendText(ctx, []string{"+91 98765 43210"}, "hello"); err != nil || res["919876543210"] != nil {
		t.Fatal(res, err)
	}
	// The numbers go as a JSON array of strings, digits only, no +.
	if !strings.Contains(raw[0], `"to":["919876543210"]`) {
		t.Errorf("body = %s", raw[0])
	}
	if _, err := c.SendDocument(ctx, []string{"919876543210"}, "EXO-0001.pdf", []byte("%PDF"), "your order"); err != nil {
		t.Fatal(err)
	}
	if paths[0] != "/v1/send_message" || paths[1] != "/v1/send_media_64" {
		t.Errorf("paths = %v", paths)
	}
	if got[0]["msg"] != "hello" || got[1]["fileName"] != "EXO-0001.pdf" || got[1]["msg"] != "your order" {
		t.Errorf("bodies = %v", got)
	}
	if b, _ := base64.StdEncoding.DecodeString(got[1]["base64"].(string)); string(b) != "%PDF" {
		t.Errorf("base64 = %v", got[1]["base64"])
	}
	// Several people get one message in one call; repeats are sent once; each gets its own result.
	res, err := c.SendText(ctx, []string{"+91 98765 43210", "910000000000", "919876543210", "44 7700 900123"}, "day end")
	if err != nil || len(paths) != 3 {
		t.Fatal(err, paths)
	}
	if !strings.Contains(raw[2], `"to":["919876543210","910000000000","447700900123"]`) {
		t.Errorf("batched body = %s", raw[2])
	}
	if res["919876543210"] != nil || !errors.Is(res["910000000000"], ErrNotOnWhatsApp) || res["447700900123"] != nil {
		t.Errorf("results = %v", res)
	}
	if _, err := c.SendText(ctx, []string{"12"}, "x"); err == nil || len(paths) != 3 {
		t.Errorf("a short number must be refused before any call: %v", err)
	}
	bad := New(srv.URL, "wrong")
	if _, err := bad.SendText(ctx, []string{"919876543210"}, "x"); err == nil || !strings.Contains(err.Error(), "Invalid Token") || strings.Contains(err.Error(), "wrong") {
		t.Errorf("bad token: %v", err)
	}
}

func TestBaseURLTakesAddressWithOrWithoutV1(t *testing.T) {
	for in, want := range map[string]string{
		"https://wa.example.com":        "https://wa.example.com",
		"https://wa.example.com/":       "https://wa.example.com",
		" http://103.0.0.1:4000/v1 ":    "http://103.0.0.1:4000",
		"http://103.0.0.1:4000/v1/":     "http://103.0.0.1:4000",
		"https://wa.example.com/api/V1": "https://wa.example.com/api",
		"https://wa.example.com/v1/v1":  "https://wa.example.com",
	} {
		if got := BaseURL(in); got != want {
			t.Errorf("BaseURL(%q) = %q, want %q", in, got, want)
		}
	}
	if c := New("http://host:4000/v1", "tok"); c == nil || c.BaseURL != "http://host:4000" {
		t.Errorf("New keeps one /v1: %+v", c)
	}
}

// The send answer can carry each message's id, in any of the shapes WhatsApp servers use.
func TestSendGivesMessageIDs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"911111111111": "ID-A", "912222222222": {"key": {"id": "ID-B"}},
			"913333333333": {"message_id": "ID-C"}, "914444444444": true, "915555555555": false,
			"916666666666": {"id": "ID-F", "status": "unconfirmed"}}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "tok")
	res, ids, err := c.SendTextIDs(context.Background(), []string{"911111111111", "912222222222", "913333333333", "914444444444", "915555555555", "916666666666"}, "hi")
	if err != nil {
		t.Fatal(err)
	}
	want := IDs{"911111111111": "ID-A", "912222222222": "ID-B", "913333333333": "ID-C", "916666666666": "ID-F"}
	if len(ids) != len(want) {
		t.Fatalf("ids: %v", ids)
	}
	for n, id := range want {
		if ids[n] != id {
			t.Errorf("%s: %q, want %q", n, ids[n], id)
		}
	}
	if res["911111111111"] != nil || res["914444444444"] != nil || res["916666666666"] != nil || res["915555555555"] != ErrNotOnWhatsApp {
		t.Errorf("results: %v", res)
	}
}

// The newer WhatsApp server (rpsoftech/GolangServers) keeps /v1 answering true or false and answers
// the message id, or false, on /v2.
func TestVersionPicksTheSendPath(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if strings.HasPrefix(r.URL.Path, "/v2/") {
			w.Write([]byte(`{"911111111111": "3EB0C767D26A1D2F8E8A", "912222222222": false}`))
			return
		}
		w.Write([]byte(`{"911111111111": true, "912222222222": false}`))
	}))
	defer srv.Close()
	ctx := context.Background()
	to := []string{"911111111111", "912222222222"}

	v1 := New(srv.URL+"/v1/", "tok")
	if _, ids, err := v1.SendTextIDs(ctx, to, "hi"); err != nil || len(ids) != 0 {
		t.Fatalf("v1: %v %v", ids, err)
	}
	v2 := v1.WithVersion("V2")
	res, ids, err := v2.SendTextIDs(ctx, to, "hi")
	if err != nil || ids["911111111111"] != "3EB0C767D26A1D2F8E8A" || res["912222222222"] != ErrNotOnWhatsApp {
		t.Fatalf("v2: %v %v %v", res, ids, err)
	}
	if _, _, err := v2.SendDocumentIDs(ctx, to, "a.pdf", []byte("x"), ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := v2.SendMediaURLIDs(ctx, to, "https://x/p.jpg", ""); err != nil {
		t.Fatal(err)
	}
	want := []string{"/v1/send_message", "/v2/send_message", "/v2/send_media_64", "/v2/send_media_url"}
	if strings.Join(paths, " ") != strings.Join(want, " ") {
		t.Errorf("paths %v, want %v", paths, want)
	}
	if v1.WithVersion("v9").Version != "v1" || New(srv.URL+"/v2", "t").BaseURL != srv.URL {
		t.Error("an unknown version falls back to v1, and /v2 comes off the address")
	}
}

// An answer that names no message, or names a failure, is not a sent message. A receipt without an id in
// a known place (version 1's shape) still is.
func TestAnswersThatAreNotSent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"911111111111": "", "912222222222": "  ", "913333333333": null, "914444444444": {"status": "failed", "error": "no session"},
			"915555555555": {"error": "timed out"}, "916666666666": {"id": "", "status": "unconfirmed"}, "917777777777": {"ID": "abc"}, "919999999999": {}}`))
	}))
	defer srv.Close()
	nums := []string{"911111111111", "912222222222", "913333333333", "914444444444", "915555555555", "916666666666", "917777777777", "918888888888", "919999999999"}
	res, ids, err := New(srv.URL, "tok").SendTextIDs(context.Background(), nums, "hi")
	if err != nil || len(ids) != 0 {
		t.Fatalf("%v %v", ids, err)
	}
	for i, n := range nums {
		if sent := i == 5 || i == 6; (res[n] == nil) != sent {
			t.Errorf("%s: %v", n, res[n])
		}
	}
	if !strings.Contains(res["914444444444"].Error(), "no session") {
		t.Errorf("the server's reason is lost: %v", res["914444444444"])
	}
}

// A server that repeats the token in its error must not get it into the portal's message log.
func TestTokenNeverInAnError(t *testing.T) {
	for _, code := range []int{http.StatusUnauthorized, http.StatusOK} {
		for _, body := range []string{`{"message": "bad token tok-12345"}`, strings.Repeat("x", 195) + " tok-12345"} {
			if code == http.StatusOK && strings.HasPrefix(body, "{") {
				body = `["tok-12345"]`
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(code)
				w.Write([]byte(body))
			}))
			_, err := New(srv.URL, "tok-12345").SendText(context.Background(), []string{"919876543210"}, "hi")
			srv.Close()
			if err == nil || strings.Contains(err.Error(), "tok-") {
				t.Errorf("%d: %v", code, err)
			}
		}
	}
}

func TestTokenNeverInAReceiptError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"919876543210": {"error": "bad token tok-12345"}}`))
	}))
	defer srv.Close()
	res, err := New(srv.URL, "tok-12345").SendText(context.Background(), []string{"919876543210"}, "hi")
	if err != nil || res["919876543210"] == nil || res["919876543210"].Error() != "bad token ***" {
		t.Errorf("%v %v", res, err)
	}
}
