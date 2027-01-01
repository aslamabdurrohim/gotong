package service

import (
	"sync"
	"testing"
)

// A panic in a goroutine guarded by keepGoing is logged; the program goes
// on, and the goroutine's own defers still run.
func TestKeepGoing(t *testing.T) {
	var wg sync.WaitGroup
	unlocked := false
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer keepGoing("test work")
		defer func() { unlocked = true }()
		var m map[string]int
		m["x"] = 1 // panics
	}()
	wg.Wait()
	if !unlocked {
		t.Fatal("the goroutine's defers did not run")
	}
}
