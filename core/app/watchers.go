package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// watchCheck calls a watcher's tool through the same MCP connections the
// agents use. Only tools of connected apps: never Gotong's built-in tools
// (the service refuses builtin__ names when a watcher is saved).
func (a *App) watchCheck(ctx context.Context, tool string, args json.RawMessage) (string, error) {
	if strings.HasPrefix(tool, "builtin__") {
		return "", errors.New("watchers can't use Gotong's built-in tools")
	}
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	res, err := a.host.Call(ctx, tool, args)
	if err != nil {
		return "", err
	}
	if res.IsError {
		msg := strings.TrimSpace(res.Text)
		if len(msg) > 300 {
			msg = msg[:300] + "…"
		}
		return "", errors.New("the tool said: " + msg)
	}
	return res.Text, nil
}
