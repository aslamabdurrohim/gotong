package app

import (
	"strings"
	"sync"
	"time"
)

// Notifications are only useful for conversations you are not looking at.
// Each open app window (web app tab, Home Screen app, desktop app) tells the
// server which channel it shows while it is on screen (SetViewing). A reply
// or an @you ask in that channel then sends no push notification.
//
// Analogy: a doorbell that doesn't ring when you are already standing at
// the door.

// viewTTL: a window that stopped reporting (a phone put the app to sleep
// without saying so) no longer counts after this long. Windows report
// every 30 seconds while on screen.
const viewTTL = 75 * time.Second

const maxViewers = 64

type viewing struct {
	channel, thread string
	at              time.Time
}

type viewers struct {
	mu  sync.Mutex
	m   map[string]viewing // viewer ID (one per window) -> what it shows
	now func() time.Time   // tests
}

func newViewers() *viewers { return &viewers{m: map[string]viewing{}, now: time.Now} }

// set records what one window shows; channelID "" means nothing (hidden,
// closed or in the background).
func (v *viewers) set(viewer, channelID, threadRootID string) {
	viewer = strings.TrimSpace(viewer)
	if v == nil || viewer == "" || len(viewer) > 64 {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	now := v.now()
	for id, w := range v.m { // drop windows that stopped reporting
		if now.Sub(w.at) > viewTTL {
			delete(v.m, id)
		}
	}
	if channelID == "" {
		delete(v.m, viewer)
		return
	}
	if _, ok := v.m[viewer]; !ok && len(v.m) >= maxViewers {
		return // plenty of windows already; this one just gets notifications
	}
	v.m[viewer] = viewing{channel: channelID, thread: threadRootID, at: now}
}

// watching reports whether some window shows this channel right now.
func (v *viewers) watching(channelID string) bool {
	if v == nil || channelID == "" {
		return false
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	now := v.now()
	for _, w := range v.m {
		if w.channel == channelID && now.Sub(w.at) <= viewTTL {
			return true
		}
	}
	return false
}

// SetViewing is called by the apps: viewer is a random ID per window,
// channelID the channel or DM on screen ("" when the window is hidden).
func (a *App) SetViewing(viewer, channelID, threadRootID string) {
	a.view.set(viewer, channelID, threadRootID)
}
