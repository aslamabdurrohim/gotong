package service

import (
	"fmt"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
)

// MaxContextMessages bounds how much channel history is sent to the model.
// A thread is sent whole. A token budget can replace this later.
const MaxContextMessages = 40

// BuildContext turns the shared chat into the message list one agent sees.
// The model API only knows user/assistant roles, so the agent's own past
// replies become "assistant" and everything else (you and other agents)
// becomes "user", prefixed with who said it.
func BuildContext(a agent.Agent, otherHandles []string, isDM bool, history []Message) []llm.Message {
	var sys strings.Builder
	sys.WriteString(a.SystemPrompt)
	fmt.Fprintf(&sys, "\n\nYou are @%s", a.Handle)
	if a.Name != "" {
		fmt.Fprintf(&sys, " (%s)", a.Name)
	}
	if isDM {
		sys.WriteString(" in a direct chat with the user")
	} else {
		sys.WriteString(" in a group chat with the user")
	}
	if len(otherHandles) > 0 {
		sys.WriteString(" (other AI agents in this workspace: @" + strings.Join(otherHandles, ", @") + ")")
	}
	sys.WriteString(". Messages from others start with [@name]. Reply only as yourself, without a [@name] prefix.")

	msgs := []llm.Message{{Role: llm.RoleSystem, Content: sys.String()}}
	if len(history) > MaxContextMessages {
		history = history[len(history)-MaxContextMessages:]
	}
	for _, m := range history {
		if m.AuthorType == "system" { // Gotong's own notes are for the user, not the model
			continue
		}
		if m.AuthorType == "agent" && m.Author == a.Handle {
			msgs = append(msgs, llm.Message{Role: llm.RoleAssistant, Content: m.Text})
			continue
		}
		who := "user"
		if m.AuthorType == "agent" {
			who = m.Author
		}
		msgs = append(msgs, llm.Message{Role: llm.RoleUser, Content: "[@" + who + "]: " + m.Text})
	}
	return msgs
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + fmt.Sprintf("\n… (%d more bytes)", len(s)-n)
}
