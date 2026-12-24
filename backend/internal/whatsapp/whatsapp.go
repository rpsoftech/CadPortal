// Package whatsapp sends messages through the owner's WhatsApp HTTP API 2 server
// (github.com/rpsoftech/whatsapp-http-api-2): POST <base>/v1/send_message and /v1/send_media_64,
// authorised by the X-Api-Token header, with numbers as digits including the country code.
//
// That server drives a WhatsApp Web session (whatsmeow). It answers 200 with a map from number to
// a result; a number that is not on WhatsApp, or a send that failed, maps to false.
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
	BaseURL string // https://wa.example.com (without /v1)
	Token   string
	HTTP    *http.Client
}

// New returns a client, or nil when the base URL or token is empty (sending switched off).
func New(baseURL, token string) *Client {
	baseURL, token = strings.TrimRight(strings.TrimSpace(baseURL), "/"), strings.TrimSpace(token)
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

// SendText sends one text message to one number.
func (c *Client) SendText(ctx context.Context, to, msg string) error {
	return c.post(ctx, "/v1/send_message", to, textBody{To: []string{to}, Msg: msg})
}

// SendDocument sends a file (the order slip PDF) with a caption to one number.
func (c *Client) SendDocument(ctx context.Context, to, fileName string, data []byte, caption string) error {
	return c.post(ctx, "/v1/send_media_64", to, mediaBody{
		To: []string{to}, Msg: caption, FileName: fileName, Base64: base64.StdEncoding.EncodeToString(data),
	})
}

func (c *Client) post(ctx context.Context, path, to string, body any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Api-Token", c.Token)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("WhatsApp server unreachable: %w", scrub(err, c.Token))
	}
	defer resp.Body.Close()
	payload, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("WhatsApp server answered %d: %s", resp.StatusCode, serverMessage(payload))
	}
	var results map[string]any
	if err := json.Unmarshal(payload, &results); err != nil {
		return fmt.Errorf("WhatsApp server answered something unreadable")
	}
	if ok, found := results["success"].(bool); found && len(results) == 1 { // a headless (fire and forget) answer
		if ok {
			return nil
		}
		return ErrNotOnWhatsApp
	}
	switch v := results[to].(type) {
	case nil:
		return fmt.Errorf("WhatsApp server gave no result for %s", to)
	case bool:
		if !v {
			return ErrNotOnWhatsApp
		}
	}
	return nil // a send receipt object, or true
}

// serverMessage picks the server's own error message out of its JSON, or a short piece of the body.
func serverMessage(b []byte) string {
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
