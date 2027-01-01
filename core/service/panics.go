package service

import (
	"log"
	"runtime/debug"
)

// keepGoing stops a panic in background work (an agent turn, a summary, the
// scheduler) from ending the whole server: it logs the panic and its stack.
// Defer it first in a goroutine, so the goroutine's other defers (unlock,
// counters) still run while it unwinds.
func keepGoing(what string) {
	if p := recover(); p != nil {
		log.Printf("panic in %s (a bug; the server keeps running): %v\n%s", what, p, debug.Stack())
	}
}
