package service

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/rpsoftech/cad-portal/backend/internal/db"
)

// The WhatsApp chat's wording (Keyur, Dec 27): an ordered list of questions, each filling one detail
// reception would otherwise copy from the visiting card, and a closing line. Each exhibition can have
// its own list; an empty list uses the Settings default, then the built-in one. Only missing details
// are asked, so a returning customer often gets the welcome alone.

// ChatQuestion is one question and the detail its answer fills: name, shop or city.
type ChatQuestion struct {
	Field string `json:"field"`
	Text  string `json:"text"`
}

// ChatWording is the whole chat: the questions in the order they are asked, then the closing line.
type ChatWording struct {
	Questions []ChatQuestion `json:"questions"`
	Done      string         `json:"done"`
}

// ChatFields are the details a question can fill.
var ChatFields = []string{"name", "shop", "city"}

var builtInChat = ChatWording{
	Questions: []ChatQuestion{
		{Field: "name", Text: "May we have your name, please?"},
		{Field: "shop", Text: "Thank you. What is the name of your shop or firm?"},
		{Field: "city", Text: "Which city is your shop in?"},
	},
	Done: "Thank you! We will keep you posted on our new designs. Reply STOP at any time to stop our messages.",
}

// checkChatWording cleans a list: each field at most once, known tags only, no empty question.
func checkChatWording(in ChatWording) (ChatWording, error) {
	out := ChatWording{Questions: []ChatQuestion{}}
	seen := map[string]bool{}
	for i, q := range in.Questions {
		f := strings.ToLower(strings.TrimSpace(q.Field))
		known := false
		for _, k := range ChatFields {
			known = known || k == f
		}
		if !known {
			return ChatWording{}, invalid("question %d: the answer can fill the name, shop or city", i+1)
		}
		if seen[f] {
			return ChatWording{}, invalid("question %d: the %s is asked twice", i+1, f)
		}
		seen[f] = true
		t, err := checkTemplate("chat question", q.Text, 1000, false)
		if err != nil {
			return ChatWording{}, err
		}
		if t == "" {
			return ChatWording{}, invalid("question %d has no wording", i+1)
		}
		out.Questions = append(out.Questions, ChatQuestion{Field: f, Text: t})
	}
	var err error
	if out.Done, err = checkTemplate("chat's closing line", in.Done, 1000, false); err != nil {
		return ChatWording{}, err
	}
	return out, nil
}

func parseChatQuestions(raw []byte) []ChatQuestion {
	var qs []ChatQuestion
	if len(raw) == 0 || json.Unmarshal(raw, &qs) != nil {
		return nil
	}
	return qs
}

func encodeChatQuestions(qs []ChatQuestion) []byte {
	if qs == nil {
		qs = []ChatQuestion{}
	}
	b, _ := json.Marshal(qs)
	return b
}

// exhibitionChat is an exhibition's own wording, as saved (empty parts use the defaults).
func exhibitionChat(e db.Exhibition) ChatWording {
	qs := parseChatQuestions(e.ChatQuestions)
	if qs == nil {
		qs = []ChatQuestion{}
	}
	return ChatWording{Questions: qs, Done: e.ChatDoneTemplate}
}

// effectiveChat is the wording that applies at an exhibition.
func (s *Service) effectiveChat(ctx context.Context, e db.Exhibition) ChatWording {
	st, _ := s.loadSettings(ctx)
	out := builtInChat
	if len(st.chat.Questions) > 0 {
		out.Questions = st.chat.Questions
	}
	if st.chat.Done != "" {
		out.Done = st.chat.Done
	}
	if own := exhibitionChat(e); len(own.Questions) > 0 {
		out.Questions = own.Questions
	}
	if e.ChatDoneTemplate != "" {
		out.Done = e.ChatDoneTemplate
	}
	return out
}

// chatOpen says whether the exhibition's chat answers today: switched on, and from the first day to
// the last plus its extra days.
func (s *Service) chatOpen(e db.Exhibition, now time.Time) bool {
	if !e.ChatOn || !e.StartsOn.Valid || !e.EndsOn.Valid {
		return false
	}
	today := s.ExhibitionDay(now)
	return today >= e.StartsOn.Time.Format(dateLayout) && today <= e.EndsOn.Time.AddDate(0, 0, int(e.ChatExtraDays)).Format(dateLayout)
}
