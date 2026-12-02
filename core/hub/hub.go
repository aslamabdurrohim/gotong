// Package hub fans core events out to many listeners (the server's
// connected clients). It implements service.Emitter.
package hub

import "sync"

// Event is one core event.
type Event struct {
	ID   uint64 `json:"id"`
	Name string `json:"name"`
	Data any    `json:"data"`
}

// Buffer is how many events a slow listener may fall behind before it is
// dropped (its channel is closed; a client then reconnects and reloads).
const Buffer = 512

// Hub delivers every emitted event to every subscriber. Safe for concurrent use.
type Hub struct {
	mu   sync.Mutex
	next uint64
	subs map[chan Event]struct{}
}

// Emit sends an event to all subscribers without blocking.
func (h *Hub) Emit(name string, data any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.next++
	ev := Event{ID: h.next, Name: name, Data: data}
	for ch := range h.subs {
		select {
		case ch <- ev:
		default: // too slow: drop it, the client reconnects
			delete(h.subs, ch)
			close(ch)
		}
	}
}

// Subscribe returns a channel of events and a function to stop. The channel
// is closed when the listener is dropped or after cancel.
func (h *Hub) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, Buffer)
	h.mu.Lock()
	if h.subs == nil {
		h.subs = map[chan Event]struct{}{}
	}
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if _, ok := h.subs[ch]; ok {
			delete(h.subs, ch)
			close(ch)
		}
	}
}

// Count returns the number of subscribers.
func (h *Hub) Count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}
