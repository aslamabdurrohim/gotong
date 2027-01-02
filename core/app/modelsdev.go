package app

// Prices and abilities of models from models.dev, an open database of AI
// models (the same one OpenCode uses). Providers such as OpenAI, Gemini
// and xAI list their models but not their prices; Gotong needs prices to
// count spending, so a model without one is hidden in the model list by
// default. Which models exist still comes from each provider's own list.
//
// The server asks models.dev at most once a day and keeps the last copy
// in its data folder, so a slow or missing site changes nothing.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/llm"
)

const modelsDevURL = "https://models.dev/api.json"

// devModel is what Gotong reads of one model on models.dev.
type devModel struct {
	Name       string `json:"name"`
	Attachment bool   `json:"attachment"`
	Reasoning  bool   `json:"reasoning"`
	ToolCall   bool   `json:"tool_call"`
	Cost       *struct {
		Input     float64 `json:"input"`
		Output    float64 `json:"output"`
		CacheRead float64 `json:"cache_read"`
	} `json:"cost"`
	Limit struct {
		Context int `json:"context"`
		Input   int `json:"input"` // when the input limit is below the context
	} `json:"limit"`
	Modalities struct {
		Input  []string `json:"input"`
		Output []string `json:"output"`
	} `json:"modalities"`
}

type devProvider struct {
	Models map[string]devModel `json:"models"`
}

// modelsDev holds the catalog in memory.
type modelsDev struct {
	mu        sync.Mutex
	providers map[string]devProvider
	at        time.Time // when it was last fetched (or tried)
}

func modelsDevSource() string {
	if u := strings.TrimSpace(os.Getenv("GOTONG_MODELSDEV_URL")); u != "" {
		return u
	}
	return modelsDevURL
}

// devCatalog returns the catalog, fetching it when it is older than a day.
func (a *App) devCatalog(ctx context.Context) map[string]devProvider {
	md := &a.modelsDev
	md.mu.Lock()
	defer md.mu.Unlock()
	path := filepath.Join(a.dir, "models-dev.json")
	if md.providers == nil {
		if b, err := os.ReadFile(path); err == nil {
			_ = json.Unmarshal(b, &md.providers)
			if fi, err := os.Stat(path); err == nil {
				md.at = fi.ModTime()
			}
		}
	}
	if time.Since(md.at) < 24*time.Hour && md.providers != nil {
		return md.providers
	}
	md.at = time.Now() // try again tomorrow, also when this fails
	b, err := fetchModelsDev(ctx)
	if err != nil {
		return md.providers
	}
	var ps map[string]devProvider
	if json.Unmarshal(b, &ps) != nil || len(ps) == 0 {
		return md.providers
	}
	md.providers = ps
	if a.dir != "" {
		_ = os.WriteFile(path, b, 0o600)
	}
	return ps
}

func fetchModelsDev(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, modelsDevSource(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("models.dev: HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 64<<20))
}

// devModelOf finds a provider's model on models.dev.
func (a *App) devModelOf(ctx context.Context, provider, model string) (devModel, bool) {
	info, ok := llm.ProviderByID(provider)
	if !ok || info.ModelsDev == "" {
		return devModel{}, false
	}
	p, ok := a.devCatalog(ctx)[info.ModelsDev]
	if !ok {
		return devModel{}, false
	}
	m, ok := p.Models[model]
	return m, ok
}

// chatPrice is Client.PriceOf: a Chat Completions model's price.
func (a *App) chatPrice(provider, model string) (llm.ChatPrice, bool) {
	m, ok := a.devModelOf(context.Background(), provider, model)
	if !ok || m.Cost == nil {
		return llm.ChatPrice{}, false
	}
	return llm.ChatPrice{Input: m.Cost.Input, Output: m.Cost.Output, CacheRead: m.Cost.CacheRead}, true
}

func hasString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// chatOptions lists a Chat Completions connection's models: its own list,
// with names, prices and abilities from models.dev. Models models.dev
// knows that can't chat (images, speech, embeddings) or can't use tools
// are left out; models it doesn't price are marked PriceUnknown.
func (a *App) chatOptions(ctx context.Context, c config.ProviderConn) ([]ModelOption, error) {
	ms, err := a.LLM.ListChatModelInfo(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	out := make([]ModelOption, 0, len(ms))
	for _, cm := range ms {
		id := cm.ID
		o := ModelOption{ID: llm.ConnModel(c.Provider, c.ID, id), Name: id}
		if m, ok := a.devModelOf(ctx, c.Provider, id); ok {
			if !m.ToolCall || (len(m.Modalities.Output) > 0 && !hasString(m.Modalities.Output, "text")) {
				continue
			}
			if m.Name != "" {
				o.Name = m.Name
			}
			o.ContextLength = firstOf(m.Limit.Input, m.Limit.Context)
			o.Images = hasString(m.Modalities.Input, "image")
			info, _ := llm.ProviderByID(c.Provider)
			o.PDFs = info.ReadsFiles && hasString(m.Modalities.Input, "pdf")
			o.Thinks = m.Reasoning
			if m.Cost != nil {
				o.PromptPerM, o.CompletionPerM = m.Cost.Input, m.Cost.Output
			} else {
				o.PriceUnknown = true
			}
		} else {
			o.PriceUnknown = true
		}
		if cm.Context > 0 {
			o.ContextLength = cm.Context // the provider's own word comes first
		}
		out = append(out, o)
	}
	return out, nil
}

// firstOf returns the first number above 0, or 0.
func firstOf(ns ...int) int {
	for _, n := range ns {
		if n > 0 {
			return n
		}
	}
	return 0
}
