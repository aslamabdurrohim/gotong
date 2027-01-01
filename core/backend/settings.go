// RPC methods for the server's settings: keys, web search, PDF reader, local
// models, MCP servers, push notifications and the health check.

package backend

import (
	"context"
	"errors"

	"github.com/aslamabdurrohim/gotong/core/app"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/doctor"
	"github.com/aslamabdurrohim/gotong/core/mcphost"
	"github.com/aslamabdurrohim/gotong/core/push"
)

// WebStatus reports the web search setup and this month's searches.
func (c *Backend) WebStatus() (app.WebStatus, error) {
	a, err := c.appCore()
	if err != nil {
		return app.WebStatus{}, err
	}
	return a.WebStatus(), nil
}

// SetTavilyKey saves the Tavily key; an empty key removes it. Not callable
// over the network: on a server use "gotong-server set-tavily-key".
func (c *Backend) SetTavilyKey(key string) (app.WebStatus, error) {
	a, err := c.appCore()
	if err != nil {
		return app.WebStatus{}, err
	}
	return a.SetTavilyKey(key)
}

// Keys says which keys are set on the server: only yes or no, never a key
// or part of one. Callable over the network, so the apps can show it.
func (c *Backend) Keys() app.KeyStatus {
	return c.KeyStatus()
}

// SaveOpenRouterKey sets or replaces the OpenRouter key from an app. A
// paired device is the owner (it can already add MCP servers, which run
// programs here), so it may set the key; it can never read it back. When
// the agents were waiting for a key, this starts them.
func (c *Backend) SaveOpenRouterKey(key string) (Status, error) {
	if c.KeyStatus().OpenRouterFromEnv {
		return c.Status(), errors.New("the server gets its OpenRouter key from the OPENROUTER_API_KEY environment variable: change it there and restart the server")
	}
	return c.SetOpenRouterKey(key)
}

// ClaudeStatus says whether Claude models (with the user's Anthropic API
// key) are on, and how many models the key can use. Never the key.
func (c *Backend) ClaudeStatus() app.ClaudeStatus {
	if a, err := c.appCore(); err == nil {
		return a.ClaudeStatus(context.Background())
	}
	return app.ClaudeStatus{HasKey: app.HasAnthropicKey()}
}

// SaveAnthropicKey checks the Anthropic API key with Anthropic and saves
// it; an empty key removes it. Like the OpenRouter key, a paired device
// may set it but never read it back. On a new server that waits for its
// OpenRouter key, this starts the agents (they can use Claude models).
func (c *Backend) SaveAnthropicKey(key string) (app.ClaudeStatus, error) {
	if a, err := c.appCore(); err == nil {
		return a.SetAnthropicKey(context.Background(), key)
	}
	if err := app.SaveAnthropicKey(context.Background(), key); err != nil {
		return c.ClaudeStatus(), err
	}
	if app.HasAnthropicKey() {
		c.mu.Lock()
		emit := c.emit
		c.mu.Unlock()
		c.Start(context.Background(), emit)
	}
	return c.ClaudeStatus(), nil
}

// SaveLocalModelsURL sets the local model server's address from an app.
// It is for a new server that waits for its OpenRouter key: with only
// local models (local/…), the agents start without one. On a running
// server it does the same as SetLocalModels.
func (c *Backend) SaveLocalModelsURL(url string) (Status, error) {
	return c.SetLocalModelsURL(url)
}

// SaveTavilyKey sets the Tavily (web search) key from an app; an empty key
// removes it. Works before the agents have started, too.
func (c *Backend) SaveTavilyKey(key string) (app.KeyStatus, error) {
	if c.KeyStatus().TavilyFromEnv {
		return c.KeyStatus(), errors.New("the server gets its Tavily key from the TAVILY_API_KEY environment variable: change it there and restart the server")
	}
	if a, err := c.appCore(); err == nil {
		_, err := a.SetTavilyKey(key)
		return c.KeyStatus(), err
	}
	err := app.SaveTavilyKey(key)
	return c.KeyStatus(), err
}

// TestWebSearch runs one real search to check the key.
func (c *Backend) TestWebSearch() (string, error) {
	a, err := c.appCore()
	if err != nil {
		return "", err
	}
	return a.TestWebSearch(context.Background())
}

// SetWebReadModel sets the model read_page uses for long pages.
func (c *Backend) SetWebReadModel(model string) (app.WebStatus, error) {
	a, err := c.appCore()
	if err != nil {
		return app.WebStatus{}, err
	}
	return a.SetWebReadModel(model)
}

// PDFReader returns how PDFs are read for models that can't read them.
func (c *Backend) PDFReader() (app.PDFReaderStatus, error) {
	a, err := c.appCore()
	if err != nil {
		return app.PDFReaderStatus{}, err
	}
	return a.PDFReader(), nil
}

// SetPDFReader sets it: mode "" (free reader), "ocr" or "model" (with a
// model that reads PDFs).
func (c *Backend) SetPDFReader(mode, model string) (app.PDFReaderStatus, error) {
	a, err := c.appCore()
	if err != nil {
		return app.PDFReaderStatus{}, err
	}
	return a.SetPDFReader(mode, model)
}

// Health lists the problems the server finds in itself (the doctor
// checks, plus MCP servers that failed): the app shows a notice with
// Diagnose. Empty when all is well.
func (c *Backend) Health() ([]doctor.Finding, error) {
	a, err := c.appCore()
	if err != nil {
		return nil, err
	}
	return a.Health(), nil
}

// PushStatus says whether the device with this push endpoint gets
// notifications, with the server's public key for subscribing.
func (c *Backend) PushStatus(endpoint string) (app.PushStatus, error) {
	a, err := c.appCore()
	if err != nil {
		return app.PushStatus{}, err
	}
	return a.PushStatus(endpoint)
}

// PushSubscribe turns notifications on for a device (web app).
func (c *Backend) PushSubscribe(sub push.Subscription, name string, asks, replies bool) (app.PushStatus, error) {
	a, err := c.appCore()
	if err != nil {
		return app.PushStatus{}, err
	}
	return a.PushSubscribe(sub, name, asks, replies)
}

// PushUnsubscribe turns notifications off for a device.
func (c *Backend) PushUnsubscribe(endpoint string) error {
	a, err := c.appCore()
	if err != nil {
		return err
	}
	return a.PushUnsubscribe(endpoint)
}

// SetViewing tells the server which channel a window shows ("" when it is
// hidden), so you get no notifications for the conversation on screen.
func (c *Backend) SetViewing(viewer, channelID, threadRootID string) error {
	a, err := c.appCore()
	if err != nil {
		return err
	}
	a.SetViewing(viewer, channelID, threadRootID)
	return nil
}

// PushTest sends a test notification to a device.
func (c *Backend) PushTest(endpoint string) error {
	a, err := c.appCore()
	if err != nil {
		return err
	}
	return a.PushTest(endpoint)
}

// LocalModels returns the local model server's address and its models.
func (c *Backend) LocalModels() (app.LocalModels, error) {
	a, err := c.appCore()
	if err != nil {
		return app.LocalModels{}, err
	}
	return a.LocalModels(context.Background()), nil
}

// SetLocalModels sets the local model server's address ("" = off).
func (c *Backend) SetLocalModels(url string) (app.LocalModels, error) {
	a, err := c.appCore()
	if err != nil {
		return app.LocalModels{}, err
	}
	return a.SetLocalModels(context.Background(), url)
}

// SetLocalServers sets all local model servers: the first one (no name;
// its models are local/…) and others with a short name (local@name/…).
func (c *Backend) SetLocalServers(servers []config.LocalServer) (app.LocalModels, error) {
	a, err := c.appCore()
	if err != nil {
		return app.LocalModels{}, err
	}
	return a.SetLocalServers(context.Background(), servers)
}

// MCPServers lists the MCP servers in mcp.json with their status and tools.
func (c *Backend) MCPServers() ([]app.MCPServer, error) {
	core, err := c.appCore()
	if err != nil {
		return nil, err
	}
	return core.MCPServers()
}

// SaveMCPServer adds (isNew) or changes an MCP server and connects it.
func (c *Backend) SaveMCPServer(name string, cfg mcphost.ServerConfig, isNew bool) (app.MCPServer, error) {
	core, err := c.appCore()
	if err != nil {
		return app.MCPServer{}, err
	}
	return core.SaveMCPServer(name, cfg, isNew)
}

// RestartMCPServer reconnects an MCP server.
func (c *Backend) RestartMCPServer(name string) (app.MCPServer, error) {
	core, err := c.appCore()
	if err != nil {
		return app.MCPServer{}, err
	}
	return core.RestartMCPServer(name)
}

// DeleteMCPServer stops an MCP server and removes it from mcp.json.
func (c *Backend) DeleteMCPServer(name string) error {
	core, err := c.appCore()
	if err != nil {
		return err
	}
	return core.DeleteMCPServer(name)
}
