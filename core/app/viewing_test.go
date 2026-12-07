package app

import (
	"testing"
	"time"
)

func TestViewers(t *testing.T) {
	now := time.Unix(1000, 0)
	v := newViewers()
	v.now = func() time.Time { return now }

	v.set("phone", "main", "")
	v.set("mac", "dm-assistant", "")
	if !v.watching("main") || !v.watching("dm-assistant") || v.watching("dev") {
		t.Fatal("wrong channels")
	}
	v.set("phone", "", "") // app went to the background
	if v.watching("main") {
		t.Error("hidden window still counts")
	}
	now = now.Add(viewTTL + time.Second) // the Mac stopped reporting
	if v.watching("dm-assistant") {
		t.Error("stale window still counts")
	}
	v.set("", "main", "")
	if v.watching("main") {
		t.Error("empty viewer ID accepted")
	}
}
