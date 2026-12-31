package app

// Claude models with the user's own Anthropic API key (Settings → Models →
// Claude). The key lives in the secrets store like the OpenRouter key and
// is never sent back to an app. Gotong never signs in to a Claude account.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/secrets"
)

// ClaudeStatus says whether Claude models are on (never the key).
type ClaudeStatus struct {
	HasKey bool `json:"hasKey"`
	// Models is how many Claude models the key can use (0 when unknown).
	Models int    `json:"models"`
	Error  string `json:"error,omitempty"` // the model list failed (bad key, no network)
}

// anthropicKey reads the saved Anthropic key ("" when none).
func anthropicKey() (string, error) {
	k, err := Keychain.Get(config.AnthropicKeySecret)
	if errors.Is(err, secrets.ErrNotFound) {
		return "", nil
	}
	return strings.TrimSpace(k), err
}

// HasAnthropicKey reports whether an Anthropic key is saved. It works
// before the agents have started.
func HasAnthropicKey() bool {
	k, _ := anthropicKey()
	return k != ""
}

// CheckAnthropicKey rejects what can't be an Anthropic key.
func CheckAnthropicKey(key string) (string, error) {
	key, err := CheckKey(key)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(key, "sk-ant-") {
		return "", errors.New("an Anthropic API key starts with sk-ant-: make one in the Claude Console, under API keys")
	}
	return key, nil
}

// SaveAnthropicKey checks key with Anthropic, then saves it ("" removes
// it). It works before the agents have started; a running App also calls
// useAnthropicKey (SetAnthropicKey does both).
func SaveAnthropicKey(ctx context.Context, key string) error {
	if strings.TrimSpace(key) == "" {
		err := Keychain.Delete(config.AnthropicKeySecret)
		if errors.Is(err, secrets.ErrNotFound) {
			return nil
		}
		return err
	}
	key, err := CheckAnthropicKey(key)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	probe := &llm.Client{AnthropicURL: anthropicURL()}
	if err := probe.CheckAnthropicKey(ctx, key); err != nil {
		return fmt.Errorf("Anthropic did not accept the key: %w", err)
	}
	return Keychain.Set(config.AnthropicKeySecret, key)
}

// SetAnthropicKey saves (or with "" removes) the Anthropic key and uses
// it for the next model calls, without a restart.
func (a *App) SetAnthropicKey(ctx context.Context, key string) (ClaudeStatus, error) {
	if err := SaveAnthropicKey(ctx, key); err != nil {
		return a.ClaudeStatus(ctx), err
	}
	a.useAnthropicKey()
	return a.ClaudeStatus(ctx), nil
}

// useAnthropicKey loads the saved key into the model client.
func (a *App) useAnthropicKey() {
	k, _ := anthropicKey()
	a.LLM.SetAnthropicKey(k)
	a.modelsMu.Lock()
	a.claudeModels, a.claudeAt, a.claudeErr = nil, time.Time{}, nil
	a.modelsMu.Unlock()
}

// ClaudeStatus reports the Claude setup.
func (a *App) ClaudeStatus(ctx context.Context) ClaudeStatus {
	st := ClaudeStatus{HasKey: a.LLM.HasAnthropicKey()}
	if !st.HasKey {
		return st
	}
	ms, err := a.claudeOptions(ctx)
	if err != nil {
		st.Error = err.Error()
	}
	st.Models = len(ms)
	return st
}

// claudeOptions lists the Claude models for the picker (cached for an
// hour; nil without a key).
func (a *App) claudeOptions(ctx context.Context) ([]ModelOption, error) {
	if !a.LLM.HasAnthropicKey() {
		return nil, nil
	}
	a.modelsMu.Lock()
	defer a.modelsMu.Unlock()
	if a.claudeModels != nil && time.Since(a.claudeAt) < time.Hour {
		return a.claudeModels, nil
	}
	if a.claudeErr != nil && time.Since(a.claudeAt) < time.Minute {
		return nil, a.claudeErr // don't ask again on every picker open
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	ms, err := a.LLM.ListClaudeModels(ctx)
	a.claudeAt = time.Now()
	if err != nil {
		a.claudeErr = err
		return nil, err
	}
	out := make([]ModelOption, 0, len(ms))
	for _, m := range ms {
		out = append(out, ModelOption{
			ID: m.ID, Name: m.Name, ContextLength: m.ContextLength,
			PromptPerM: m.Price.Input, CompletionPerM: m.Price.Output,
			Images: true, PDFs: true, Thinks: true,
		})
	}
	a.claudeModels, a.claudeErr = out, nil
	return out, nil
}

// anthropicURL is the Anthropic API root: GOTONG_ANTHROPIC_URL in tests,
// else Anthropic's own.
func anthropicURL() string { return strings.TrimSpace(os.Getenv("GOTONG_ANTHROPIC_URL")) }
