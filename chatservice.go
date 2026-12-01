package main

import (
	"context"
	"errors"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/app"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/service"
)

// conversationID: Phase 0 has a single conversation. Phase 1 adds channels.
const conversationID = "main"

// ChatService is bound to the frontend. Its exported methods can be called
// from JavaScript as "main.ChatService.<Method>".
type ChatService struct {
	wails *application.App

	mu       sync.Mutex
	core     *app.App
	startErr error
}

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

func (c *ChatService) current() *app.App {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.core
}

// ServiceShutdown stops MCP servers.
func (c *ChatService) ServiceShutdown() error {
	c.current().Close()
	return nil
}

// Status is everything the UI needs on load.
type Status struct {
	Ready    bool              `json:"ready"`
	NeedsKey bool              `json:"needsKey"` // ask the user for an OpenRouter key
	Error    string            `json:"error,omitempty"`
	Info     app.Info          `json:"info"`
	Agents   []agent.Agent     `json:"agents"`
	History  []service.Message `json:"history"`
}

// Status returns the startup state, agents, tools and chat history.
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
	return Status{
		Ready:   true,
		Info:    core.Info,
		Agents:  core.Service.Agents(),
		History: core.Service.History(conversationID),
	}
}

// SetAPIKey saves the OpenRouter key in the config folder and starts the
// core. Only works before the core has started.
func (c *ChatService) SetAPIKey(key string) (Status, error) {
	if c.current() != nil {
		return c.Status(), errors.New("already running; to change the key, edit the key file in the config folder and restart")
	}
	dir, err := config.Dir()
	if err != nil {
		return c.Status(), err
	}
	if err := config.SaveAPIKey(dir, key); err != nil {
		return c.Status(), err
	}
	c.start(context.Background())
	return c.Status(), nil
}

// Send posts a message; replies arrive as events.
func (c *ChatService) Send(text string) (service.SendResult, error) {
	core := c.current()
	if core == nil {
		return service.SendResult{}, errors.New("not ready")
	}
	return core.Service.Send(conversationID, text)
}

// Cancel stops a running agent.
func (c *ChatService) Cancel(runID string) {
	if core := c.current(); core != nil {
		core.Service.Cancel(runID)
	}
}
