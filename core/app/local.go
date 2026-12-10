package app

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/llm"
)

// LocalModels is the local model server setting and what it offers.
type LocalModels struct {
	URL    string   `json:"url"`             // "" = off
	Models []string `json:"models"`          // IDs to use, e.g. "local/llama3.2"
	Error  string   `json:"error,omitempty"` // the server could not be reached
	// Contexts: tokens of context of the models the server has loaded now
	// (Ollama only; empty for other servers or before a model is used).
	Contexts map[string]int `json:"contexts,omitempty"`
	// SmallContext lists loaded models with less context than agents with
	// tools need (SmallContextTokens).
	SmallContext []string `json:"smallContext,omitempty"`
}

// SmallContextTokens: below this, the instructions, tool list and recent
// messages of an agent with tools may not fit, and Ollama silently drops
// the start of the conversation.
const SmallContextTokens = 16000

// LocalModels returns the setting and asks the server for its models.
func (a *App) LocalModels(ctx context.Context) LocalModels {
	out := LocalModels{URL: a.LLM.LocalURL(), Models: []string{}}
	if out.URL == "" {
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ms, err := a.LLM.ListLocalModels(ctx)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	for _, m := range ms {
		out.Models = append(out.Models, m.ID)
	}
	if ctxs, err := a.LLM.LocalContexts(ctx); err == nil && len(ctxs) > 0 {
		out.Contexts = ctxs
		for _, id := range out.Models {
			if n, ok := ctxs[id]; ok && n < SmallContextTokens {
				out.SmallContext = append(out.SmallContext, id)
			}
		}
	}
	return out
}

// SetLocalModels saves the local server's address ("" turns local models
// off) and reports what the server offers.
func (a *App) SetLocalModels(ctx context.Context, raw string) (LocalModels, error) {
	raw, err := CheckLocalURL(raw)
	if err != nil {
		return a.LocalModels(ctx), err
	}
	a.settingsMu.Lock()
	if fresh, err := config.LoadSettings(a.dir); err == nil {
		a.settings = fresh
	}
	a.settings.LocalModelsURL = raw
	err = config.SaveSettings(a.dir, a.settings)
	a.settingsMu.Unlock()
	if err != nil {
		return a.LocalModels(ctx), err
	}
	a.LLM.SetLocalURL(raw)
	return a.LocalModels(ctx), nil
}

// localOptions lists the local models for the model picker (none when the
// server is off or can't be reached; Settings shows why).
func (a *App) localOptions(ctx context.Context) []ModelOption {
	if a.LLM.LocalURL() == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	ms, err := a.LLM.ListLocalModels(ctx)
	if err != nil {
		return nil
	}
	out := make([]ModelOption, 0, len(ms))
	for _, m := range ms {
		out = append(out, ModelOption{ID: m.ID, Name: strings.TrimPrefix(m.ID, llm.LocalPrefix) + " (local, free)", ContextLength: m.ContextLength})
	}
	return out
}

// CheckLocalURL tidies and checks a local model server address ("" is
// allowed: local models off).
func CheckLocalURL(raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw != "" {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
			return "", errors.New("use an address like http://127.0.0.1:11434/v1")
		}
	}
	return raw, nil
}

// SaveLocalURL stores the local model server address in the settings file
// of dir, for a server that is not running its agents yet (no key).
func SaveLocalURL(dir, raw string) (string, error) {
	raw, err := CheckLocalURL(raw)
	if err != nil {
		return "", err
	}
	s, err := config.LoadSettings(dir)
	if err != nil {
		return "", err
	}
	s.LocalModelsURL = raw
	return raw, config.SaveSettings(dir, s)
}
