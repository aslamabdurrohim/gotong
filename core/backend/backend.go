// Package backend is everything the Gotong UI can ask the core to do. The
// desktop app binds it to the window (local mode) and gotong-server exposes
// the same methods over HTTP (server mode), so both behave the same.
package backend

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/app"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// Backend wraps a running core. Its exported methods are the UI's API.
// Lifecycle methods (Start, Close, Svc, App) are hidden from the network by
// api.Hidden.
type Backend struct {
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
	st := Status{Ready: true, Info: core.Info, Agents: core.Service.Agents()}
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

// CreateChannel adds a channel. defaultAgent may be empty.
func (c *Backend) CreateChannel(name, defaultAgent string) (service.Channel, error) {
	s, err := c.svc()
	if err != nil {
		return service.Channel{}, err
	}
	return s.CreateChannel(name, defaultAgent)
}

// History returns the recent top-level messages of a channel.
func (c *Backend) History(channelID string) ([]service.Message, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.History(channelID)
}

// Thread returns a thread's root message and replies.
func (c *Backend) Thread(rootID string) ([]service.Message, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.Thread(rootID)
}

// Send posts a message to a channel, or to a thread when threadRootID is
// set. Replies arrive as events.
func (c *Backend) Send(channelID, threadRootID, text string) (service.SendResult, error) {
	s, err := c.svc()
	if err != nil {
		return service.SendResult{}, err
	}
	return s.Send(channelID, threadRootID, text)
}

// Cancel stops a running agent.
func (c *Backend) Cancel(runID string) {
	if s, err := c.svc(); err == nil {
		s.Cancel(runID)
	}
}

// SaveAgent creates (isNew) or updates an agent.
func (c *Backend) SaveAgent(a agent.Agent, isNew bool) (agent.Agent, error) {
	s, err := c.svc()
	if err != nil {
		return a, err
	}
	return s.SaveAgent(a, isNew)
}

// DeleteAgent removes an agent (its old messages stay).
func (c *Backend) DeleteAgent(handle string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.DeleteAgent(handle)
}

// ResolveApproval answers a tool approval card.
func (c *Backend) ResolveApproval(id string, allow, always bool) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.ResolveApproval(id, allow, always)
}

// Models lists OpenRouter models that support tools, for the model picker.
func (c *Backend) Models() ([]app.ModelOption, error) {
	c.mu.Lock()
	core := c.core
	c.mu.Unlock()
	if core == nil {
		return nil, errNotReady
	}
	return core.Models(context.Background())
}

// DefaultModel is pre-filled for new agents.
func (c *Backend) DefaultModel() string { return config.DefaultModel() }

// Usage summarises tokens and cost for the Usage view.
func (c *Backend) Usage() (service.UsageReport, error) {
	s, err := c.svc()
	if err != nil {
		return service.UsageReport{}, err
	}
	return s.Usage(time.Now())
}

// Search finds messages in all channels and threads.
func (c *Backend) Search(query string) ([]service.Message, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.Search(query)
}

// Notes returns an agent's saved notes.
func (c *Backend) Notes(handle string) ([]store.Note, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.Notes(handle)
}

// AddNote saves a note for an agent.
func (c *Backend) AddNote(handle, text string) (store.Note, error) {
	s, err := c.svc()
	if err != nil {
		return store.Note{}, err
	}
	return s.AddNote(handle, text)
}

// DeleteNote removes one of an agent's notes.
func (c *Backend) DeleteNote(handle, id string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.DeleteNote(handle, id)
}

// ExportAgents returns all agents as JSON.
func (c *Backend) ExportAgents() (string, error) {
	s, err := c.svc()
	if err != nil {
		return "", err
	}
	return s.ExportAgents()
}

// ImportAgents creates or updates agents from JSON.
func (c *Backend) ImportAgents(data string) (int, error) {
	s, err := c.svc()
	if err != nil {
		return 0, err
	}
	return s.ImportAgents(data)
}

// Routines lists scheduled routines.
func (c *Backend) Routines() ([]service.Routine, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.Routines()
}

// SaveRoutine creates (empty ID) or updates a routine.
func (c *Backend) SaveRoutine(r service.Routine) (service.Routine, error) {
	s, err := c.svc()
	if err != nil {
		return r, err
	}
	return s.SaveRoutine(r)
}

// DeleteRoutine removes a routine.
func (c *Backend) DeleteRoutine(id string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.DeleteRoutine(id)
}

// RunRoutine runs a routine now.
func (c *Backend) RunRoutine(id string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.RunRoutine(id)
}

// Documents lists an agent's knowledge files.
func (c *Backend) Documents(handle string) ([]store.Document, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.Documents(handle)
}

// AddDocument saves a text file as knowledge for an agent.
func (c *Backend) AddDocument(handle, name, text string) (store.Document, error) {
	s, err := c.svc()
	if err != nil {
		return store.Document{}, err
	}
	return s.AddDocument(handle, name, text)
}

// DeleteDocument removes a knowledge file.
func (c *Backend) DeleteDocument(id string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.DeleteDocument(id)
}

func (c *Backend) appCore() (*app.App, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.core == nil {
		return nil, errNotReady
	}
	return c.core, nil
}

// Webhook returns the webhook settings and token.
func (c *Backend) Webhook() (app.WebhookStatus, error) {
	a, err := c.appCore()
	if err != nil {
		return app.WebhookStatus{}, err
	}
	return a.Webhook(), nil
}

// SetWebhook turns the local webhook on or off.
func (c *Backend) SetWebhook(enabled bool, port int) (app.WebhookStatus, error) {
	a, err := c.appCore()
	if err != nil {
		return app.WebhookStatus{}, err
	}
	return a.SetWebhook(enabled, port)
}

// RegenerateWebhookToken replaces the webhook token.
func (c *Backend) RegenerateWebhookToken() (app.WebhookStatus, error) {
	a, err := c.appCore()
	if err != nil {
		return app.WebhookStatus{}, err
	}
	return a.RegenerateWebhookToken()
}
