// Package whatsapp sends messages through the owner's WhatsApp server: POST <base>/<version>/send_message,
// /send_media_64 and /send_media_url, authorised by the X-Api-Token header, with numbers as digits
// including the country code.
//
// That server drives a WhatsApp Web session (whatsmeow). It answers 200 with a map from number to a
// result. Version v1 answers true or false; v2 (the newer server, rpsoftech/GolangServers) answers the
// WhatsApp message id, or false when nothing was sent. The chat bot needs v2: a message status (sent,
// delivered, read) names the message by its id.
package whatsapp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client talks to one WhatsApp HTTP API 2 server with one token (one connected number).
type Client struct {
	BaseURL string // https://wa.example.com (without /v1 or /v2)
	Token   string
	Version string // v1 or v2; empty is v1
	HTTP    *http.Client
}

// Versions are the server API versions the portal can call.
var Versions = []string{"v1", "v2"}

// CheckVersion cleans a version as typed ("V2", " v2 ") and reports whether the portal knows it.
func CheckVersion(v string) (string, bool) {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "" {
		return "v1", true
	}
	for _, known := range Versions {
		if v == known {
			return v, true
		}
	}
	return "", false
}

// WithVersion is a copy of the client that calls the given API version (v1 when it is not known).
func (c *Client) WithVersion(v string) *Client {
	out := *c
	if v, ok := CheckVersion(v); ok {
		out.Version = v
	} else {
		out.Version = "v1"
	}
	return &out
}

// path is the address of a send call for the client's API version.
func (c *Client) path(call string) string {
	v, ok := CheckVersion(c.Version)
	if !ok {
		v = "v1"
	}
	return "/" + v + "/" + call
}

// BaseURL cleans a server address: spaces, trailing slashes and a trailing /v1 or /v2 go, because the
// server's own Postman collection writes its address as http://host:port/v1 and the client adds the
// version itself.
func BaseURL(raw string) string {
	u := strings.TrimRight(strings.TrimSpace(raw), "/")
	for strings.HasSuffix(strings.ToLower(u), "/v1") || strings.HasSuffix(strings.ToLower(u), "/v2") {
		u = strings.TrimRight(u[:len(u)-3], "/")
	}
	return u
}

// New returns a client, or nil when the base URL or token is empty (sending switched off).
func New(baseURL, token string) *Client {
	baseURL, token = BaseURL(baseURL), strings.TrimSpace(token)
	if baseURL == "" || token == "" {
		return nil
	}
	return &Client{BaseURL: baseURL, Token: token, HTTP: &http.Client{Timeout: 60 * time.Second}}
}

// ErrNotOnWhatsApp is returned when the server reports the number as not sent (not on WhatsApp,
// or the send failed on the WhatsApp side).
var ErrNotOnWhatsApp = errors.New("the WhatsApp server did not send the message: the number may not be on WhatsApp")

type textBody struct {
	To  []string `json:"to"`
	Msg string   `json:"msg"`
}

type mediaBody struct {
	To       []string `json:"to"`
	Msg      string   `json:"msg"`
	FileName string   `json:"fileName"`
	Base64   string   `json:"base64"`
}

// Results says, for each number a message went to, whether it was sent: nil means sent.
type Results map[string]error

// IDs holds, for each number a message was sent to, WhatsApp's id of that message, where the server's
// answer gives one. The id lets a later status (delivered, read) be matched to the message.
type IDs map[string]string

// Digits makes one recipient the way the server wants it: the country code and number as digits
// only, with no +, spaces, dashes or leading zeros ("+91 98765-43210" becomes "919876543210").
func Digits(n string) string {
	var b strings.Builder
	for _, r := range n {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return strings.TrimLeft(b.String(), "0")
}

// recipients cleans the numbers and drops empty and repeated ones, keeping their order.
func recipients(to []string) ([]string, error) {
	out := make([]string, 0, len(to))
	seen := map[string]bool{}
	for _, n := range to {
		d := Digits(n)
		if len(d) < 8 || len(d) > 15 {
			return nil, fmt.Errorf("%q is not a phone number with its country code", n)
		}
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no number to send to")
	}
	return out, nil
}

// SendText sends one text message to every number in to, in one call to the server.
func (c *Client) SendText(ctx context.Context, to []string, msg string) (Results, error) {
	res, _, err := c.SendTextIDs(ctx, to, msg)
	return res, err
}

// SendTextIDs is SendText that also gives each sent message's id.
func (c *Client) SendTextIDs(ctx context.Context, to []string, msg string) (Results, IDs, error) {
	nums, err := recipients(to)
	if err != nil {
		return nil, nil, err
	}
	return c.post(ctx, c.path("send_message"), nums, textBody{To: nums, Msg: msg})
}

// SendDocument sends a file (the order slip PDF) with a caption to every number in to, in one call.
func (c *Client) SendDocument(ctx context.Context, to []string, fileName string, data []byte, caption string) (Results, error) {
	res, _, err := c.SendDocumentIDs(ctx, to, fileName, data, caption)
	return res, err
}

// SendDocumentIDs is SendDocument that also gives each sent message's id.
func (c *Client) SendDocumentIDs(ctx context.Context, to []string, fileName string, data []byte, caption string) (Results, IDs, error) {
	nums, err := recipients(to)
	if err != nil {
		return nil, nil, err
	}
	return c.post(ctx, c.path("send_media_64"), nums, mediaBody{
		To: nums, Msg: caption, FileName: fileName, Base64: base64.StdEncoding.EncodeToString(data),
	})
}

// SendMediaURLIDs sends one picture (or file) by its web address, with a caption, through the server's
// send_media_url, and gives the sent message's id.
func (c *Client) SendMediaURLIDs(ctx context.Context, to []string, fileURL, caption string) (Results, IDs, error) {
	nums, err := recipients(to)
	if err != nil {
		return nil, nil, err
	}
	if !strings.HasPrefix(fileURL, "https://") && !strings.HasPrefix(fileURL, "http://") {
		return nil, nil, fmt.Errorf("%q is not a web address", fileURL)
	}
	return c.post(ctx, c.path("send_media_url"), nums, urlBody{To: nums, URL: fileURL, Msg: caption})
}

type urlBody struct {
	To  []string `json:"to"`
	URL string   `json:"url"`
	Msg string   `json:"msg,omitempty"`
}

// receiptID finds a message id in one number's send receipt: a plain string, or an object with
// message_id, messageId or id, or a key object holding id (as WhatsApp Web libraries answer).
func receiptID(v any) string {
	switch r := v.(type) {
	case string:
		return strings.TrimSpace(r)
	case map[string]any:
		for _, k := range []string{"message_id", "messageId", "id"} {
			if id, ok := r[k].(string); ok && strings.TrimSpace(id) != "" {
				return strings.TrimSpace(id)
			}
		}
		if key, ok := r["key"].(map[string]any); ok {
			if id, ok := key["id"].(string); ok {
				return strings.TrimSpace(id)
			}
		}
	}
	return ""
}

// receiptError is the failure a send receipt names, or nil when it names none.
func receiptError(v any) error {
	r, ok := v.(map[string]any)
	if !ok || len(r) == 0 {
		return errors.New("the WhatsApp server's answer is not a send receipt")
	}
	why, _ := r["error"].(string)
	if why = strings.TrimSpace(why); why == "" && r["error"] != nil && r["error"] != false && r["error"] != "" {
		why = "the WhatsApp server could not send it"
	}
	if st, _ := r["status"].(string); why == "" && (strings.EqualFold(st, "failed") || strings.EqualFold(st, "error")) {
		why = "the WhatsApp server could not send it"
	}
	if why == "" {
		return nil
	}
	return errors.New(why)
}

// post sends the body and reads the server's answer: a map from number to false (not sent) or a
// receipt. An error return means nothing is known to have been sent.
func (c *Client) post(ctx context.Context, path string, nums []string, body any) (Results, IDs, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, bytes.NewReader(raw))
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Api-Token", c.Token)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("WhatsApp server at %s unreachable: %w", c.BaseURL+path, scrub(err, c.Token))
	}
	defer resp.Body.Close()
	payload, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if resp.StatusCode != http.StatusOK {
		hint := ""
		if resp.StatusCode == http.StatusNotFound && strings.Contains(string(payload), "can't find") {
			hint = " (check the server address on the Settings screen)"
		}
		return nil, nil, fmt.Errorf("WhatsApp server at %s answered %d: %s%s", c.BaseURL+path, resp.StatusCode, c.serverMessage(payload), hint)
	}
	var results map[string]any
	if err := json.Unmarshal(payload, &results); err != nil {
		return nil, nil, fmt.Errorf("WhatsApp server at %s answered something unreadable: %s", c.BaseURL+path, c.serverMessage(payload))
	}
	out := make(Results, len(nums))
	ids := IDs{}
	if ok, found := results["success"].(bool); found && len(results) == 1 { // a headless (fire and forget) answer
		for _, n := range nums {
			if !ok {
				out[n] = ErrNotOnWhatsApp
			} else {
				out[n] = nil
			}
		}
		return out, ids, nil
	}
	for _, n := range nums {
		switch v := results[n].(type) {
		case nil:
			out[n] = fmt.Errorf("WhatsApp server gave no result for %s", n)
		case bool:
			if v {
				out[n] = nil
			} else {
				out[n] = ErrNotOnWhatsApp
			}
		case string:
			if id := receiptID(v); id != "" {
				out[n], ids[n] = nil, id
			} else {
				out[n] = fmt.Errorf("WhatsApp server gave an empty answer for %s", n)
			}
		default:
			// A send receipt object. {"id": "...", "status": "unconfirmed"} (version 2, WhatsApp did not answer
			// in time) counts as sent: it may have gone out, and sending again could say it twice. So does a
			// receipt whose id is not in a known place, as version 1 may give; one that names a failure does not.
			if err := receiptError(v); err != nil {
				out[n] = scrub(err, c.Token)
				continue
			}
			out[n] = nil
			if id := receiptID(v); id != "" {
				ids[n] = id
			}
		}
	}
	return out, ids, nil
}

// serverMessage picks the server's own error message out of its JSON, or a short piece of the body,
// without the token should the server repeat it.
func (c *Client) serverMessage(b []byte) string {
	if c.Token != "" {
		b = bytes.ReplaceAll(b, []byte(c.Token), []byte("***"))
	}
	var e struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(b, &e) == nil && e.Message != "" {
		return e.Message
	}
	s := strings.TrimSpace(string(b))
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

// scrub keeps the token out of an error, should a library ever echo a header.
func scrub(err error, token string) error {
	if token == "" || !strings.Contains(err.Error(), token) {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), token, "***"))
}
