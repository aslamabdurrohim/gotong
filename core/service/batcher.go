package service

import (
	"strings"
	"sync"
	"time"
)

// batcher groups streamed pieces so the UI gets ~25 updates per second
// instead of one event per token.
type batcher struct {
	mu        sync.Mutex
	text, rsn strings.Builder
	// tool and toolBytes: the tool call the model is writing now (the
	// latest size is enough; sent once per flush).
	tool      string
	toolBytes int
	sent      int // toolBytes last sent
	send      func(text, reasoning string, tool string, toolBytes int)
	done      chan struct{}
	wg        sync.WaitGroup
}

func newBatcher(every time.Duration, send func(text, reasoning string, tool string, toolBytes int)) *batcher {
	b := &batcher{send: send, done: make(chan struct{})}
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		defer keepGoing("streaming a reply")
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				b.flush()
			case <-b.done:
				return
			}
		}
	}()
	return b
}

func (b *batcher) add(text, reasoning string) {
	b.mu.Lock()
	b.text.WriteString(text)
	b.rsn.WriteString(reasoning)
	b.mu.Unlock()
}

// writing notes the tool call the model is writing and its size so far.
func (b *batcher) writing(tool string, n int) {
	b.mu.Lock()
	b.tool, b.toolBytes = tool, n
	b.mu.Unlock()
}

func (b *batcher) flush() {
	b.mu.Lock()
	defer b.mu.Unlock() // held while sending, so pieces stay in order
	newTool := b.tool != "" && b.toolBytes != b.sent
	if b.text.Len() == 0 && b.rsn.Len() == 0 && !newTool {
		return
	}
	text, rsn := b.text.String(), b.rsn.String()
	b.text.Reset()
	b.rsn.Reset()
	tool, n := "", 0
	if newTool {
		tool, n, b.sent = b.tool, b.toolBytes, b.toolBytes
	}
	b.send(text, rsn, tool, n)
}

func (b *batcher) stop() {
	close(b.done)
	b.wg.Wait()
	b.flush()
}
