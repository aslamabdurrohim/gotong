package telegram

import (
	"context"
	"log"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/service"
)

func approvalNote(d service.ApprovalDone) string {
	switch {
	case d.Reason == "timeout":
		return "No answer in time: not run."
	case d.Reason == "cancelled":
		return "Stopped."
	case d.Allowed:
		return "Allowed in Gotong."
	}
	return "Denied in Gotong."
}

func (b *Bridge) approvalAsked(ctx context.Context, r service.ApprovalRequest) {
	bt, l, ok := b.botFor(r.Agent)
	if !ok {
		return
	}
	text, buttons := approvalCard(r, b.where(r.ChannelID))
	m, err := b.sendWithRetry(ctx, bt, Send{ChatID: l.ChatID, Text: text, Keyboard: &Keyboard{Rows: [][]Button{buttons}}})
	if err != nil {
		log.Printf("telegram: @%s: %v", r.Agent, err)
		return
	}
	b.mu.Lock()
	b.approvals[r.ID] = sentApproval{handle: r.Agent, chatID: l.ChatID, msgID: m.MessageID, text: text}
	b.mu.Unlock()
}

// approvalArgsMax is how much of a tool's input an approval card shows.
const approvalArgsMax = 600

// approvalDetailMax is how much of an approval's detail a card shows
// (Telegram messages hold 4096 characters).
const approvalDetailMax = 3000

// approvalCard is the text and buttons of an approval card. When the input
// is too long to show in full, the card has no Allow button: you can't
// approve what you can't see, so you review it in the app (or Deny here).
func approvalCard(r service.ApprovalRequest, where string) (string, []Button) {
	args := r.Args
	cut := len(args) > approvalArgsMax
	if cut {
		args = strings.ToValidUTF8(args[:approvalArgsMax], "") + "…"
	}
	text := "<b>@" + escape(r.Agent) + " wants to use " + escape(toolLabel(r.Tool)) + escape(where) + "</b>"
	if r.Detail != "" {
		// The server's words for the change (a repair, the skills to
		// install) say more than the raw input.
		detail := r.Detail
		cut = len(detail) > approvalDetailMax
		if cut {
			detail = strings.ToValidUTF8(detail[:approvalDetailMax], "") + "…"
		}
		text += "\n" + escape(detail)
	} else if strings.TrimSpace(args) != "" && args != "{}" {
		text += "\n<pre>" + escape(args) + "</pre>"
	}
	deny := Button{Text: "Deny", Data: "ap:" + r.ID + ":0"}
	if cut {
		text += "\nThe input is too long to show here. Open Gotong to see all of it and allow it there."
		return text, []Button{deny}
	}
	return text, []Button{{Text: "Allow", Data: "ap:" + r.ID + ":1"}, deny}
}

// toolLabel: "builtin__web_search" → "web search", "github__create_issue"
// → "create issue (github)".
func toolLabel(name string) string {
	server, tool, ok := strings.Cut(name, "__")
	if !ok {
		return strings.ReplaceAll(name, "_", " ")
	}
	tool = strings.ReplaceAll(tool, "_", " ")
	if server == "builtin" {
		return tool
	}
	return tool + " (" + server + ")"
}
