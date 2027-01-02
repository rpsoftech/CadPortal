package service

import (
	"context"
	"errors"
	"strings"

	"github.com/rpsoftech/cad-portal/backend/chatbot"
	"github.com/rpsoftech/cad-portal/backend/internal/db"
)

// ExhibitionChat is an exhibition's WhatsApp chat as its page shows it: the code its chat QR carries,
// the message the QR pre-types, and the bot flow that answers it (0 while none is made).
type ExhibitionChat struct {
	Code   string `json:"code"`
	Hello  string `json:"hello"`
	FlowID int64  `json:"flow_id"`
	On     bool   `json:"on"`
	BotOn  bool   `json:"bot_on"` // the chat bot module is set up on this server and on in Settings
}

// GetExhibitionChat answers an exhibition's chat code, first message and flow.
func (s *Service) GetExhibitionChat(ctx context.Context, id int64) (ExhibitionChat, error) {
	e, err := s.Q.GetExhibition(ctx, id)
	if err != nil {
		return ExhibitionChat{}, mapErr(err)
	}
	out := ExhibitionChat{Code: ChatCode(e.ID), Hello: ChatHello(e), BotOn: s.Bot != nil && s.ModuleOn(ctx, ModuleChatbot)}
	if s.Bot == nil {
		return out, nil
	}
	f, err := s.Bot.FlowByKey(ctx, ExhibitionFlowKey(e.ID))
	if errors.Is(err, chatbot.ErrNotFound) {
		return out, nil
	} else if err != nil {
		return ExhibitionChat{}, err
	}
	out.FlowID, out.On = f.ID, f.On
	return out, nil
}

// MakeExhibitionFlow makes an exhibition's chat flow from the standard one (welcome and card, then only
// the missing name, shop and city), switched off so it can be checked and tried on a test number first.
// One that exists is answered as it is.
func (s *Service) MakeExhibitionFlow(ctx context.Context, id int64) (ExhibitionChat, error) {
	if s.Bot == nil {
		return ExhibitionChat{}, invalid("the chat bot is not set up on this server")
	}
	if !s.ModuleOn(ctx, ModuleChatbot) { // this call is under /exhibitions, which the module's switch does not close
		return ExhibitionChat{}, invalid("the chat bot is switched off in Settings")
	}
	e, err := s.Q.GetExhibition(ctx, id)
	if err != nil {
		return ExhibitionChat{}, mapErr(err)
	}
	if _, err := s.Bot.FlowByKey(ctx, ExhibitionFlowKey(e.ID)); err == nil {
		return s.GetExhibitionChat(ctx, id)
	} else if !errors.Is(err, chatbot.ErrNotFound) {
		return ExhibitionChat{}, err
	}
	in := StandardExhibitionFlow(e)
	if _, err := s.Bot.SaveFlow(ctx, 0, in); err != nil {
		if errors.Is(err, chatbot.ErrInvalid) {
			return ExhibitionChat{}, invalid("%v", err)
		}
		return ExhibitionChat{}, err
	}
	return s.GetExhibitionChat(ctx, id)
}

// chatFlowName names an exhibition's flow, a long name shortened to what a flow's name can hold.
func chatFlowName(exhibition string) string {
	const suffix, limit = " chat", 120
	if r := []rune(exhibition); len(r)+len(suffix) > limit {
		exhibition = strings.TrimSpace(string(r[:limit-len(suffix)]))
	}
	return exhibition + suffix
}

// StandardExhibitionFlow is the chat Keyur asked for on Dec 27: count the visit with the welcome and the
// contact card, and ask only what the portal is missing, one question at a time. Everything in it can be
// changed in the flow's editor.
func StandardExhibitionFlow(e db.Exhibition) chatbot.FlowInput {
	in := chatbot.FlowInput{
		Key: ExhibitionFlowKey(e.ID), Name: chatFlowName(e.Name), TriggerCode: ChatCode(e.ID), TZ: "Asia/Kolkata",
		Graph: chatbot.Graph{
			Start: "visit",
			Nodes: []chatbot.Node{
				{ID: "visit", Type: chatbot.NodeAction, Name: "Count the visit, send the welcome", Call: "start_visit", X: 40, Y: 40},
				{ID: "missing", Type: chatbot.NodeCheck, Name: "Anything missing?", Call: "missing_details", X: 40, Y: 160},
				{ID: "name", Type: chatbot.NodeQuestion, Text: "May we have your name, please?", SaveTo: "name", SkipIfKnown: true, X: 40, Y: 280},
				{ID: "shop", Type: chatbot.NodeQuestion, Text: "Thank you. What is the name of your shop or firm?", SaveTo: "shop", SkipIfKnown: true, X: 40, Y: 400},
				{ID: "city", Type: chatbot.NodeQuestion, Text: "Which city is your shop in?", SaveTo: "city", SkipIfKnown: true, X: 40, Y: 520},
				{ID: "thanks", Type: chatbot.NodeMessage, Text: "Thank you! We will keep you posted on our new designs. Reply STOP at any time to stop our messages.", X: 40, Y: 640},
				{ID: "end", Type: chatbot.NodeEnd, X: 40, Y: 760},
			},
			Edges: []chatbot.Edge{
				{From: "visit", To: "missing"}, {From: "missing", To: "name", When: "yes"}, {From: "missing", To: "end", When: "no"},
				{From: "name", To: "shop"}, {From: "shop", To: "city"}, {From: "city", To: "thanks"}, {From: "thanks", To: "end"},
			},
			Settings: chatbot.FlowSettings{HandoffPattern: `(?i)\b(talk to (a )?(person|human)|call me)\b`,
				HandoffText: "Thank you, someone from our team will reply to you here."},
		},
	}
	if d := dateStr(e.StartsOn); d != nil {
		in.StartsOn = *d
	}
	if d := dateStr(e.EndsOn); d != nil {
		in.EndsOn = *d
	}
	return in
}

// syncChatWindow keeps an exhibition's chat flow on the exhibition's dates.
func (s *Service) syncChatWindow(ctx context.Context, e db.Exhibition) error {
	if s.Bot == nil {
		return nil
	}
	starts, ends := "", ""
	if d := dateStr(e.StartsOn); d != nil {
		starts = *d
	}
	if d := dateStr(e.EndsOn); d != nil {
		ends = *d
	}
	return s.Bot.SetWindow(ctx, ExhibitionFlowKey(e.ID), starts, ends)
}
