package app

import (
	"context"
	"sync"
	"time"

	"github.com/aslamabdurrohim/gotong/core/llm"
)

// visionCache remembers which local models can see images (Ollama says so
// in /api/show). An answer is kept 10 minutes; a failed check 1 minute, so
// a server that was off is asked again soon.
type visionCache struct {
	mu sync.Mutex
	m  map[string]visionEntry
}

type visionEntry struct {
	sees bool
	til  time.Time
}

const (
	visionTTL       = 10 * time.Minute
	visionFailedTTL = time.Minute
)

// localSeesImages reports whether a local model (local/… or local@name/…)
// can see images. Servers that are not Ollama can't say: then no.
func (a *App) localSeesImages(ctx context.Context, model string) bool {
	server, name, ok := llm.SplitLocal(model)
	if !ok {
		return false
	}
	c := &a.vision
	c.mu.Lock()
	if e, ok := c.m[model]; ok && time.Now().Before(e.til) {
		c.mu.Unlock()
		return e.sees
	}
	c.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	caps, err := a.LLM.LocalCapabilitiesOn(ctx, server, name)
	e := visionEntry{til: time.Now().Add(visionTTL)}
	if err != nil {
		e.til = time.Now().Add(visionFailedTTL)
	}
	for _, x := range caps {
		if x == "vision" {
			e.sees = true
		}
	}
	c.mu.Lock()
	if c.m == nil {
		c.m = map[string]visionEntry{}
	}
	c.m[model] = e
	c.mu.Unlock()
	return e.sees
}

func (c *visionCache) clear() {
	c.mu.Lock()
	c.m = nil
	c.mu.Unlock()
}
