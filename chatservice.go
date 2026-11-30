package main

import (
	"context"
	"errors"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/app"
	"github.com/aslamabdurrohim/gotong/core/service"
)

// conversationID: Phase 0 has a single conversation. Phase 1 adds channels.
const conversationID = "main"

// ChatService is bound to the frontend. Its exported methods can be called
// from JavaScript as "main.ChatService.<Method>".
type ChatService struct {
	wails    *application.App
	core     *app.App
	startErr string
}

// ServiceStartup runs when the app starts. A startup error (e.g. missing
// API key) is shown in the UI instead of crashing the app.
func (c *ChatService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	emit := service.EmitterFunc(func(event string, data any) {
		c.wails.Event.Emit(event, data)
	})
	core, err := app.Start(ctx, emit)
	if err != nil {
		c.startErr = err.Error()
		return nil
	}
	c.core = core
	return nil
}

// ServiceShutdown stops MCP servers.
func (c *ChatService) ServiceShutdown() error {
	c.core.Close()
	return nil
}

// Status is everything the UI needs on load.
type Status struct {
	Ready   bool              `json:"ready"`
	Error   string            `json:"error,omitempty"`
	Info    app.Info          `json:"info"`
	Agents  []agent.Agent     `json:"agents"`
	History []service.Message `json:"history"`
}

// Status returns the startup state, agents, tools and chat history.
func (c *ChatService) Status() Status {
	if c.core == nil {
		return Status{Error: c.startErr}
	}
	return Status{
		Ready:   true,
		Info:    c.core.Info,
		Agents:  c.core.Service.Agents(),
		History: c.core.Service.History(conversationID),
	}
}

// Send posts a message; replies arrive as events.
func (c *ChatService) Send(text string) (service.SendResult, error) {
	if c.core == nil {
		return service.SendResult{}, errors.New("not ready: " + c.startErr)
	}
	return c.core.Service.Send(conversationID, text)
}

// Cancel stops a running agent.
func (c *ChatService) Cancel(runID string) {
	if c.core != nil {
		c.core.Service.Cancel(runID)
	}
}
