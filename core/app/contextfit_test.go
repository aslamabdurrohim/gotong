package app

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestContexts_CachedAndRefreshed(t *testing.T) {
	var calls atomic.Int32
	a := &App{}
	a.ctxs.refresh = func(context.Context) (map[string]int, error) {
		calls.Add(1)
		return map[string]int{"m": 8000}, nil
	}
	if a.contextOf("m") != 8000 || a.contextOf("other") != 0 {
		t.Fatal("sizes")
	}
	if calls.Load() != 1 {
		t.Errorf("the list should be read once, not %d times", calls.Load())
	}
	// Stale: answered at once from the old list, refreshed in the background.
	a.ctxs.mu.Lock()
	a.ctxs.at = time.Now().Add(-contextsTTL - time.Second)
	a.ctxs.mu.Unlock()
	if a.contextOf("m") != 8000 {
		t.Error("stale list still answers")
	}
	deadline := time.Now().Add(2 * time.Second)
	for calls.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if calls.Load() != 2 {
		t.Errorf("refresh calls = %d", calls.Load())
	}
}

func TestContexts_FailedListDoesNotBlock(t *testing.T) {
	a := &App{}
	a.ctxs.refresh = func(context.Context) (map[string]int, error) { return nil, errors.New("offline") }
	start := time.Now()
	if a.contextOf("m") != 0 {
		t.Error("unknown")
	}
	if time.Since(start) > time.Second {
		t.Error("a failed list must not make the reply wait")
	}
}
