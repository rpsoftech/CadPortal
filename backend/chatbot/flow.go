// Package chatbot is a WhatsApp chat bot that runs flows built from nodes and edges: messages,
// questions that save their answers, conditions, checks the host program answers, and actions the host
// carries out. It keeps its own tables (see migrations) and reaches the host only through the Host
// interface, so it can be added to another program the same way.
package chatbot

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Node types.
const (
	NodeMessage   = "message"   // sends its text, then goes on
	NodeQuestion  = "question"  // sends its text and waits for the answer
	NodeCondition = "condition" // goes on by the first rule that holds
	NodeCheck     = "check"     // asks the host a named check; goes on by its answer
	NodeAction    = "action"    // asks the host to do something named; goes on by its answer
	NodeAPI       = "api"       // fetches data from an allowed web address into variables; goes on by ok or error
	NodeMedia     = "media"     // sends the pictures in a list variable
	NodeSet       = "set"       // sets a variable, or adds a number to it (a page counter, say)
	NodeHandoff   = "handoff"   // pauses the bot for this chat and tells staff; staff hand it back
	NodeEnd       = "end"       // the conversation ends
)

// Edge conditions: the default edge has When "". A question also has invalid (wrong answer after its
// tries) and timeout (no answer within its limit); a condition has its rules' ids; a check or an
// action has the host's answers, such as yes or no.
const (
	WhenNext    = ""
	WhenInvalid = "invalid"
	WhenTimeout = "timeout"
)

// Graph is a flow's nodes and the edges between them. X and Y on a node are for the visual editor.
// Start is where a new chat begins when the flow's trigger matches; Entries are further ways in, each
// with its own match and first node.
type Graph struct {
	Start    string       `json:"start"`
	Entries  []Entry      `json:"entries,omitempty"`
	Nodes    []Node       `json:"nodes"`
	Edges    []Edge       `json:"edges"`
	Settings FlowSettings `json:"settings"`
}

// FlowSettings are a flow's whole-chat rules (Keyur, Dec 27).
//
// Handoff: a message matching HandoffPattern (such as "talk to a person") pauses the bot and tells staff,
// as a handoff step does; HandoffText goes to the person. While paused the bot stays quiet until staff
// hand the chat back.
//
// Idle: when a question has had no answer for IdleSeconds, IdleNudge goes once; after IdleSeconds more,
// the chat ends (with IdleEndText, if set). Zero turns it off.
//
// TestNumbers: while the flow is off, these numbers (digits with the country code) can still run it, to
// try it before it goes live.
type FlowSettings struct {
	TestNumbers    []string `json:"test_numbers,omitempty"`
	HandoffPattern string   `json:"handoff_pattern,omitempty"`
	HandoffText    string   `json:"handoff_text,omitempty"`
	IdleSeconds    int      `json:"idle_seconds,omitempty"`
	IdleNudge      string   `json:"idle_nudge,omitempty"`
	IdleEndText    string   `json:"idle_end_text,omitempty"`
}

// Entry is a way into a flow. Match is code (the message holds Value as a word, any capitals), regex
// (the message matches Value) or any (every message; only for a flow without dates and code, kept for
// last). With Restart, a person already in this flow starts again at Node; without it, their message
// answers the question they were asked (a continuing chat).
type Entry struct {
	ID      string `json:"id"`
	Match   string `json:"match"`
	Value   string `json:"value,omitempty"`
	Node    string `json:"node"`
	Restart bool   `json:"restart,omitempty"`
}

// Node is one step. Text may hold {answer.<var>}, {contact.<field>} and the host's own tags.
type Node struct {
	ID   string  `json:"id"`
	Type string  `json:"type"`
	Name string  `json:"name,omitempty"` // a label for the editor
	X    float64 `json:"x,omitempty"`
	Y    float64 `json:"y,omitempty"`

	Text string `json:"text,omitempty"` // message and question

	// Question: the answer is kept as answer.<Var> (Var defaults to the node id) and, with SaveTo, saved
	// into that host field. SkipIfKnown skips the question when the host already has the field.
	Var         string    `json:"var,omitempty"`
	SaveTo      string    `json:"save_to,omitempty"`
	SkipIfKnown bool      `json:"skip_if_known,omitempty"`
	Validate    *Validate `json:"validate,omitempty"`
	FollowUp    *FollowUp `json:"follow_up,omitempty"`
	// TimeoutSeconds, when set, takes the timeout edge if nothing is answered in time.
	TimeoutSeconds int `json:"timeout_seconds,omitempty"`

	Rules []Rule `json:"rules,omitempty"` // condition

	// Check and action: the host's name for it and what to pass.
	Call string            `json:"call,omitempty"`
	Args map[string]string `json:"args,omitempty"`

	API *API `json:"api,omitempty"` // api

	Media *Media `json:"media,omitempty"` // media

	// Question: a menu of choices; each takes the edge named by its id. With Buttons, the choices go as
	// WhatsApp buttons where the host can send them, else as numbered lines.
	Options []Option `json:"options,omitempty"`
	Buttons bool     `json:"buttons,omitempty"`

	// Set: var.<SetVar> becomes Value (tags allowed), or with Add, the number Value is added to it.
	SetVar string `json:"set_var,omitempty"`
	Value  string `json:"value,omitempty"`
	Add    bool   `json:"add,omitempty"`
}

// Media sends the pictures in a list variable (Keyur, Dec 27): List is var.<name>, filled by an API
// step whose path collects a field from each item of an array, such as data.items[*].url. How many come
// is the API's business; Max, when set, sends only the first ones. Caption goes with the first picture.
// An empty list takes the empty edge.
type Media struct {
	List    string `json:"list"`
	Caption string `json:"caption,omitempty"`
	Max     int    `json:"max,omitempty"`
}

// Option is one choice of a question's menu (Keyur's WhatsApp server has no buttons, so the menu goes as
// numbered lines). A reply of its number, its label, or a match of Match (a regular expression) takes
// the edge named by its ID.
type Option struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Match string `json:"match,omitempty"`
}

// API fetches data for the conversation (Keyur, Dec 27: fetch only, such as checking a customer). URL
// and Body may hold tags. The host must be on the module's allowed list; Secret names a stored secret
// sent as the Header (its value is never shown). Each Map entry copies a value from the JSON answer,
// found by a dotted path such as data.customer.name, items.0.id or data.items[*].url (one field of
// every item, as a list), into var.<Var> for later steps. An empty path keeps the whole answer, such as
// a plain list of picture addresses.
type API struct {
	Method         string   `json:"method"` // GET or POST
	URL            string   `json:"url"`
	Body           string   `json:"body,omitempty"` // POST: JSON with tags
	Header         string   `json:"header,omitempty"`
	Secret         string   `json:"secret,omitempty"`
	TimeoutSeconds int      `json:"timeout_seconds,omitempty"` // 1 to 10, default 5
	Map            []APIMap `json:"map,omitempty"`
}

// APIMap copies one value from an API answer into a variable.
type APIMap struct {
	Var  string `json:"var"`
	Path string `json:"path"`
}

// Validate is a question's check on the answer: it must match Pattern (a regular expression). A wrong
// answer gets Error and the question again, up to Tries times (default 2), then the invalid edge.
type Validate struct {
	Pattern string `json:"pattern"`
	Error   string `json:"error,omitempty"`
	Tries   int    `json:"tries,omitempty"`
}

// FollowUp is sent once per conversation when the question was read (or delivered, or sent) and is
// still not answered after WaitSeconds.
type FollowUp struct {
	After       string `json:"after"` // read, delivered or sent
	WaitSeconds int    `json:"wait_seconds"`
	Text        string `json:"text"`
}

// Rule is one test of a condition node. Var is answer.<var>, var.<name> (from an API step),
// contact.<field>, or text (the last message). Ops: equals, not_equals, contains, regex, empty, not_empty (equals and contains ignore
// capitals and spaces at the ends).
type Rule struct {
	ID    string `json:"id"`
	Var   string `json:"var"`
	Op    string `json:"op"`
	Value string `json:"value,omitempty"`
}

// Edge goes from one node to another when its condition is met.
type Edge struct {
	From string `json:"from"`
	To   string `json:"to"`
	When string `json:"when,omitempty"`
}

const (
	maxNodes      = 200
	maxText       = 1000
	maxPattern    = 300
	maxWait       = 7 * 24 * 60 * 60
	minFollowWait = 60
)

var (
	idRE   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)
	codeRE = regexp.MustCompile(`^[A-Za-z0-9_-]{0,40}$`)
)

// ErrInvalid wraps every error about a flow or a request that the caller can fix.
var ErrInvalid = errors.New("invalid")

func invalidf(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

// Catalog is what the host offers a flow: the fields an answer can be saved into, and its checks and
// actions with their possible answers. The editor shows it; Check uses it.
type Catalog struct {
	Fields  []Field `json:"fields"`
	Checks  []Call  `json:"checks"`
	Actions []Call  `json:"actions"`
}

// Field is a host field an answer can fill.
type Field struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// Call is a host check or action: its key, label and the answers it can give (the edges it can take).
type Call struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Outcomes []string `json:"outcomes,omitempty"`
	Args     []string `json:"args,omitempty"`
}

func (c Catalog) field(k string) bool {
	for _, f := range c.Fields {
		if f.Key == k {
			return true
		}
	}
	return false
}

func findCall(list []Call, k string) (Call, bool) {
	for _, c := range list {
		if c.Key == k {
			return c, true
		}
	}
	return Call{}, false
}

// Node finds a node by id.
func (g Graph) Node(id string) (Node, bool) {
	for _, n := range g.Nodes {
		if n.ID == id {
			return n, true
		}
	}
	return Node{}, false
}

// next is the node an edge from id takes for when, falling back to the default edge.
func (g Graph) next(id, when string) string {
	fallback := ""
	for _, e := range g.Edges {
		if e.From != id {
			continue
		}
		if e.When == when {
			return e.To
		}
		if e.When == WhenNext && fallback == "" {
			fallback = e.To
		}
	}
	return fallback
}

// Check reports the first problem with a flow's graph, against what the host offers; checkText checks
// the host's tags in a text. Every node must be reachable from the start, so nothing is left dangling.
func (g Graph) Check(cat Catalog, checkText func(string) error) error {
	if len(g.Nodes) == 0 {
		return invalidf("the flow has no steps")
	}
	if len(g.Nodes) > maxNodes {
		return invalidf("a flow has at most %d steps", maxNodes)
	}
	ids := map[string]bool{}
	vars := map[string]bool{}
	for i, n := range g.Nodes {
		where := fmt.Sprintf("step %d (%s)", i+1, n.ID)
		if !idRE.MatchString(n.ID) {
			return invalidf("step %d: an id is 1 to 40 letters, digits, - or _", i+1)
		}
		if ids[n.ID] {
			return invalidf("%s: the id is used twice", where)
		}
		ids[n.ID] = true
		if utf8.RuneCountInString(n.Text) > maxText {
			return invalidf("%s: the text is at most %d characters", where, maxText)
		}
		switch n.Type {
		case NodeMessage, NodeQuestion:
			if strings.TrimSpace(n.Text) == "" {
				return invalidf("%s has no text", where)
			}
			if checkText != nil {
				if err := checkText(stripOwnTags(n.Text)); err != nil {
					return invalidf("%s: %v", where, err)
				}
			}
		case NodeCondition:
			if len(n.Rules) == 0 {
				return invalidf("%s: a condition needs at least one rule", where)
			}
			for _, r := range n.Rules {
				if err := r.check(); err != nil {
					return invalidf("%s: %v", where, err)
				}
			}
		case NodeCheck:
			if _, ok := findCall(cat.Checks, n.Call); !ok {
				return invalidf("%s: %q is not a check this program offers", where, n.Call)
			}
		case NodeAction:
			if _, ok := findCall(cat.Actions, n.Call); !ok {
				return invalidf("%s: %q is not an action this program offers", where, n.Call)
			}
		case NodeAPI:
			if err := n.API.check(checkText); err != nil {
				return invalidf("%s: %v", where, err)
			}
		case NodeMedia:
			if err := n.Media.check(checkText); err != nil {
				return invalidf("%s: %v", where, err)
			}
		case NodeSet:
			if !idRE.MatchString(n.SetVar) {
				return invalidf("%s: the variable's name is 1 to 40 letters, digits, - or _", where)
			}
			if utf8.RuneCountInString(n.Value) > maxText {
				return invalidf("%s: the value is at most %d characters", where, maxText)
			}
			if n.Add {
				if _, ok := finite(n.Value); !ok {
					return invalidf("%s: adding needs a number, such as 1", where)
				}
			}
		case NodeHandoff:
			if checkText != nil && n.Text != "" {
				if err := checkText(stripOwnTags(n.Text)); err != nil {
					return invalidf("%s: %v", where, err)
				}
			}
		case NodeEnd:
		default:
			return invalidf("%s: unknown kind of step %q", where, n.Type)
		}
		if n.Type == NodeQuestion {
			v := n.varName()
			if !idRE.MatchString(v) { // no tag or rule could read it
				return invalidf("%s: the answer's name is 1 to 40 letters, digits, - or _", where)
			}
			if vars[v] {
				return invalidf("%s: two questions keep their answer as %q", where, v)
			}
			vars[v] = true
			if n.SaveTo != "" && !cat.field(n.SaveTo) {
				return invalidf("%s: %q is not a field this program offers", where, n.SaveTo)
			}
			if n.SkipIfKnown && n.SaveTo == "" {
				return invalidf("%s: skip if known needs a field to save into", where)
			}
			if n.Validate != nil {
				if n.Validate.Pattern == "" || len(n.Validate.Pattern) > maxPattern {
					return invalidf("%s: the answer pattern is 1 to %d characters", where, maxPattern)
				}
				if _, err := regexp.Compile(n.Validate.Pattern); err != nil {
					return invalidf("%s: the answer pattern is not a valid regular expression", where)
				}
				if n.Validate.Tries < 0 || n.Validate.Tries > 5 {
					return invalidf("%s: an answer can be tried 1 to 5 times", where)
				}
			}
			if f := n.FollowUp; f != nil {
				if f.After != "read" && f.After != "delivered" && f.After != "sent" {
					return invalidf("%s: the follow-up goes after the question is read, delivered or sent", where)
				}
				if f.WaitSeconds < minFollowWait || f.WaitSeconds > maxWait {
					return invalidf("%s: the follow-up waits 1 minute to 7 days", where)
				}
				if strings.TrimSpace(f.Text) == "" || utf8.RuneCountInString(f.Text) > maxText {
					return invalidf("%s: the follow-up needs a text of at most %d characters", where, maxText)
				}
				if checkText != nil {
					if err := checkText(stripOwnTags(f.Text)); err != nil {
						return invalidf("%s follow-up: %v", where, err)
					}
				}
			}
			if len(n.Options) > 10 {
				return invalidf("%s: a menu has at most 10 choices", where)
			}
			optIDs := map[string]bool{}
			for _, o := range n.Options {
				if !idRE.MatchString(o.ID) || optIDs[o.ID] || o.ID == WhenInvalid || o.ID == WhenTimeout {
					return invalidf("%s: each choice gets its own id of 1 to 40 letters, digits, - or _", where)
				}
				optIDs[o.ID] = true
				if strings.TrimSpace(o.Label) == "" || utf8.RuneCountInString(o.Label) > 100 {
					return invalidf("%s: choice %s needs a label of at most 100 characters", where, o.ID)
				}
				if o.Match != "" {
					if _, err := regexp.Compile(o.Match); err != nil || len(o.Match) > maxPattern {
						return invalidf("%s: choice %s has a pattern that is not a valid regular expression", where, o.ID)
					}
				}
			}
			if n.TimeoutSeconds != 0 && (n.TimeoutSeconds < minFollowWait || n.TimeoutSeconds > maxWait) {
				return invalidf("%s: the time limit is 1 minute to 7 days", where)
			}
		}
	}
	if err := g.Settings.check(checkText); err != nil {
		return err
	}
	if !ids[g.Start] {
		return invalidf("the flow's first step is not one of its steps")
	}
	entryIDs := map[string]bool{}
	for i, en := range g.Entries {
		if !idRE.MatchString(en.ID) || entryIDs[en.ID] {
			return invalidf("way in %d: give it its own id of 1 to 40 letters, digits, - or _", i+1)
		}
		entryIDs[en.ID] = true
		if !ids[en.Node] {
			return invalidf("way in %s leads to a step that does not exist", en.ID)
		}
		switch en.Match {
		case "code":
			if !codeRE.MatchString(en.Value) || en.Value == "" {
				return invalidf("way in %s: a code is 1 to 40 letters, digits, - or _", en.ID)
			}
		case "regex":
			if en.Value == "" || len(en.Value) > maxPattern {
				return invalidf("way in %s: the pattern is 1 to %d characters", en.ID, maxPattern)
			}
			if _, err := regexp.Compile(en.Value); err != nil {
				return invalidf("way in %s: the pattern is not a valid regular expression", en.ID)
			}
		case "any":
		default:
			return invalidf("way in %s: match a code, a pattern or any message", en.ID)
		}
	}
	out := map[string]map[string]bool{}
	for i, e := range g.Edges {
		if !ids[e.From] || !ids[e.To] {
			return invalidf("link %d joins a step that does not exist", i+1)
		}
		if out[e.From] == nil {
			out[e.From] = map[string]bool{}
		}
		if out[e.From][e.When] {
			return invalidf("step %s has two links for %q", e.From, whenLabel(e.When))
		}
		out[e.From][e.When] = true
		from, _ := g.Node(e.From)
		if from.Type == NodeEnd {
			return invalidf("the end step %s cannot lead anywhere", e.From)
		}
		if err := from.checkWhen(e.When, cat); err != nil {
			return err
		}
	}
	// Every step reachable from the first, so the editor never keeps a forgotten branch.
	seen := map[string]bool{g.Start: true}
	todo := []string{g.Start}
	for _, en := range g.Entries {
		if !seen[en.Node] {
			seen[en.Node] = true
			todo = append(todo, en.Node)
		}
	}
	for len(todo) > 0 {
		id := todo[0]
		todo = todo[1:]
		for _, e := range g.Edges {
			if e.From == id && !seen[e.To] {
				seen[e.To] = true
				todo = append(todo, e.To)
			}
		}
	}
	for _, n := range g.Nodes {
		if !seen[n.ID] {
			return invalidf("step %s cannot be reached from the first step", n.ID)
		}
	}
	return nil
}

func whenLabel(w string) string {
	if w == "" {
		return "next"
	}
	return w
}

func (n Node) varName() string {
	if n.Var != "" {
		return n.Var
	}
	return n.ID
}

func (n Node) checkWhen(when string, cat Catalog) error {
	if when == WhenNext {
		return nil
	}
	bad := invalidf("step %s cannot have a %q link", n.ID, when)
	switch n.Type {
	case NodeQuestion:
		if when == WhenInvalid && (n.Validate != nil || len(n.Options) > 0) || when == WhenTimeout && n.TimeoutSeconds > 0 {
			return nil
		}
		for _, o := range n.Options {
			if o.ID == when {
				return nil
			}
		}
		return bad
	case NodeCondition:
		for _, r := range n.Rules {
			if r.ID == when {
				return nil
			}
		}
		return bad
	case NodeAPI:
		if when == "ok" || when == "error" {
			return nil
		}
		return bad
	case NodeMedia:
		if when == "empty" {
			return nil
		}
		return bad
	case NodeCheck, NodeAction:
		list := cat.Checks
		if n.Type == NodeAction {
			list = cat.Actions
		}
		c, _ := findCall(list, n.Call)
		for _, o := range c.Outcomes {
			if o == when {
				return nil
			}
		}
		return bad
	}
	return bad
}

func (r Rule) check() error {
	if !idRE.MatchString(r.ID) {
		return errors.New("a rule's id is 1 to 40 letters, digits, - or _")
	}
	if r.Var != "text" && !strings.HasPrefix(r.Var, "answer.") && !strings.HasPrefix(r.Var, "contact.") && !strings.HasPrefix(r.Var, "var.") {
		return fmt.Errorf("rule %s: test text, answer.<name>, var.<name> or contact.<field>", r.ID)
	}
	switch r.Op {
	case "equals", "not_equals", "contains", "empty", "not_empty":
	case "regex":
		if r.Value == "" || len(r.Value) > maxPattern {
			return fmt.Errorf("rule %s: the pattern is 1 to %d characters", r.ID, maxPattern)
		}
		if _, err := regexp.Compile(r.Value); err != nil {
			return fmt.Errorf("rule %s: the pattern is not a valid regular expression", r.ID)
		}
	default:
		return fmt.Errorf("rule %s: unknown test %q", r.ID, r.Op)
	}
	return nil
}

// holds says whether a rule is true for the values at hand.
func (r Rule) holds(val func(string) string) bool {
	v := strings.TrimSpace(val(r.Var))
	want := strings.TrimSpace(r.Value)
	switch r.Op {
	case "equals":
		return strings.EqualFold(v, want)
	case "not_equals":
		return !strings.EqualFold(v, want)
	case "contains":
		return want != "" && strings.Contains(strings.ToLower(v), strings.ToLower(want))
	case "empty":
		return v == ""
	case "not_empty":
		return v != ""
	case "regex":
		re, err := regexp.Compile(r.Value)
		return err == nil && re.MatchString(v)
	}
	return false
}

var ownTagRE = regexp.MustCompile(`\{(answer|contact|var|item)\.[A-Za-z0-9_-]+\}`)

func stripOwnTags(s string) string { return ownTagRE.ReplaceAllString(s, "") }

// fillOwnTags puts answers and contact fields into a text; the host fills its own tags after.
func fillOwnTags(s string, val func(string) string) string {
	return ownTagRE.ReplaceAllStringFunc(s, func(tag string) string {
		return val(strings.Trim(tag, "{}"))
	})
}

func (a *API) check(checkText func(string) error) error {
	if a == nil {
		return errors.New("an API step needs its address")
	}
	if a.Method != "GET" && a.Method != "POST" {
		return errors.New("an API step uses GET or POST")
	}
	if len(a.URL) > 1000 || !strings.HasPrefix(a.URL, "https://") && !strings.HasPrefix(a.URL, "http://") {
		return errors.New("the API address starts with https:// (or http://) and is at most 1000 characters")
	}
	_, host, _ := strings.Cut(a.URL, "://")
	if i := strings.IndexAny(host, "/?#"); i >= 0 {
		host = host[:i]
	}
	if strings.Contains(host, "{") {
		return errors.New("the API address's host is fixed: tags go after it")
	}
	if a.Secret != "" && !strings.HasPrefix(a.URL, "https://") {
		return errors.New("a secret goes only to an https:// address")
	}
	if len(a.Body) > 4000 {
		return errors.New("the API body is at most 4000 characters")
	}
	if a.Method == "GET" && a.Body != "" {
		return errors.New("a GET has no body")
	}
	if a.TimeoutSeconds < 0 || a.TimeoutSeconds > 10 {
		return errors.New("an API step waits 1 to 10 seconds")
	}
	if (a.Secret == "") != (a.Header == "") {
		return errors.New("a secret needs the header it is sent in, and the other way round")
	}
	if a.Header != "" && !headerRE.MatchString(a.Header) {
		return errors.New("the header name is letters, digits and -")
	}
	switch strings.ToLower(a.Header) {
	case "host", "content-length", "content-type", "transfer-encoding", "connection":
		return fmt.Errorf("a secret cannot go in the %s header", a.Header)
	}
	if len(a.Map) > 20 {
		return errors.New("an API step keeps at most 20 values")
	}
	seen := map[string]bool{}
	for _, m := range a.Map {
		if !idRE.MatchString(m.Var) || seen[m.Var] {
			return errors.New("each value kept gets its own name of 1 to 40 letters, digits, - or _")
		}
		seen[m.Var] = true
		if len(m.Path) > 200 {
			return fmt.Errorf("value %s: the path is at most 200 characters", m.Var)
		}
	}
	return nil
}

var numberRE = regexp.MustCompile(`^[0-9]{8,15}$`)

var headerRE = regexp.MustCompile(`^[A-Za-z0-9-]{1,60}$`)

// maxMedia is the most pictures one step sends, whatever the list holds, to keep the number safe.
const maxMedia = 30

func (m *Media) check(checkText func(string) error) error {
	if m == nil || !strings.HasPrefix(m.List, "var.") || !idRE.MatchString(strings.TrimPrefix(m.List, "var.")) {
		return errors.New("a pictures step sends the list in a variable, such as var.photos")
	}
	if m.Max < 0 || m.Max > maxMedia {
		return fmt.Errorf("a pictures step sends at most %d", maxMedia)
	}
	if utf8.RuneCountInString(m.Caption) > maxText {
		return fmt.Errorf("the caption is at most %d characters", maxText)
	}
	if checkText != nil && m.Caption != "" {
		if err := checkText(stripOwnTags(m.Caption)); err != nil {
			return err
		}
	}
	return nil
}

func (m Media) max() int {
	if m.Max <= 0 || m.Max > maxMedia {
		return maxMedia
	}
	return m.Max
}

// menu is a question's text with its choices as numbered lines.
func (n Node) menu(text string) string {
	if len(n.Options) == 0 {
		return text
	}
	var b strings.Builder
	b.WriteString(text)
	for i, o := range n.Options {
		fmt.Fprintf(&b, "\n%d. %s", i+1, o.Label)
	}
	return b.String()
}

// choose finds the choice a reply picks: its number, its label, or its pattern.
func (n Node) choose(reply string) (Option, bool) {
	r := strings.TrimSpace(strings.Trim(strings.TrimSpace(reply), ".)"))
	for i, o := range n.Options {
		if r == strconv.Itoa(i+1) || strings.EqualFold(r, strings.TrimSpace(o.Label)) || r == o.ID {
			return o, true
		}
	}
	for _, o := range n.Options {
		if o.Match != "" {
			if re, err := regexp.Compile(o.Match); err == nil && re.MatchString(reply) {
				return o, true
			}
		}
	}
	return Option{}, false
}

func (fs FlowSettings) check(checkText func(string) error) error {
	if len(fs.TestNumbers) > 10 {
		return invalidf("at most 10 test numbers")
	}
	for _, n := range fs.TestNumbers {
		if !numberRE.MatchString(n) {
			return invalidf("test number %q: digits with the country code, such as 919876543210", n)
		}
	}
	if fs.HandoffPattern != "" {
		if len(fs.HandoffPattern) > maxPattern {
			return invalidf("the hand-off pattern is at most %d characters", maxPattern)
		}
		if _, err := regexp.Compile(fs.HandoffPattern); err != nil {
			return invalidf("the hand-off pattern is not a valid regular expression")
		}
	}
	if fs.IdleSeconds != 0 && (fs.IdleSeconds < minFollowWait || fs.IdleSeconds > maxWait) {
		return invalidf("the idle time is 1 minute to 7 days")
	}
	if fs.IdleSeconds != 0 && strings.TrimSpace(fs.IdleNudge) == "" {
		return invalidf("an idle time needs the nudge to send")
	}
	for _, t := range []string{fs.HandoffText, fs.IdleNudge, fs.IdleEndText} {
		if utf8.RuneCountInString(t) > maxText {
			return invalidf("a text is at most %d characters", maxText)
		}
		if checkText != nil && t != "" {
			if err := checkText(stripOwnTags(t)); err != nil {
				return invalidf("%v", err)
			}
		}
	}
	return nil
}

func (fs FlowSettings) wantsHandoff(text string) bool {
	if fs.HandoffPattern == "" {
		return false
	}
	re, err := regexp.Compile(fs.HandoffPattern)
	return err == nil && re.MatchString(text)
}
