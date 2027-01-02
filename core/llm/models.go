// Model lists (GET /models) and what a model can do.

package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// Model is an entry from GET /models.
type Model struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	ContextLength int    `json:"context_length"`
	// TopProvider: OpenRouter's usual provider for the model. It may allow
	// less than ContextLength; see Context.
	TopProvider struct {
		ContextLength int `json:"context_length"`
	} `json:"top_provider"`
	SupportedParameters []string `json:"supported_parameters"`
	// Voices: a text-to-speech model's voice IDs (they differ per model).
	Voices       []string `json:"supported_voices,omitempty"`
	Architecture struct {
		InputModalities []string `json:"input_modalities"`
	} `json:"architecture"`
	Pricing struct {
		Prompt     string `json:"prompt"`     // USD per token, as a string
		Completion string `json:"completion"` // USD per token, as a string
	} `json:"pricing"`
}

// SupportsImages reports whether the model can see images.
func (m Model) SupportsImages() bool {
	for _, x := range m.Architecture.InputModalities {
		if x == "image" {
			return true
		}
	}
	return false
}

// SupportsFiles reports whether the model reads files (PDFs) itself.
func (m Model) SupportsFiles() bool {
	for _, x := range m.Architecture.InputModalities {
		if x == "file" {
			return true
		}
	}
	return false
}

// SupportsReasoning reports whether the model can think first (the
// "reasoning" parameter).
func (m Model) SupportsReasoning() bool {
	for _, p := range m.SupportedParameters {
		if p == "reasoning" {
			return true
		}
	}
	return false
}

// SupportsTools reports whether the model accepts the tools parameter.
func (m Model) SupportsTools() bool {
	for _, p := range m.SupportedParameters {
		if p == "tools" {
			return true
		}
	}
	return false
}

// Context is how many tokens the model takes (0: not known). On
// OpenRouter a request may go to a provider that allows less than the
// model's own window, so the smaller number counts.
func (m Model) Context() int {
	n, top := m.ContextLength, m.TopProvider.ContextLength
	if n == 0 || (top > 0 && top < n) {
		return top
	}
	return n
}

// ListModels returns available models. If toolsOnly is true, only models
// that support tool calling are returned.
func (c *Client) ListModels(ctx context.Context, toolsOnly bool) ([]Model, error) {
	path := "/models"
	if toolsOnly {
		path += "?" + url.Values{"supported_parameters": {"tools"}}.Encode()
	}
	return c.listModels(ctx, c.openRouter(), path)
}

func (c *Client) listModels(ctx context.Context, ep endpoint, path string) ([]Model, error) {
	req, err := c.newRequest(ctx, http.MethodGet, ep, path, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, readHTTPError(resp)
	}
	var out struct {
		Data []Model `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("decode models: %w", err)
	}
	return out.Data, nil
}
