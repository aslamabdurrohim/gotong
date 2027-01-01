package store_test

import (
	"testing"

	"github.com/aslamabdurrohim/gotong/core/store"
	"github.com/aslamabdurrohim/gotong/core/store/storetest"
)

// TestMem runs the cases every store must pass on the in-memory store, so
// service tests (which use it) see what the real SQLite store does.
func TestMem(t *testing.T) {
	storetest.Run(t, func(*testing.T) store.Store { return store.NewMem() })
}
