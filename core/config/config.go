// Package config finds and loads Gotong's settings files.
//
// Files live in the OS config folder:
//   - macOS:   ~/Library/Application Support/gotong/
//   - Windows: %AppData%\gotong\
//   - Linux:   ~/.config/gotong/
//
// agents.json    – list of agents (optional; defaults are used if missing)
// openrouter.key – the OpenRouter key, if entered in the app
// mcp.json     – {"mcpServers": {...}} (optional)
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/agent"
)

// FallbackModel is used when neither the agent nor GOTONG_MODEL sets one.
// Check it still exists with `go run ./cmd/gotong-cli -models`.
const FallbackModel = "openai/gpt-4o-mini"

// Dir returns (and creates) the Gotong config folder.
func Dir() (string, error) {
	if d := os.Getenv("GOTONG_HOME"); d != "" {
		return d, os.MkdirAll(d, 0o700)
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	d := filepath.Join(base, "gotong")
	return d, os.MkdirAll(d, 0o700)
}

// DefaultModel returns GOTONG_MODEL or FallbackModel.
func DefaultModel() string {
	if m := os.Getenv("GOTONG_MODEL"); m != "" {
		return m
	}
	return FallbackModel
}

// AgentsFile is the shape of agents.json.
type AgentsFile struct {
	Default string        `json:"default"` // handle that answers messages without @mentions
	Agents  []agent.Agent `json:"agents"`
}

// DefaultAgents is used when agents.json does not exist.
func DefaultAgents() AgentsFile {
	return AgentsFile{
		Default: "assistant",
		Agents: []agent.Agent{
			{
				ID: "assistant", Handle: "assistant", Name: "Assistant",
				SystemPrompt: "You are a helpful assistant. Use tools when they help. Be concise.",
				UseTools:     true,
			},
			{
				ID: "writer", Handle: "writer", Name: "Writer",
				SystemPrompt: "You turn notes and facts from the chat into clear, simple English. " +
					"Short sentences, no jargon. You do not call tools.",
			},
		},
	}
}

// LoadAgents reads agents.json from dir, or returns the defaults. Agents
// without a model get DefaultModel().
func LoadAgents(dir string) (AgentsFile, error) {
	af := DefaultAgents()
	b, err := os.ReadFile(filepath.Join(dir, "agents.json"))
	switch {
	case os.IsNotExist(err):
	case err != nil:
		return af, err
	default:
		af = AgentsFile{}
		if err := json.Unmarshal(b, &af); err != nil {
			return af, fmt.Errorf("parse agents.json: %w", err)
		}
	}
	for i := range af.Agents {
		if af.Agents[i].Model == "" {
			af.Agents[i].Model = DefaultModel()
		}
	}
	return af, nil
}

// ErrNoAPIKey means no OpenRouter key was found.
var ErrNoAPIKey = errors.New("no OpenRouter API key: set OPENROUTER_API_KEY or enter it in the app")

const keyFileName = "openrouter.key"

// LoadAPIKey returns OPENROUTER_API_KEY if set, otherwise the key saved in
// the config folder. Phase 1 moves the saved key to the OS keychain.
func LoadAPIKey(dir string) (string, error) {
	if k := strings.TrimSpace(os.Getenv("OPENROUTER_API_KEY")); k != "" {
		return k, nil
	}
	b, err := os.ReadFile(filepath.Join(dir, keyFileName))
	if os.IsNotExist(err) {
		return "", ErrNoAPIKey
	}
	if err != nil {
		return "", err
	}
	k := strings.TrimSpace(string(b))
	if k == "" {
		return "", ErrNoAPIKey
	}
	return k, nil
}

// SaveAPIKey stores the key in the config folder, readable only by the user.
func SaveAPIKey(dir, key string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("the key is empty")
	}
	return os.WriteFile(filepath.Join(dir, keyFileName), []byte(key+"\n"), 0o600)
}
