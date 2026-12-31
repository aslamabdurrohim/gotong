package llm

// Providers with a plain OpenAI-compatible Chat Completions API (OpenAI,
// Google Gemini, xAI …): the user's own key, the provider's own address.
// Unlike OpenRouter they send no cost, so it is counted from the token
// counts with the price Client.PriceOf gives (from models.dev).

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

// ChatPrice is a model's price in USD per million tokens.
type ChatPrice struct {
	Input, Output, CacheRead float64
}

// chatBase is where a connection's API is.
func chatBase(info ProviderInfo, conn Conn) string {
	base := conn.BaseURL
	if base == "" {
		base = info.BaseURL
	}
	return strings.TrimRight(base, "/")
}

// streamChat sends req to a Chat Completions provider. model is the
// provider's own model ID; prefix is the connection's part of our IDs.
func (c *Client) streamChat(ctx context.Context, info ProviderInfo, conn Conn, prefix, model string, req Request, onDelta func(Delta)) (*Result, error) {
	req.Model = model
	req.Models, req.Plugins, req.CacheControl = nil, nil, nil
	req.Messages = chatMessages(withoutClaudeThinking(req.Messages), info)
	if req.Reasoning != nil && req.Reasoning.Effort != "" && info.Effort {
		req.ReasoningEffort = req.Reasoning.Effort
	}
	req.Reasoning = nil
	req.StreamOptions = &StreamOptions{IncludeUsage: true}
	if info.NoStreamOptions {
		req.StreamOptions = nil
	}
	res, err := c.streamBody(ctx, endpoint{base: chatBase(info, conn), key: conn.Key, local: true}, req, onDelta)
	if res != nil {
		res.Model = prefix + model // what we asked for: the reply names its provider
		if res.Usage.Cost == 0 && c.PriceOf != nil {
			if p, ok := c.PriceOf(info.ID, model); ok {
				res.Usage.Cost = ChatCost(p, res.Usage)
			}
		}
	}
	return res, err
}

// ChatCost is what a reply cost at price p.
func ChatCost(p ChatPrice, u Usage) float64 {
	cached := 0
	if u.PromptDetails != nil {
		cached = u.PromptDetails.CachedTokens
	}
	fresh := u.PromptTokens - cached
	if fresh < 0 {
		fresh = 0
	}
	read := p.CacheRead
	if read == 0 {
		read = p.Input
	}
	return (float64(fresh)*p.Input + float64(cached)*read + float64(u.CompletionTokens)*p.Output) / 1e6
}

// chatMessages keeps PDFs only for providers that read them; the others
// get a note, so the model can say so instead of the request failing.
func chatMessages(msgs []Message, info ProviderInfo) []Message {
	if info.ReadsFiles || !HasFileParts(msgs) {
		return msgs
	}
	out := append([]Message(nil), msgs...)
	for i, m := range out {
		if len(m.Parts) == 0 {
			continue
		}
		parts := make([]ContentPart, 0, len(m.Parts))
		for _, p := range m.Parts {
			if p.Type == "file" && p.File != nil {
				p = ContentPart{Type: "text", Text: fmt.Sprintf("[%s: %s models can't read PDFs here. Say so, and suggest a model that can.]", p.File.Filename, info.Name)}
			}
			parts = append(parts, p)
		}
		out[i].Parts = parts
	}
	return out
}

// ListChatModels lists the model IDs of a Chat Completions connection.
func (c *Client) ListChatModels(ctx context.Context, conn string) ([]string, error) {
	x, ok := c.conn(conn)
	if !ok {
		return nil, errNoConn("", conn)
	}
	info, _ := ProviderByID(x.Provider)
	return c.listChatModels(ctx, info, x)
}

// CheckChatKey asks the provider whether key works (it lists the models).
func (c *Client) CheckChatKey(ctx context.Context, provider, baseURL, key string) error {
	info, ok := ProviderByID(provider)
	if !ok {
		return fmt.Errorf("unknown provider %q", provider)
	}
	_, err := c.listChatModels(ctx, info, Conn{Provider: provider, Key: key, BaseURL: baseURL})
	return err
}

func (c *Client) listChatModels(ctx context.Context, info ProviderInfo, x Conn) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := c.newRequest(ctx, http.MethodGet, endpoint{base: chatBase(info, x), key: x.Key, local: true}, "/models", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		e := readHTTPError(resp)
		if ae, ok := e.(*APIError); ok {
			ae.Provider = info.Name
		}
		return nil, e
	}
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("read %s's model list: %w", info.Name, err)
	}
	ids := make([]string, 0, len(out.Data))
	for _, m := range out.Data {
		// Gemini says "models/gemini-…"; the chat API takes the short name.
		if id := strings.TrimPrefix(m.ID, "models/"); id != "" {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids, nil
}
