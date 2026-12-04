package service

import (
	"fmt"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// MaxNotesInContext bounds how many saved notes go into the instructions.
const MaxNotesInContext = 50

// MaxContextMessages bounds how much channel history is sent to the model.
// A thread is sent whole. A token budget can replace this later.
const MaxContextMessages = 40

// BuildContext turns the shared chat into the message list one agent sees.
// The model API only knows user/assistant roles, so the agent's own past
// replies become "assistant" and everything else (you and other agents)
// becomes "user", prefixed with who said it.
func BuildContext(a agent.Agent, otherHandles []string, isDM bool, notes []store.Note, history []Message) []llm.Message {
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
	if !isDM {
		sys.WriteString(youPrompt)
	}
	if len(notes) > 0 {
		sys.WriteString("\n\nYour saved notes (from the remember tool; forget_note removes one by id):")
		if len(notes) > MaxNotesInContext {
			notes = notes[len(notes)-MaxNotesInContext:]
		}
		for _, n := range notes {
			fmt.Fprintf(&sys, "\n- [%s] %s", n.ID, n.Text)
		}
	}

	msgs := []llm.Message{{Role: llm.RoleSystem, Content: sys.String()}}
	if len(history) > MaxContextMessages {
		if isThread(history) {
			// Keep the message that started the thread: it says what the
			// thread is about. Drop the oldest replies after it.
			skipped := len(history) - MaxContextMessages
			root := history[0]
			history = history[len(history)-(MaxContextMessages-1):]
			msgs = append(msgs, contextMessage(a, root),
				llm.Message{Role: llm.RoleUser, Content: fmt.Sprintf("[@gotong]: (%d earlier replies in this thread are not shown)", skipped)})
		} else {
			history = history[len(history)-MaxContextMessages:]
		}
	}
	for _, m := range history {
		if m.AuthorType == "system" { // Gotong's own notes are for the user, not the model
			continue
		}
		msgs = append(msgs, contextMessage(a, m))
	}
	return msgs
}

// isThread reports whether history is a thread: a root message followed by
// its replies (as ListThread returns it).
func isThread(history []Message) bool {
	return len(history) > 1 && history[0].ThreadRootID == "" && history[1].ThreadRootID == history[0].ID
}

// contextMessage is how agent a sees message m.
func contextMessage(a agent.Agent, m Message) llm.Message {
	if m.AuthorType == "agent" && m.Author == a.Handle {
		return llm.Message{Role: llm.RoleAssistant, Content: m.Text}
	}
	who := "user"
	switch m.AuthorType {
	case "agent":
		who = m.Author
	case "routine":
		who = "routine " + m.Author
	case "webhook":
		who = "webhook " + m.Author
	}
	return llm.Message{Role: llm.RoleUser, Content: "[@" + who + "]: " + m.Text}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + fmt.Sprintf("\n… (%d more bytes)", len(s)-n)
}
