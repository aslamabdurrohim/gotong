package llm

// Reasoning ("thinking"): a model that thinks before it answers. OpenRouter
// streams the thinking next to the answer, as text (delta.reasoning) and as
// reasoning_details blocks. Some providers (Anthropic) need the blocks of a
// step sent back unchanged with its tool calls, or the next step fails, so
// the agent loop keeps them on the assistant message (Message.ReasoningDetails).

import (
	"encoding/json"
	"strings"
)

// Reasoning asks the model to think first (OpenRouter's "reasoning"
// parameter). Thinking tokens are paid as output tokens.
type Reasoning struct {
	Effort string `json:"effort,omitempty"` // "low", "medium" or "high"
}

// ThinkingLevels are the efforts an agent can choose ("" = off).
var ThinkingLevels = []string{"low", "medium", "high"}

// ValidThinking reports whether level is "" or one of ThinkingLevels.
func ValidThinking(level string) bool {
	if level == "" {
		return true
	}
	for _, l := range ThinkingLevels {
		if l == level {
			return true
		}
	}
	return false
}

// detailsAcc puts streamed reasoning_details pieces back together: pieces
// of one block (same index and type) are joined, in order.
type detailsAcc struct {
	blocks []map[string]any
}

// textKeys are the fields whose pieces are joined; the others (signature,
// id, format …) take the latest non-empty value.
var textKeys = map[string]bool{"text": true, "summary": true, "data": true}

func (a *detailsAcc) add(raw json.RawMessage) (text string) {
	var items []map[string]any
	if json.Unmarshal(raw, &items) != nil {
		return ""
	}
	var shown strings.Builder
	for _, it := range items {
		if t, ok := it["type"].(string); ok && t != "reasoning.encrypted" {
			for _, k := range []string{"text", "summary"} {
				if s, ok := it[k].(string); ok {
					shown.WriteString(s)
				}
			}
		}
		if n := len(a.blocks); n > 0 && sameBlock(a.blocks[n-1], it) {
			last := a.blocks[n-1]
			for k, v := range it {
				s, isStr := v.(string)
				switch {
				case textKeys[k] && isStr:
					prev, _ := last[k].(string)
					last[k] = prev + s
				case isStr && s == "":
				case v == nil:
				default:
					last[k] = v
				}
			}
			continue
		}
		a.blocks = append(a.blocks, it)
	}
	return shown.String()
}

func sameBlock(a, b map[string]any) bool {
	return a["type"] == b["type"] && a["index"] == b["index"]
}

func (a *detailsAcc) result() json.RawMessage {
	if len(a.blocks) == 0 {
		return nil
	}
	b, err := json.Marshal(a.blocks)
	if err != nil {
		return nil
	}
	return b
}
