package agent

import (
	"context"
	"sync"

	"github.com/aslamabdurrohim/gotong/core/llm"
)

type ctxKey struct{}

// WithAgent records which agent is running, so tools such as memory can
// act on behalf of that agent.
func WithAgent(ctx context.Context, handle string) context.Context {
	return context.WithValue(ctx, ctxKey{}, handle)
}

// Turn is per-turn bookkeeping shared with tools: how often a tool was used
// in this turn (for limits such as "5 web searches per reply") and the cost
// of model calls a tool made itself (read_page asks a small model), which is
// added to the turn's usage.
type Turn struct {
	mu       sync.Mutex
	uses     map[string]int
	extra    llm.Usage
	attached []llm.Message
}

// Attach adds a message (for example a file as content parts) that the
// model gets right after this step's tool results.
func (t *Turn) Attach(m llm.Message) {
	t.mu.Lock()
	t.attached = append(t.attached, m)
	t.mu.Unlock()
}

// takeAttached returns and clears the attached messages.
func (t *Turn) takeAttached() []llm.Message {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := t.attached
	t.attached = nil
	return out
}

type turnKey struct{}

// WithTurn starts per-turn bookkeeping (Runner.Run does this).
func WithTurn(ctx context.Context) (context.Context, *Turn) {
	t := &Turn{}
	return context.WithValue(ctx, turnKey{}, t), t
}

// TurnFrom returns the running turn, or nil outside an agent turn.
func TurnFrom(ctx context.Context) *Turn {
	t, _ := ctx.Value(turnKey{}).(*Turn)
	return t
}

// Use counts one use of name and returns the new count.
func (t *Turn) Use(name string) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.uses == nil {
		t.uses = map[string]int{}
	}
	t.uses[name]++
	return t.uses[name]
}

// AddUsage adds the cost of a model call made by a tool.
func (t *Turn) AddUsage(u llm.Usage) {
	t.mu.Lock()
	t.extra = t.extra.Add(u)
	t.mu.Unlock()
}

// Usage is the cost of model calls tools made in this turn.
func (t *Turn) Usage() llm.Usage {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.extra
}

// AgentFrom returns the handle stored by WithAgent, or "".
func AgentFrom(ctx context.Context) string {
	h, _ := ctx.Value(ctxKey{}).(string)
	return h
}
