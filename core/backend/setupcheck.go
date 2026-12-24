package backend

import (
	"context"
	"time"

	"github.com/aslamabdurrohim/gotong/core/app"
)

// SetupCheck checks the key, the models, the agents, the local model
// servers, MCP servers, Telegram bots and backups, and says how to fix
// what is wrong. It takes a few seconds (it asks OpenRouter).
func (c *Backend) SetupCheck() ([]app.SetupCheck, error) {
	a, err := c.appCore()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	return a.RunSetupCheck(ctx), nil
}
