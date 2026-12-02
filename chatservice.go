package main

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/app"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// ChatService is bound to the frontend. Its exported methods can be called
// from JavaScript as "main.ChatService.<Method>".
type ChatService struct {
	wails *application.App

	mu       sync.Mutex
	core     *app.App
	startErr error
}

var errNotReady = errors.New("not ready")

// ServiceStartup runs when the app starts. A startup error (e.g. no API
// key yet) is shown in the UI instead of crashing the app.
func (c *ChatService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	c.start(ctx)
	return nil
}

func (c *ChatService) start(ctx context.Context) {
	emit := service.EmitterFunc(func(event string, data any) {
		c.wails.Event.Emit(event, data)
	})
	core, err := app.Start(ctx, emit)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.core, c.startErr = core, err
}

func (c *ChatService) svc() (*service.Service, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.core == nil {
		return nil, errNotReady
	}
	return c.core.Service, nil
}

// ServiceShutdown stops MCP servers and closes the database.
func (c *ChatService) ServiceShutdown() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.core.Close()
	return nil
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
func (c *ChatService) Status() Status {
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
func (c *ChatService) SetAPIKey(key string) (Status, error) {
	if _, err := c.svc(); err == nil {
		return c.Status(), errors.New("already running")
	}
	if err := app.SaveAPIKey(key); err != nil {
		return c.Status(), err
	}
	c.start(context.Background())
	return c.Status(), nil
}

// CreateChannel adds a channel. defaultAgent may be empty.
func (c *ChatService) CreateChannel(name, defaultAgent string) (service.Channel, error) {
	s, err := c.svc()
	if err != nil {
		return service.Channel{}, err
	}
	return s.CreateChannel(name, defaultAgent)
}

// History returns the recent top-level messages of a channel.
func (c *ChatService) History(channelID string) ([]service.Message, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.History(channelID)
}

// Thread returns a thread's root message and replies.
func (c *ChatService) Thread(rootID string) ([]service.Message, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.Thread(rootID)
}

// Send posts a message to a channel, or to a thread when threadRootID is
// set. Replies arrive as events.
func (c *ChatService) Send(channelID, threadRootID, text string) (service.SendResult, error) {
	s, err := c.svc()
	if err != nil {
		return service.SendResult{}, err
	}
	return s.Send(channelID, threadRootID, text)
}

// Cancel stops a running agent.
func (c *ChatService) Cancel(runID string) {
	if s, err := c.svc(); err == nil {
		s.Cancel(runID)
	}
}

// SaveAgent creates (isNew) or updates an agent.
func (c *ChatService) SaveAgent(a agent.Agent, isNew bool) (agent.Agent, error) {
	s, err := c.svc()
	if err != nil {
		return a, err
	}
	return s.SaveAgent(a, isNew)
}

// DeleteAgent removes an agent (its old messages stay).
func (c *ChatService) DeleteAgent(handle string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.DeleteAgent(handle)
}

// ResolveApproval answers a tool approval card.
func (c *ChatService) ResolveApproval(id string, allow, always bool) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.ResolveApproval(id, allow, always)
}

// Models lists OpenRouter models that support tools, for the model picker.
func (c *ChatService) Models() ([]app.ModelOption, error) {
	c.mu.Lock()
	core := c.core
	c.mu.Unlock()
	if core == nil {
		return nil, errNotReady
	}
	return core.Models(context.Background())
}

// DefaultModel is pre-filled for new agents.
func (c *ChatService) DefaultModel() string { return config.DefaultModel() }

// Usage summarises tokens and cost for the Usage view.
func (c *ChatService) Usage() (service.UsageReport, error) {
	s, err := c.svc()
	if err != nil {
		return service.UsageReport{}, err
	}
	return s.Usage(time.Now())
}

// Search finds messages in all channels and threads.
func (c *ChatService) Search(query string) ([]service.Message, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.Search(query)
}

// Notes returns an agent's saved notes.
func (c *ChatService) Notes(handle string) ([]store.Note, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.Notes(handle)
}

// AddNote saves a note for an agent.
func (c *ChatService) AddNote(handle, text string) (store.Note, error) {
	s, err := c.svc()
	if err != nil {
		return store.Note{}, err
	}
	return s.AddNote(handle, text)
}

// DeleteNote removes one of an agent's notes.
func (c *ChatService) DeleteNote(handle, id string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.DeleteNote(handle, id)
}

// ExportAgents returns all agents as JSON.
func (c *ChatService) ExportAgents() (string, error) {
	s, err := c.svc()
	if err != nil {
		return "", err
	}
	return s.ExportAgents()
}

// ImportAgents creates or updates agents from JSON.
func (c *ChatService) ImportAgents(data string) (int, error) {
	s, err := c.svc()
	if err != nil {
		return 0, err
	}
	return s.ImportAgents(data)
}

// Routines lists scheduled routines.
func (c *ChatService) Routines() ([]service.Routine, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.Routines()
}

// SaveRoutine creates (empty ID) or updates a routine.
func (c *ChatService) SaveRoutine(r service.Routine) (service.Routine, error) {
	s, err := c.svc()
	if err != nil {
		return r, err
	}
	return s.SaveRoutine(r)
}

// DeleteRoutine removes a routine.
func (c *ChatService) DeleteRoutine(id string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.DeleteRoutine(id)
}

// RunRoutine runs a routine now.
func (c *ChatService) RunRoutine(id string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.RunRoutine(id)
}

// Documents lists an agent's knowledge files.
func (c *ChatService) Documents(handle string) ([]store.Document, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.Documents(handle)
}

// AddDocument saves a text file as knowledge for an agent.
func (c *ChatService) AddDocument(handle, name, text string) (store.Document, error) {
	s, err := c.svc()
	if err != nil {
		return store.Document{}, err
	}
	return s.AddDocument(handle, name, text)
}

// DeleteDocument removes a knowledge file.
func (c *ChatService) DeleteDocument(id string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.DeleteDocument(id)
}

func (c *ChatService) appCore() (*app.App, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.core == nil {
		return nil, errNotReady
	}
	return c.core, nil
}

// Webhook returns the webhook settings and token.
func (c *ChatService) Webhook() (app.WebhookStatus, error) {
	a, err := c.appCore()
	if err != nil {
		return app.WebhookStatus{}, err
	}
	return a.Webhook(), nil
}

// SetWebhook turns the local webhook on or off.
func (c *ChatService) SetWebhook(enabled bool, port int) (app.WebhookStatus, error) {
	a, err := c.appCore()
	if err != nil {
		return app.WebhookStatus{}, err
	}
	return a.SetWebhook(enabled, port)
}

// RegenerateWebhookToken replaces the webhook token.
func (c *ChatService) RegenerateWebhookToken() (app.WebhookStatus, error) {
	a, err := c.appCore()
	if err != nil {
		return app.WebhookStatus{}, err
	}
	return a.RegenerateWebhookToken()
}
