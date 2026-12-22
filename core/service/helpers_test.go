package service

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/llm"
)

// funcLLM answers with a function of the request (thread-safe).
type funcLLM struct {
	mu   sync.Mutex
	fn   func(req llm.Request) *llm.Result
	reqs []llm.Request
}

func (f *funcLLM) StreamChat(_ context.Context, req llm.Request, _ func(llm.Delta)) (*llm.Result, error) {
	f.mu.Lock()
	f.reqs = append(f.reqs, req)
	f.mu.Unlock()
	return f.fn(req), nil
}

// events collects everything the service emits.
type events struct {
	mu   sync.Mutex
	all  []string
	msgs []Message // payloads of notices and messages
	ends chan RunEnd
	on   func(ev string, data any)
}

func newEvents() *events { return &events{ends: make(chan RunEnd, 32)} }

func (e *events) Emit(ev string, data any) {
	e.mu.Lock()
	e.all = append(e.all, ev)
	if m, ok := data.(Message); ok {
		e.msgs = append(e.msgs, m)
	}
	on := e.on
	e.mu.Unlock()
	if on != nil {
		on(ev, data)
	}
	if r, ok := data.(RunEnd); ok {
		e.ends <- r
	}
}

// sent reports whether an event with this name was emitted.
func (e *events) sent(ev string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, n := range e.all {
		if n == ev {
			return true
		}
	}
	return false
}

// has reports whether a message-like event contained text.
func (e *events) has(ev, text string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, m := range e.msgs {
		if strings.Contains(m.Text, text) {
			return true
		}
	}
	return false
}

func (e *events) count(ev string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := 0
	for _, x := range e.all {
		if x == ev {
			n++
		}
	}
	return n
}

// waitIdle waits until no run:end arrived for a short while.
func (e *events) waitIdle(t *testing.T) []RunEnd {
	t.Helper()
	var out []RunEnd
	for {
		select {
		case r := <-e.ends:
			out = append(out, r)
		case <-time.After(300 * time.Millisecond):
			return out
		}
	}
}
