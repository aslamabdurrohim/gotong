package backend

import (
	"context"
	"errors"
	"time"

	"github.com/aslamabdurrohim/gotong/core/app"
	"github.com/aslamabdurrohim/gotong/core/llm"
)

// ProviderCatalog lists the providers that can be added in Settings →
// Models → Providers.
func (c *Backend) ProviderCatalog() []llm.ProviderInfo { return llm.Providers }

// Providers lists the added providers (connections), never their keys.
func (c *Backend) Providers() ([]app.ProviderView, error) {
	a, err := c.appCore()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return a.Providers(ctx), nil
}

// AddProvider checks the key with the provider and adds a connection with
// the given name. A paired device may add keys but never read them back.
// On a new server that waits for its first key, this starts the agents.
func (c *Backend) AddProvider(provider, name, key, url string) (app.ProviderView, error) {
	a, err := c.appCore()
	if err != nil {
		// Not started yet: only the first OpenRouter or Anthropic key can
		// be added this way; the agents start with it.
		switch provider {
		case llm.ProviderOpenRouter:
			if _, err := c.SaveOpenRouterKey(key); err != nil {
				return app.ProviderView{}, err
			}
		case llm.ProviderAnthropic:
			if _, err := c.SaveAnthropicKey(key); err != nil {
				return app.ProviderView{}, err
			}
		default:
			return app.ProviderView{}, errors.New("add an OpenRouter or Anthropic key first, so the agents can start")
		}
		return app.ProviderView{ID: provider, Provider: provider, Name: name, HasKey: true, Agents: []string{}}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return a.AddProvider(ctx, provider, name, key, url)
}

// RenameProvider changes a provider's name (its models keep their IDs).
func (c *Backend) RenameProvider(id, name string) error {
	a, err := c.appCore()
	if err != nil {
		return err
	}
	return a.RenameProvider(id, name)
}

// SetProviderKey checks a new key with the provider and replaces the old.
func (c *Backend) SetProviderKey(id, key string) error {
	a, err := c.appCore()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return a.SetProviderKey(ctx, id, key)
}

// RemoveProvider removes a provider and its key.
func (c *Backend) RemoveProvider(id string) error {
	a, err := c.appCore()
	if err != nil {
		return err
	}
	return a.RemoveProvider(id)
}

// ProviderUsage is one provider's spending this month and, for
// OpenRouter, its credits and the key's limit.
func (c *Backend) ProviderUsage(id string) (app.OpenRouterUsage, error) {
	a, err := c.appCore()
	if err != nil {
		return app.OpenRouterUsage{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return a.ProviderUsage(ctx, id)
}

// SetProviderLimit sets a provider's own monthly limit in USD (0 = none).
func (c *Backend) SetProviderLimit(id string, usd float64) error {
	a, err := c.appCore()
	if err != nil {
		return err
	}
	return a.SetProviderLimit(id, usd)
}
