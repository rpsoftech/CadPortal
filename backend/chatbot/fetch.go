package chatbot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const maxAPIBody = 512 << 10 // the most of an API answer read

var noRedirect = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// callAPI runs an API step: the address on the allowed list, its secret added, a short time limit, and
// the mapped values out of the JSON answer. Fetch only: the step's answer is never saved anywhere but
// the conversation's variables.
func (e *Engine) callAPI(r *run, a API) (map[string]any, error) {
	st, err := loadSettings(r.ctx, r.tx)
	if err != nil {
		return nil, err
	}
	raw := fillTagsEscaped(a.URL, r.value, url.QueryEscape)
	u, err := allowedURL(raw, st.hosts)
	if err != nil {
		return nil, err
	}
	var body io.Reader
	if a.Method == "POST" {
		b := fillTagsEscaped(a.Body, r.value, jsonEscape)
		if b != "" && !json.Valid([]byte(b)) {
			return nil, errors.New("the API body is not valid JSON once its tags are filled")
		}
		body = bytes.NewReader([]byte(b))
	}
	timeout := time.Duration(a.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, a.Method, u.String(), body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if a.Secret != "" {
		sec, err := r.e.apiSecret(r.ctx, r.tx, a.Secret)
		if err != nil {
			return nil, err
		}
		req.Header.Set(a.Header, sec)
	}
	client := r.e.HTTP
	if client == nil {
		client = noRedirect
	}
	// The call holds a database connection, so only a few run at once; the wait counts in the time limit.
	select {
	case r.e.slots() <- struct{}{}:
		defer func() { <-r.e.slots() }()
	case <-ctx.Done():
		return nil, fmt.Errorf("%s was not asked: too many API steps at once", u.Host)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s did not answer: %v", u.Host, cleanErr(err))
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxAPIBody+1))
	if err != nil {
		return nil, err
	}
	if len(payload) > maxAPIBody {
		return nil, fmt.Errorf("%s answered more than %d KB", u.Host, maxAPIBody>>10)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("%s answered %d", u.Host, resp.StatusCode)
	}
	var doc any
	if len(bytes.TrimSpace(payload)) > 0 {
		if err := json.Unmarshal(payload, &doc); err != nil {
			return nil, fmt.Errorf("%s did not answer JSON", u.Host)
		}
	}
	out := make(map[string]any, len(a.Map))
	for _, m := range a.Map {
		out[m.Var] = pick(doc, m.Path)
	}
	return out, nil
}

// cleanErr keeps the address's query (it may hold a tag's value) out of an error.
func cleanErr(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

func jsonEscape(s string) string {
	b, _ := json.Marshal(s)
	return string(b[1 : len(b)-1]) // only the quotes around it, never one the person typed
}

var anyTagRE = regexp.MustCompile(`\{(answer|contact|var)\.[A-Za-z0-9_-]+\}`)

// fillTagsEscaped puts values into an address or a JSON body, escaped for where they go, so a typed
// answer cannot change the address or break the JSON.
func fillTagsEscaped(s string, val func(string) string, esc func(string) string) string {
	return anyTagRE.ReplaceAllStringFunc(s, func(tag string) string {
		return esc(val(strings.Trim(tag, "{}")))
	})
}
