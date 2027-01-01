// Package backend is everything the Gotong UI can ask the core to do. The
// desktop app binds it to the window (local mode) and gotong-server exposes
// the same methods over HTTP (server mode), so both behave the same.
package backend

import (
	"context"
	"errors"
	"sync"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/app"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/service"
)

// Backend wraps a running core. Its exported methods are the UI's API.
// Lifecycle methods (Start, Close, Svc, App) are hidden from the network by
// api.Hidden.
type Backend struct {
	// Version is this build's version (gotong-server sets it).
	Version string
	update  updateCache
	// Backups makes and lists database backups; gotong-server sets it.
	// Nil means this build can't (then BackupNow says so).
	Backups Backuper
	// OAuthBases lists this server's own addresses, for MCP sign-ins (see
	// app.App.OAuthBases); gotong-server sets it. Nil allows no sign-in.
	OAuthBases func() []string

	mu       sync.Mutex
	emit     service.Emitter
	core     *app.App
	startErr error
}

var errNotReady = errors.New("not ready")

// Start starts the core. A startup error (e.g. no API key yet) is kept and
// reported by Status instead of failing.
func (c *Backend) Start(ctx context.Context, emit service.Emitter) {
	core, err := app.Start(ctx, emit)
	if core != nil {
		core.OAuthBases = func() []string {
			if c.OAuthBases == nil {
				return nil
			}
			return c.OAuthBases()
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.emit, c.core, c.startErr = emit, core, err
}

// Close stops MCP servers, routines and the database.
func (c *Backend) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.core.Close()
	c.core = nil
}

// StopStarting starts a graceful stop: no new agent work; the work in
// progress goes on (see service.StopStarting). Without a running core it
// does nothing.
func (c *Backend) StopStarting() {
	if s, err := c.svc(); err == nil {
		s.StopStarting()
	}
}

// Working is how much agent work is still running or waiting its turn.
func (c *Backend) Working() int {
	if s, err := c.svc(); err == nil {
		return s.Working()
	}
	return 0
}

// CancelAll stops every running agent reply.
func (c *Backend) CancelAll() {
	if s, err := c.svc(); err == nil {
		s.CancelAll()
	}
}

// Svc returns the running service.
func (c *Backend) Svc() (*service.Service, error) { return c.svc() }

// App returns the running core.
func (c *Backend) App() (*app.App, error) { return c.appCore() }

func (c *Backend) svc() (*service.Service, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.core == nil {
		return nil, errNotReady
	}
	return c.core.Service, nil
}

// Status is everything the UI needs on load.
type Status struct {
	Ready    bool              `json:"ready"`
	NeedsKey bool              `json:"needsKey"` // ask the user for an OpenRouter key
	Error    string            `json:"error,omitempty"`
	Info     app.Info          `json:"info"`
	Agents   []agent.Agent     `json:"agents"`
	Channels []service.Channel `json:"channels"`
}

// Status returns the startup state, agents, tools and channels.
func (c *Backend) Status() Status {
	c.mu.Lock()
	core, startErr := c.core, c.startErr
	c.mu.Unlock()
	if core == nil {
		st := Status{NeedsKey: errors.Is(startErr, config.ErrNoAPIKey)}
		if startErr != nil {
			st.Error = startErr.Error()
		}
		return st
	}
	st := Status{Ready: true, Info: core.CurrentInfo(), Agents: core.Service.Agents()}
	chs, err := core.Service.Channels()
	if err != nil {
		st.Error = err.Error()
	}
	st.Channels = chs
	return st
}

// SetAPIKey saves the OpenRouter key (in the macOS Keychain) and starts the
// core. Only works before the core has started.
func (c *Backend) SetAPIKey(key string) (Status, error) {
	if _, err := c.svc(); err == nil {
		return c.Status(), errors.New("already running")
	}
	if err := app.SaveAPIKey(key); err != nil {
		return c.Status(), err
	}
	c.mu.Lock()
	emit := c.emit
	c.mu.Unlock()
	c.Start(context.Background(), emit)
	return c.Status(), nil
}

// KeyStatus says which keys are set (never the keys). For the server's local
// setup page; not callable over the network.
func (c *Backend) KeyStatus() app.KeyStatus {
	dir, _ := config.Dir()
	return app.Keys(dir)
}

// SetOpenRouterKey saves the OpenRouter key: it starts the core when it was
// waiting for a key, or switches the running core to the new key. Not
// callable over the network.
func (c *Backend) SetOpenRouterKey(key string) (Status, error) {
	key, err := app.CheckKey(key)
	if err != nil {
		return c.Status(), err
	}
	a, err := c.appCore()
	if err != nil { // not started yet
		return c.SetAPIKey(key)
	}
	return c.Status(), a.SetOpenRouterKey(key)
}

// SetLocalModelsURL sets the local model server (Ollama, LM Studio) from
// the setup page. Without an OpenRouter key this starts the agents with
// local models only. Not callable over the network.
func (c *Backend) SetLocalModelsURL(raw string) (Status, error) {
	if a, err := c.appCore(); err == nil {
		_, err := a.SetLocalModels(context.Background(), raw)
		return c.Status(), err
	}
	dir, err := config.Dir()
	if err != nil {
		return c.Status(), err
	}
	if _, err := app.SaveLocalURL(dir, raw); err != nil {
		return c.Status(), err
	}
	c.mu.Lock()
	emit := c.emit
	c.mu.Unlock()
	c.Start(context.Background(), emit)
	return c.Status(), nil
}

func (c *Backend) appCore() (*app.App, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.core == nil {
		return nil, errNotReady
	}
	return c.core, nil
}
