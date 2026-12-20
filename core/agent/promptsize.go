package agent

import (
	"encoding/json"
	"log"

	"github.com/aslamabdurrohim/gotong/core/llm"
)

// PromptSize is what one model call sent, in bytes of JSON: the
// instructions (system message), the tool list and the rest of the chat.
// A token is about 4 bytes of English.
type PromptSize struct {
	System, Tools, Chat int
	NumTools            int
}

// MeasurePrompt splits a request's size into its parts, so the server log
// shows where an agent's tokens go.
func MeasurePrompt(msgs []llm.Message, ts []llm.Tool) PromptSize {
	var p PromptSize
	for i, m := range msgs {
		b, _ := json.Marshal(m)
		if i == 0 && m.Role == llm.RoleSystem {
			p.System = len(b)
		} else {
			p.Chat += len(b)
		}
	}
	if len(ts) > 0 {
		b, _ := json.Marshal(ts)
		p.Tools = len(b)
	}
	p.NumTools = len(ts)
	return p
}

// logStep writes one line per model call: the size of each part of the
// prompt and the tokens it cost (cached = read from the provider's cache).
func logStep(a *Agent, step int, msgs []llm.Message, ts []llm.Tool, res *llm.Result) {
	p := MeasurePrompt(msgs, ts)
	model := res.Model
	if model == "" {
		model = a.Model
	}
	log.Printf("agent @%s step %d (%s): instructions %d KB, %d tools %d KB, chat %d KB; %d prompt tokens (%d cached), %d out, $%.5f",
		a.Handle, step, model, kb(p.System), p.NumTools, kb(p.Tools), kb(p.Chat),
		res.Usage.PromptTokens, res.Usage.Cached(), res.Usage.CompletionTokens, res.Usage.Cost)
}

func kb(n int) int { return (n + 1023) / 1024 }
