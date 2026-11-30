// Package config finds and loads Gotong's settings files.
//
// Files live in the OS config folder:
//   - macOS:   ~/Library/Application Support/gotong/
//   - Windows: %AppData%\gotong\
//   - Linux:   ~/.config/gotong/
//
// agents.json  – list of agents (optional; defaults are used if missing)
// mcp.json     – {"mcpServers": {...}} (optional)
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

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
