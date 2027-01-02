package chatbot

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Webhooks answers the WhatsApp server's three calls, each checked with the X-Webhook-Secret header:
// POST incoming (a message to the stall number), outgoing (one it sent) and status (sent, delivered, read
// of a message the module sent). Mount it without a login, such as under /api/v1/public/whatsapp/.
func (e *Engine) Webhooks() http.Handler {
	e.hooksOnce.Do(func() { e.hooks = e.webhooks() })
	return e.hooks
}

func (e *Engine) webhooks() http.Handler {
	mux := http.NewServeMux()
	limit := &failLimiter{tokens: map[string]*bucket{}}
	guard := func(h func(w http.ResponseWriter, r *http.Request)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			switch err := e.CheckSecret(r.Context(), r.Header.Get("X-Webhook-Secret")); {
			case err == nil:
				h(w, r)
			case errors.Is(err, ErrOff):
				writeErr(w, http.StatusServiceUnavailable, err)
			case errors.Is(err, ErrSecret):
				if !limit.allow(clientIP(r), time.Now()) {
					writeErr(w, http.StatusTooManyRequests, errors.New("too many wrong secrets; wait a minute"))
					return
				}
				writeErr(w, http.StatusUnauthorized, err)
			default:
				writeErr(w, http.StatusInternalServerError, errors.New("the chat bot could not check the secret"))
			}
		}
	}
	mux.HandleFunc("POST /incoming", guard(func(w http.ResponseWriter, r *http.Request) {
		var in Message
		if !readJSON(w, r, 64<<10, &in) {
			return
		}
		out, err := e.Incoming(r.Context(), in, time.Now())
		respond(w, out, err)
	}))
	mux.HandleFunc("POST /outgoing", guard(func(w http.ResponseWriter, r *http.Request) {
		var in Message
		if !readJSON(w, r, 64<<10, &in) {
			return
		}
		out, err := e.Outgoing(r.Context(), in, time.Now())
		respond(w, out, err)
	}))
	mux.HandleFunc("POST /status", guard(func(w http.ResponseWriter, r *http.Request) {
		var in Status
		if !readJSON(w, r, 16<<10, &in) {
			return
		}
		out, err := e.Status(r.Context(), in, time.Now())
		respond(w, out, err)
	}))
	return mux
}

// Admin answers the screens that build and run flows. Mount it behind the host's admin login.
//
//	GET    catalog                      what the host offers flows
//	GET    settings, PUT settings       the webhook secret, the auto-reply, the allowed API hosts
//	PUT    secrets/{name}               {"value": "..."}; an empty value removes it
//	GET    flows, POST flows            list, make
//	GET    flows/{id}, PUT, DELETE      one flow
//	GET    flows/{id}/conversations     the latest 100 (?status=paused: waiting for a person)
//	GET    conversations                the same over every flow
//	GET    conversations/{id}           one chat with its messages
//	GET    hidden-senders               who wrote without a phone number and waits for a person
//	GET    flows/{id}/stats             how many reached each step and went each way
//	POST   conversations/{id}/hand-back give a chat with staff back to the bot
func (e *Engine) Admin() http.Handler {
	e.adminOnce.Do(func() { e.admin = e.adminMux() })
	return e.admin
}

func (e *Engine) adminMux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /catalog", func(w http.ResponseWriter, r *http.Request) {
		var cat Catalog
		if e.Host != nil {
			cat = e.Host.Catalog()
		}
		respond(w, cat, nil)
	})
	mux.HandleFunc("GET /settings", func(w http.ResponseWriter, r *http.Request) {
		out, err := e.GetSettings(r.Context())
		respond(w, out, err)
	})
	mux.HandleFunc("PUT /settings", func(w http.ResponseWriter, r *http.Request) {
		var in SettingsInput
		if !readJSON(w, r, 64<<10, &in) {
			return
		}
		out, err := e.UpdateSettings(r.Context(), in)
		respond(w, out, err)
	})
	mux.HandleFunc("PUT /secrets/{name}", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Value string `json:"value"`
		}
		if !readJSON(w, r, 8<<10, &in) {
			return
		}
		if err := e.SetAPISecret(r.Context(), r.PathValue("name"), in.Value); err != nil {
			respond(w, nil, err)
			return
		}
		out, err := e.GetSettings(r.Context())
		respond(w, out, err)
	})
	mux.HandleFunc("GET /flows", func(w http.ResponseWriter, r *http.Request) {
		out, err := e.ListFlows(r.Context())
		respond(w, out, err)
	})
	mux.HandleFunc("POST /flows", func(w http.ResponseWriter, r *http.Request) {
		var in FlowInput
		if !readJSON(w, r, 512<<10, &in) {
			return
		}
		out, err := e.SaveFlow(r.Context(), 0, in)
		respond(w, out, err)
	})
	mux.HandleFunc("GET /flows/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		out, err := e.GetFlow(r.Context(), id)
		respond(w, out, err)
	})
	mux.HandleFunc("PUT /flows/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		var in FlowInput
		if !readJSON(w, r, 512<<10, &in) {
			return
		}
		out, err := e.SaveFlow(r.Context(), id, in)
		respond(w, out, err)
	})
	mux.HandleFunc("DELETE /flows/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		if err := e.DeleteFlow(r.Context(), id); err != nil {
			respond(w, nil, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /flows/{id}/conversations", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		out, err := e.ListConversations(r.Context(), id, r.URL.Query().Get("status"))
		respond(w, out, err)
	})
	mux.HandleFunc("GET /conversations", func(w http.ResponseWriter, r *http.Request) {
		out, err := e.ListConversations(r.Context(), 0, r.URL.Query().Get("status"))
		respond(w, out, err)
	})
	mux.HandleFunc("GET /conversations/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		out, err := e.GetConversation(r.Context(), id)
		respond(w, out, err)
	})
	mux.HandleFunc("GET /hidden-senders", func(w http.ResponseWriter, r *http.Request) {
		out, err := e.HiddenSenders(r.Context())
		respond(w, out, err)
	})
	mux.HandleFunc("GET /flows/{id}/stats", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		out, err := e.FlowStats(r.Context(), id, r.URL.Query().Get("test") == "true")
		respond(w, out, err)
	})
	mux.HandleFunc("POST /conversations/{id}/hand-back", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		if err := e.HandBack(r.Context(), id); err != nil {
			respond(w, nil, err)
			return
		}
		respond(w, map[string]bool{"ok": true}, nil)
	})
	return mux
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, errors.New("the id is a number"))
		return 0, false
	}
	return id, true
}

func readJSON(w http.ResponseWriter, r *http.Request, max int64, into any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, max)
	if err := json.NewDecoder(r.Body).Decode(into); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid JSON body"))
		return false
	}
	return true
}

func respond(w http.ResponseWriter, body any, err error) {
	switch {
	case err == nil:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(body)
	case errors.Is(err, ErrInvalid):
		writeErr(w, http.StatusBadRequest, errors.New(strings.TrimPrefix(err.Error(), "invalid: ")))
	case errors.Is(err, ErrNotFound):
		writeErr(w, http.StatusNotFound, err)
	default:
		writeErr(w, http.StatusInternalServerError, errors.New("the chat bot could not do that"))
	}
}

func writeErr(w http.ResponseWriter, status int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

// clientIP is the address the request came from. X-Real-IP is believed only from a proxy beside the
// program, on this machine or its private network.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil || !(peer.Unmap().IsLoopback() || peer.Unmap().IsPrivate()) {
		return host
	}
	if ip, err := netip.ParseAddr(strings.TrimSpace(r.Header.Get("X-Real-IP"))); err == nil {
		return ip.Unmap().String()
	}
	return host
}

const maxFailAddrs = 10000 // the most addresses the limit remembers

// failLimiter allows each address 10 wrong secrets, then one every 10 seconds.
type failLimiter struct {
	mu     sync.Mutex
	tokens map[string]*bucket
}

type bucket struct {
	n    float64
	seen time.Time
}

func (l *failLimiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.tokens[key]
	if b == nil {
		if len(l.tokens) >= maxFailAddrs {
			l.forget(now)
		}
		b = &bucket{n: 10, seen: now}
		l.tokens[key] = b
	}
	b.n += now.Sub(b.seen).Seconds() / 10
	if b.n > 10 {
		b.n = 10
	}
	b.seen = now
	if b.n < 1 {
		return false
	}
	b.n--
	return true
}

// forget makes room: every address whose tries have all come back, and when none has, the one with the
// most tries left, never the whole list.
func (l *failLimiter) forget(now time.Time) {
	most, which := -1.0, ""
	for k, b := range l.tokens {
		left := b.n + now.Sub(b.seen).Seconds()/10
		if left >= 10 {
			delete(l.tokens, k)
		} else if left > most {
			most, which = left, k
		}
	}
	if len(l.tokens) >= maxFailAddrs {
		delete(l.tokens, which)
	}
}

// StepCount is how many conversations reached a step and which ways they went from it.
type StepCount struct {
	NodeID   string         `json:"node_id"`
	Reached  int            `json:"reached"`
	Branches map[string]int `json:"branches"`
}

// FlowStats counts, for each step, the conversations that reached it and the ways they went: where
// people drop off (Keyur, Dec 27). One that was asked and answered went two ways but reached the step
// once. Test conversations are counted only when asked.
func (e *Engine) FlowStats(ctx context.Context, flowID int64, test bool) ([]StepCount, error) {
	rows, err := e.pool().Query(ctx, `SELECT node_id, COALESCE(branch, ''), grouping(branch) = 1, count(DISTINCT conversation_id)
		FROM chatbot_steps WHERE flow_id = $1 AND test = $2
		GROUP BY GROUPING SETS ((node_id), (node_id, branch)) ORDER BY 1, 3 DESC, 2`, flowID, test)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StepCount{}
	for rows.Next() {
		var node, branch string
		var whole bool
		var n int
		if err := rows.Scan(&node, &branch, &whole, &n); err != nil {
			return nil, err
		}
		if whole { // the step's own row comes before its ways out
			out = append(out, StepCount{NodeID: node, Reached: n, Branches: map[string]int{}})
			continue
		}
		if branch == "" {
			branch = "stopped here"
		}
		out[len(out)-1].Branches[branch] += n
	}
	return out, rows.Err()
}
