package chatbot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	maxAPIBody  = 512 << 10 // the most of an API answer read
	maxAPISteps = 10        // API steps one message may ask; a loop past that takes the error way
)

func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// publicOnly is the client API steps use: it follows no redirects and checks the address it is about to
// connect to, after the name is looked up, so no name can lead it to this machine or the private network.
var publicOnly = &http.Client{
	CheckRedirect: noRedirect,
	Transport: &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 10 * time.Second, Control: refusePrivate}).DialContext,
		ForceAttemptHTTP2:   true,
		TLSHandshakeTimeout: 10 * time.Second,
		MaxIdleConns:        10,
		IdleConnTimeout:     time.Minute,
	},
}

func refusePrivate(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil || !public(ap.Addr()) {
		return errors.New("not a public address")
	}
	return nil
}

// Ranges beside the private, loopback, link-local and multicast ones that are not the public internet:
// this network, carrier NAT, protocol assignments, benchmarks, reserved, and IPv6 forms that hold an IPv4 address.
var notPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("64:ff9b:1::/48"), netip.MustParsePrefix("2002::/16"),
}

func public(ip netip.Addr) bool {
	ip = ip.Unmap().WithZone("")
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, p := range notPublic {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

// publicURL says whether a picture's address may go to the WhatsApp server, which fetches it: a web address on
// a full public name or public IP. That server looks the name up itself, so what a name leads to is not known here.
func publicURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if ip, err := netip.ParseAddr(host); err == nil {
		return public(ip)
	}
	// One word, or a last part that starts with a digit (127.1, 0x7f.0x1), is a local name or an IP in disguise.
	dot := strings.LastIndexByte(host, '.')
	if dot < 1 || dot == len(host)-1 || host[dot+1] >= '0' && host[dot+1] <= '9' {
		return false
	}
	switch host[dot+1:] {
	case "localhost", "local", "internal", "lan", "home", "corp", "intranet":
		return false
	}
	return true
}

// apiRequest is an API step's call with everything filled in, so it can be made without the database.
type apiRequest struct {
	method, url, body, header, secret string
	timeout                           time.Duration
}

type apiAnswer struct {
	req apiRequest
	doc any
	err error
}

// apiCalls holds the answers a message's API steps got so far, in the order they were asked.
type apiCalls struct {
	done []apiAnswer
	next int
}

// needAPI stops a transaction at an API step that is not asked yet.
type needAPI struct {
	at  int
	req apiRequest
}

func (*needAPI) Error() string { return "an API step is to be asked" }

// txAPI runs fn in a transaction that is never open while an outside server is asked: at an API step
// everything is taken back, the server is asked, and fn runs again from the start with the answer. fn
// must change nothing outside its transaction. When the chat changed meanwhile, such as staff taking it
// over, fn sees that, and the answer is left unused. When something else saved the same new record at the
// same moment (staff typing in the visitor who is writing), fn runs once more and finds it.
func (e *Engine) txAPI(ctx context.Context, fn func(pgx.Tx, *apiCalls) error) error {
	calls := &apiCalls{}
	again := true
	for range 2 * maxSteps {
		calls.next = 0
		err := e.tx(ctx, func(tx pgx.Tx) error { return fn(tx, calls) })
		var ask *needAPI
		if !errors.As(err, &ask) {
			var pg *pgconn.PgError
			if again && errors.As(err, &pg) && pg.Code == "23505" { // unique_violation
				again = false
				continue
			}
			return err
		}
		doc, err := e.askAPI(ctx, ask.req)
		if ctx.Err() != nil {
			return ctx.Err() // the caller is gone, which says nothing about the server asked
		}
		calls.done = append(calls.done[:ask.at], apiAnswer{ask.req, doc, err})
	}
	return errors.New("the chat kept changing while its API steps were asked")
}

// callAPI is an API step inside the transaction: the address on the allowed list, its secret added, and
// the mapped values out of the JSON answer, or needAPI when that answer is still to be fetched. Fetch
// only: the step's answer is never saved anywhere but the conversation's variables.
func (r *run) callAPI(a API) (map[string]any, error) {
	st, err := loadSettings(r.ctx, r.tx)
	if err != nil {
		return nil, err
	}
	if r.calls.next >= maxAPISteps {
		return nil, fmt.Errorf("more than %d API steps for one message", maxAPISteps)
	}
	addr, err := fillURL(a.URL, r.value)
	if err != nil {
		return nil, err
	}
	u, err := allowedURL(addr, st.hosts)
	if err != nil {
		return nil, err
	}
	req := apiRequest{method: a.Method, url: u.String(), timeout: time.Duration(a.TimeoutSeconds) * time.Second}
	if req.timeout <= 0 {
		req.timeout = 5 * time.Second
	}
	if a.Method == "POST" {
		req.body = fillTagsEscaped(a.Body, r.value, jsonEscape)
		if req.body != "" && !json.Valid([]byte(req.body)) {
			return nil, errors.New("the API body is not valid JSON once its tags are filled")
		}
	}
	if a.Secret != "" {
		req.header = a.Header
		if req.secret, err = r.e.apiSecret(r.ctx, r.tx, a.Secret); err != nil {
			return nil, err
		}
	}
	c := r.calls
	at := c.next
	if at >= len(c.done) || c.done[at].req != req {
		return nil, &needAPI{at, req}
	}
	c.next++
	if c.done[at].err != nil {
		return nil, c.done[at].err
	}
	out := make(map[string]any, len(a.Map))
	for _, m := range a.Map {
		out[m.Var] = pick(c.done[at].doc, m.Path)
	}
	return out, nil
}

// askAPI makes an API step's call and reads its JSON answer, within the step's time limit.
func (e *Engine) askAPI(ctx context.Context, a apiRequest) (any, error) {
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	var body io.Reader
	if a.method == "POST" {
		body = strings.NewReader(a.body)
	}
	req, err := http.NewRequestWithContext(ctx, a.method, a.url, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if a.header != "" {
		req.Header.Set(a.header, a.secret)
	}
	host := req.URL.Host
	client := e.HTTP
	if client == nil {
		client = publicOnly
	}
	// Only a few at once, to go easy on the servers asked; the wait counts in the time limit.
	select {
	case e.slots() <- struct{}{}:
		defer func() { <-e.slots() }()
	case <-ctx.Done():
		return nil, fmt.Errorf("%s was not asked: too many API steps at once", host)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s did not answer: %v", host, cleanErr(err))
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxAPIBody+1))
	if err != nil {
		return nil, err
	}
	if len(payload) > maxAPIBody {
		return nil, fmt.Errorf("%s answered more than %d KB", host, maxAPIBody>>10)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("%s answered %d", host, resp.StatusCode)
	}
	var doc any
	if len(bytes.TrimSpace(payload)) > 0 {
		if err := json.Unmarshal(payload, &doc); err != nil {
			return nil, fmt.Errorf("%s did not answer JSON", host)
		}
	}
	return doc, nil
}

// cleanErr keeps the address's query (it may hold a tag's value) out of an error.
func cleanErr(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// fillURL puts values into an API step's address: a space in the path is %20, in the query +. A value that
// would lead the path elsewhere (..) is refused.
func fillURL(s string, val func(string) string) (string, error) {
	path, rest := s, ""
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		path, rest = s[:i], s[i:]
	}
	path = fillTagsEscaped(path, val, url.PathEscape)
	for _, part := range strings.Split(path, "/") {
		if part == "." || part == ".." {
			return "", errors.New("the address has . or .. as a part of its path")
		}
	}
	return path + fillTagsEscaped(rest, val, url.QueryEscape), nil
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
