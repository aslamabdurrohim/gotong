package main

import (
	"context"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/aslamabdurrohim/gotong/core/backend"
	"github.com/aslamabdurrohim/gotong/core/service"
)

// ChatService is bound to the frontend. Its exported methods (most come from
// the embedded backend.Backend) can be called from JavaScript as
// "main.ChatService.<Method>".
type ChatService struct {
	*backend.Backend
	wails *application.App
}

// ServiceStartup runs when the app starts. A startup error (e.g. no API
// key yet) is shown in the UI instead of crashing the app.
func (c *ChatService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	c.Backend.Start(ctx, service.EmitterFunc(func(event string, data any) {
		c.wails.Event.Emit(event, data)
	}))
	return nil
}

// ServiceShutdown stops MCP servers and closes the database.
func (c *ChatService) ServiceShutdown() error {
	c.Backend.Close()
	return nil
}
