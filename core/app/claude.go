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

// SetAnthropicKey saves (or with "" removes) the key of the first
// Anthropic connection and uses it for the next model calls, without a
// restart.
func (a *App) SetAnthropicKey(ctx context.Context, key string) (ClaudeStatus, error) {
	if err := SaveAnthropicKey(ctx, key); err != nil {
		return a.ClaudeStatus(ctx), err
	}
	a.applyProviders()
	return a.ClaudeStatus(ctx), nil
}

// ClaudeStatus reports the first Anthropic connection's setup.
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

// claudeOptions lists the models of the Anthropic connection that serves
// claude/… (nil without one).
func (a *App) claudeOptions(ctx context.Context) ([]ModelOption, error) {
	c, ok := defaultConn(providerConns(a.dir), llm.ProviderAnthropic)
	if !ok || !a.LLM.HasAnthropicKey() {
		return nil, nil
	}
	ms, err := a.claudeOptionsOn(ctx, c.ID)
	if c.ID != llm.ProviderAnthropic { // claude/… IDs, as the setup check and old apps expect
		for i := range ms {
			_, _, rest, _ := llm.SplitConn(ms[i].ID)
			ms[i].ID = llm.ClaudePrefix + rest
		}
	}
	return ms, err
}

// connList is one connection's cached model list.
type connList struct {
	opts []ModelOption
	at   time.Time
	err  error
}

// cachedConnOptions keeps a connection's model list for an hour (a
// failure for a minute, so the picker doesn't ask on every opening).
func (a *App) cachedConnOptions(conn string, fetch func() ([]ModelOption, error)) ([]ModelOption, error) {
	a.modelsMu.Lock()
	defer a.modelsMu.Unlock()
	if a.connModels == nil {
		a.connModels = map[string]connList{}
	}
	l := a.connModels[conn]
	if l.err == nil && l.opts != nil && time.Since(l.at) < time.Hour {
		return append([]ModelOption(nil), l.opts...), nil
	}
	if l.err != nil && time.Since(l.at) < time.Minute {
		return nil, l.err
	}
	opts, err := fetch()
	l = connList{opts: opts, at: time.Now(), err: err}
	if err == nil && l.opts == nil {
		l.opts = []ModelOption{}
	}
	a.connModels[conn] = l
	if err != nil {
		return nil, err
	}
	return append([]ModelOption(nil), l.opts...), nil
}

// claudeOptionsOn lists an Anthropic connection's models for the picker.
func (a *App) claudeOptionsOn(ctx context.Context, conn string) ([]ModelOption, error) {
	return a.cachedConnOptions(conn, func() ([]ModelOption, error) {
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		ms, err := a.LLM.ListClaudeModelsOn(ctx, conn)
		if err != nil {
			return nil, err
		}
		opts := make([]ModelOption, 0, len(ms))
		for _, m := range ms {
			opts = append(opts, ModelOption{
				ID: m.ID, Name: m.Name, ContextLength: m.ContextLength,
				PromptPerM: m.Price.Input, CompletionPerM: m.Price.Output,
				Images: true, PDFs: true, Thinks: true,
			})
		}
		return opts, nil
	})
}

// anthropicURL is the Anthropic API root: GOTONG_ANTHROPIC_URL in tests,
// else Anthropic's own.
func anthropicURL() string { return strings.TrimSpace(os.Getenv("GOTONG_ANTHROPIC_URL")) }
