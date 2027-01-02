package app

import (
	"context"
	"log"
	"sync"
	"time"
)

// Context windows for the agent runner (agent.Runner.ContextOf), taken
// from the model lists the picker uses: each provider's own number first,
// then models.dev, and for local servers the size the model is loaded with.

const (
	contextsTTL  = 5 * time.Minute // local servers can reload a model with another size
	contextsWait = 8 * time.Second // the first reply waits this long at most for the lists
	cleanEvery   = 24 * time.Hour  // saved tool results are cleaned daily (and on each save)
)

// contexts caches model ID → context window in tokens.
type contexts struct {
	mu      sync.Mutex
	sizes   map[string]int
	at      time.Time
	busy    bool
	ready   chan struct{} // closed once the first list is in
	refresh func(context.Context) (map[string]int, error)
}

// contextOf gives a model's context window in tokens, or 0 when no list
// says. It never waits long: a stale list is refreshed in the background.
func (a *App) contextOf(model string) int {
	c := &a.ctxs
	c.mu.Lock()
	if c.ready == nil {
		c.ready = make(chan struct{})
	}
	if c.refresh == nil {
		c.refresh = a.modelContexts
	}
	if time.Since(c.at) > contextsTTL && !c.busy {
		c.busy = true
		go c.load()
	}
	ready := c.ready
	c.mu.Unlock()

	select {
	case <-ready:
	case <-time.After(contextsWait):
		return 0 // unknown: the runner then only shrinks on a "too long" answer
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sizes[model]
}

func (c *contexts) load() {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("model context sizes: panic: %v", r)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	sizes, err := c.refresh(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.busy = false
	if err == nil || len(sizes) > 0 {
		c.sizes, c.at = sizes, time.Now()
	} else {
		c.at = time.Now().Add(-contextsTTL + 30*time.Second) // try again soon
	}
	select {
	case <-c.ready:
	default:
		close(c.ready) // even when it failed: nobody should wait forever
	}
}

// modelContexts reads the sizes from the model picker's lists.
func (a *App) modelContexts(ctx context.Context) (map[string]int, error) {
	opts, err := a.Models(ctx)
	sizes := make(map[string]int, len(opts))
	for _, o := range opts {
		if o.ContextLength > 0 {
			sizes[o.ID] = o.ContextLength
		}
	}
	return sizes, err
}

// cleanToolResults removes old saved tool results once a day, so a server
// that saves none for a while still lets go of them after 7 days.
func (a *App) cleanToolResults(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("clean saved tool results: panic: %v", r)
		}
	}()
	a.toolResults.Clean()
	t := time.NewTicker(cleanEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			a.toolResults.Clean()
		}
	}
}
