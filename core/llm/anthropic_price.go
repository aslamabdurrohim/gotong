package llm

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
)

// ClaudePrice is a Claude model's price in USD per million tokens, from
// Anthropic's pricing page (read Dec 31, 2026). Anthropic's API has no
// prices, so Gotong keeps them here; a new model needs a line.
type ClaudePrice struct {
	Input      float64 // prompt tokens not from the cache
	CacheWrite float64 // prompt tokens written to the 5-minute cache
	CacheRead  float64 // prompt tokens read from the cache
	Output     float64 // reply and thinking tokens
	// Above: when the whole prompt is longer than this many tokens, the
	// Long prices count instead (0 = one price for every length).
	Above int
	Long  *ClaudePrice
}

// claudePrices are matched by the start of the model ID, longest first, so
// "claude-opus-4-5" wins over "claude-opus-4" and dated IDs
// ("claude-haiku-4-5-20251001") match too.
var claudePrices = map[string]ClaudePrice{
	"claude-fable-5-2":  {Input: 8, CacheWrite: 10, CacheRead: 0.20, Output: 40},
	"claude-mythos-5-2": {Input: 8, CacheWrite: 10, CacheRead: 0.20, Output: 40},
	"claude-fable-5-1":  {Input: 10, CacheWrite: 12.50, CacheRead: 0.25, Output: 50},
	"claude-mythos-5-1": {Input: 10, CacheWrite: 12.50, CacheRead: 0.25, Output: 50},
	"claude-fable-5":    {Input: 10, CacheWrite: 12.50, CacheRead: 1, Output: 50},
	"claude-mythos-5":   {Input: 10, CacheWrite: 12.50, CacheRead: 1, Output: 50},
	"claude-opus-5-6":   {Input: 4, CacheWrite: 5, CacheRead: 0.20, Output: 20},
	"claude-opus-5-5":   {Input: 4, CacheWrite: 5, CacheRead: 0.20, Output: 20},
	"claude-opus-5":     {Input: 5, CacheWrite: 6.25, CacheRead: 0.50, Output: 25},
	"claude-opus-4-8":   {Input: 5, CacheWrite: 6.25, CacheRead: 0.50, Output: 25},
	"claude-opus-4-7":   {Input: 5, CacheWrite: 6.25, CacheRead: 0.50, Output: 25},
	"claude-opus-4-6":   {Input: 5, CacheWrite: 6.25, CacheRead: 0.50, Output: 25},
	"claude-opus-4-5":   {Input: 5, CacheWrite: 6.25, CacheRead: 0.50, Output: 25},
	"claude-opus-4-1":   {Input: 15, CacheWrite: 18.75, CacheRead: 1.50, Output: 75},
	"claude-opus-4":     {Input: 15, CacheWrite: 18.75, CacheRead: 1.50, Output: 75},
	"claude-sonnet-5-6": {Input: 2, CacheWrite: 2.50, CacheRead: 0.10, Output: 10},
	"claude-sonnet-5-5": {Input: 2, CacheWrite: 2.50, CacheRead: 0.10, Output: 10},
	"claude-sonnet-5":   {Input: 2, CacheWrite: 2.50, CacheRead: 0.20, Output: 10},
	"claude-sonnet-4-6": {Input: 3, CacheWrite: 3.75, CacheRead: 0.30, Output: 15},
	"claude-sonnet-4-5": {Input: 3, CacheWrite: 3.75, CacheRead: 0.30, Output: 15},
	"claude-sonnet-4":   {Input: 3, CacheWrite: 3.75, CacheRead: 0.30, Output: 15},
	"claude-haiku-5-5": {Input: 0.10, CacheWrite: 0.125, CacheRead: 0.01, Output: 0.50,
		Above: 100_000, Long: &ClaudePrice{Input: 0.50, CacheWrite: 0.625, CacheRead: 0.05, Output: 2.50}},
	"claude-haiku-4-5": {Input: 1, CacheWrite: 1.25, CacheRead: 0.10, Output: 5},
}

var claudePriceKeys = func() []string {
	keys := make([]string, 0, len(claudePrices))
	for k := range claudePrices {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
	return keys
}()

// claudePrice finds the price of an Anthropic model ID (without claude/):
// the ID itself or the ID with a date ("claude-opus-4-20250514"). An
// unknown newer model ("claude-opus-5-7") has no price, rather than the
// price of an older one.
func claudePrice(id string) (ClaudePrice, bool) {
	for _, k := range claudePriceKeys {
		if id == k {
			return claudePrices[k], true
		}
		if rest, ok := strings.CutPrefix(id, k+"-"); ok && isDate(rest) {
			return claudePrices[k], true
		}
	}
	return ClaudePrice{}, false
}

// isDate: 8 digits, like 20250514.
func isDate(s string) bool {
	if len(s) != 8 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// ClaudeCost is what one request cost, from its token counts.
func ClaudeCost(model string, u Usage) float64 {
	p, ok := claudePrice(strings.TrimPrefix(model, ClaudePrefix))
	if !ok {
		return 0
	}
	if p.Above > 0 && p.Long != nil && u.PromptTokens > p.Above {
		p = *p.Long
	}
	read, write := 0, 0
	if u.PromptDetails != nil {
		read, write = u.PromptDetails.CachedTokens, u.PromptDetails.CacheWriteTokens
	}
	fresh := u.PromptTokens - read - write
	if fresh < 0 {
		fresh = 0
	}
	return (float64(fresh)*p.Input + float64(write)*p.CacheWrite + float64(read)*p.CacheRead +
		float64(u.CompletionTokens)*p.Output) / 1e6
}

// claudeWithBackups runs a claude/… model and, when it fails before
// writing anything, the agent's backup models in order (OpenRouter's
// fallbacks only work inside OpenRouter).
func (c *Client) claudeWithBackups(ctx context.Context, req Request, onDelta func(Delta)) (*Result, error) {
	res, err := c.streamClaude(ctx, req, onDelta)
	if err == nil || ctx.Err() != nil || (res != nil && (res.Content != "" || len(res.ToolCalls) > 0)) {
		return res, err
	}
	var backups []string
	for _, m := range req.Models {
		if m != req.Model && m != "" {
			backups = append(backups, m)
		}
	}
	if len(backups) == 0 {
		return res, err
	}
	next := req
	next.Model, next.Models = backups[0], backups
	if len(backups) == 1 {
		next.Models = nil
	}
	res2, err2 := c.StreamChat(ctx, next, onDelta)
	if err2 != nil {
		return res2, errors.Join(err, err2)
	}
	return res2, nil
}

// withoutClaudeThinking drops native Claude thinking blocks from the
// messages (a step by a claude/… model before a backup took over): they
// mean nothing to other providers.
func withoutClaudeThinking(msgs []Message) []Message {
	var out []Message
	for i, m := range msgs {
		if len(m.ReasoningDetails) == 0 || !isClaudeThinking(m.ReasoningDetails) {
			continue
		}
		if out == nil {
			out = append([]Message(nil), msgs...)
		}
		out[i].ReasoningDetails = json.RawMessage(nil)
	}
	if out == nil {
		return msgs
	}
	return out
}
