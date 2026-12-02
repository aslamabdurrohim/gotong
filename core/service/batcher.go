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
	send      func(text, reasoning string)
	done      chan struct{}
	wg        sync.WaitGroup
}

func newBatcher(every time.Duration, send func(text, reasoning string)) *batcher {
	b := &batcher{send: send, done: make(chan struct{})}
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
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

func (b *batcher) flush() {
	b.mu.Lock()
	defer b.mu.Unlock() // held while sending, so pieces stay in order
	if b.text.Len() == 0 && b.rsn.Len() == 0 {
		return
	}
	text, rsn := b.text.String(), b.rsn.String()
	b.text.Reset()
	b.rsn.Reset()
	b.send(text, rsn)
}

func (b *batcher) stop() {
	close(b.done)
	b.wg.Wait()
	b.flush()
}
