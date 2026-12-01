// Package app wires the core together (config → keychain → database →
// LLM client → tools → agent runner → service). Both the CLI and the desktop shell call Start,
// so they always behave the same.
package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/mcphost"
	"github.com/aslamabdurrohim/gotong/core/secrets"
	"github.com/aslamabdurrohim/gotong/core/secrets/oskeyring"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store/sqlitestore"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// Info describes what was started, for display in the UI.
type Info struct {
	ConfigDir  string            `json:"configDir"`
	MCPServers []string          `json:"mcpServers"`
	MCPErrors  map[string]string `json:"mcpErrors"`
	Tools      []string          `json:"tools"`
}

// App is a running core.
type App struct {
	Service *service.Service
	LLM     *llm.Client
	Info    Info
	pool    *mcphost.Pool
	db      *sqlitestore.DB
}

// Keychain is where Gotong keeps secrets such as the OpenRouter key.
var Keychain secrets.Store = oskeyring.Keyring{Service: "gotong"}

// SaveAPIKey stores the OpenRouter key (in the keychain when possible).
func SaveAPIKey(key string) error {
	dir, err := config.Dir()
	if err != nil {
		return err
	}
	return config.SaveAPIKey(dir, Keychain, key)
}

// Start builds everything. The OpenRouter key comes from OPENROUTER_API_KEY
// or the keychain; without one, Start returns config.ErrNoAPIKey so the UI
// can ask for it.
func Start(ctx context.Context, emit service.Emitter) (*App, error) {
	dir, err := config.Dir()
	if err != nil {
		return nil, fmt.Errorf("config dir: %w", err)
	}
	key, err := config.LoadAPIKey(dir, Keychain)
	if err != nil {
		return nil, err
	}
	agentsFile, err := config.LoadAgents(dir)
	if err != nil {
		return nil, err
	}
	mcpCfg, err := mcphost.LoadConfig(filepath.Join(dir, "mcp.json"))
	if err != nil {
		return nil, err
	}

	// OPENROUTER_BASE_URL is optional (tests, or another OpenAI-compatible gateway).
	client := &llm.Client{APIKey: key, BaseURL: os.Getenv("OPENROUTER_BASE_URL"), AppTitle: "Gotong"}

	host := tools.NewMulti()
	host.Add("builtin", tools.Builtins())
	pool := mcphost.Start(ctx, mcpCfg, 20*time.Second)
	pool.AddTo(host)

	info := Info{ConfigDir: dir, MCPServers: pool.Names(), MCPErrors: map[string]string{}}
	for name, e := range pool.Errors {
		info.MCPErrors[name] = e.Error()
	}
	ts, err := host.List(ctx) // also builds the name → server routing table
	if err != nil {
		info.MCPErrors["(list)"] = err.Error()
	}
	for _, t := range ts {
		info.Tools = append(info.Tools, t.Name)
	}

	db, err := sqlitestore.Open(config.DBPath(dir))
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("open database: %w", err)
	}
	runner := &agent.Runner{LLM: client, Tools: host}
	svc, err := service.New(runner, db, agentsFile.Agents, agentsFile.Default, emit)
	if err != nil {
		pool.Close()
		db.Close()
		return nil, err
	}
	return &App{Service: svc, LLM: client, Info: info, pool: pool, db: db}, nil
}

// Close stops MCP servers and closes the database.
func (a *App) Close() {
	if a == nil {
		return
	}
	if a.pool != nil {
		a.pool.Close()
	}
	if a.db != nil {
		a.db.Close()
	}
}
