package llm

// Providers with a plain OpenAI-compatible Chat Completions API (OpenAI,
// Google Gemini, xAI …): the user's own key, the provider's own address.
// Unlike OpenRouter they send no cost, so it is counted from the token
// counts with the price Client.PriceOf gives (from models.dev).

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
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
	ms, err := c.ListChatModelInfo(ctx, conn)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(ms))
	for i, m := range ms {
		ids[i] = m.ID
	}
	return ids, nil
}

// ChatModel is a model of a Chat Completions connection. Context is how
// many tokens it takes, when the provider says (0: not known).
type ChatModel struct {
	ID      string
	Context int
}

// ListChatModelInfo lists a Chat Completions connection's models with the
// context size each provider gives: in its model list (xAI, Mistral, Kimi,
// DeepSeek, vLLM, …), or in its own API next to the OpenAI-style one
// (Gemini, Qwen). Where the provider says nothing, Context stays 0 and the
// app asks models.dev.
func (c *Client) ListChatModelInfo(ctx context.Context, conn string) ([]ChatModel, error) {
	x, ok := c.conn(conn)
	if !ok {
		return nil, errNoConn("", conn)
	}
	info, _ := ProviderByID(x.Provider)
	ms, err := c.listChatModels(ctx, info, x)
	if err != nil {
		return nil, err
	}
	var more map[string]int
	switch info.ID {
	case ProviderGemini:
		more = c.geminiContexts(ctx, info, x)
	case ProviderQwen:
		more = c.qwenContexts(ctx, info, x)
	}
	for i := range ms {
		if ms[i].Context == 0 {
			ms[i].Context = more[ms[i].ID]
		}
	}
	return ms, nil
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

func (c *Client) listChatModels(ctx context.Context, info ProviderInfo, x Conn) ([]ChatModel, error) {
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
			// The context size, under the names providers use.
			ContextLength    int `json:"context_length"`     // xAI, Kimi, DeepSeek, llama.cpp
			MaxContextLength int `json:"max_context_length"` // Mistral
			MaxModelLen      int `json:"max_model_len"`      // vLLM
			ContextWindow    int `json:"context_window"`
			MaxInputTokens   int `json:"max_input_tokens"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("read %s's model list: %w", info.Name, err)
	}
	ms := make([]ChatModel, 0, len(out.Data))
	for _, m := range out.Data {
		// Gemini says "models/gemini-…"; the chat API takes the short name.
		if id := strings.TrimPrefix(m.ID, "models/"); id != "" {
			n := firstPositive(m.MaxInputTokens, m.ContextLength, m.MaxContextLength, m.MaxModelLen, m.ContextWindow)
			ms = append(ms, ChatModel{ID: id, Context: n})
		}
	}
	sort.Slice(ms, func(i, j int) bool { return ms[i].ID < ms[j].ID })
	return ms, nil
}

func firstPositive(ns ...int) int {
	for _, n := range ns {
		if n > 0 {
			return n
		}
	}
	return 0
}

// geminiContexts asks Gemini's own API (next to its OpenAI-style one) for
// each model's inputTokenLimit. Errors give an empty map.
func (c *Client) geminiContexts(ctx context.Context, info ProviderInfo, x Conn) map[string]int {
	base := strings.TrimSuffix(strings.TrimSuffix(chatBase(info, x), "/"), "/openai")
	var out struct {
		Models []struct {
			Name            string `json:"name"`
			InputTokenLimit int    `json:"inputTokenLimit"`
		} `json:"models"`
	}
	hdr := map[string]string{"x-goog-api-key": x.Key}
	if !c.getOwnJSON(ctx, base+"/models?pageSize=1000", hdr, &out) {
		return nil
	}
	m := map[string]int{}
	for _, x := range out.Models {
		if x.InputTokenLimit > 0 {
			m[strings.TrimPrefix(x.Name, "models/")] = x.InputTokenLimit
		}
	}
	return m
}

// qwenContexts asks Alibaba Cloud Model Studio's own model list (next to
// its OpenAI-compatible API) for each model's input limit.
func (c *Client) qwenContexts(ctx context.Context, info ProviderInfo, x Conn) map[string]int {
	base := chatBase(info, x)
	i := strings.Index(base, "/compatible-mode")
	if i < 0 {
		return nil
	}
	root := base[:i] + "/api/v1/models"
	m := map[string]int{}
	for page := 1; page <= 10; page++ { // at most 1,000 models
		var out struct {
			Output struct {
				Total  int `json:"total"`
				Models []struct {
					Model     string `json:"model"`
					ModelInfo struct {
						ContextWindow  int `json:"context_window"`
						MaxInputTokens int `json:"max_input_tokens"`
					} `json:"model_info"`
				} `json:"models"`
			} `json:"output"`
		}
		hdr := map[string]string{"Authorization": "Bearer " + x.Key}
		if !c.getOwnJSON(ctx, fmt.Sprintf("%s?page_no=%d&page_size=100", root, page), hdr, &out) {
			break
		}
		for _, q := range out.Output.Models {
			if n := firstPositive(q.ModelInfo.MaxInputTokens, q.ModelInfo.ContextWindow); n > 0 {
				m[q.Model] = n
			}
		}
		if len(out.Output.Models) < 100 || page*100 >= out.Output.Total {
			break
		}
	}
	return m
}

// getOwnJSON GETs a provider's own (not OpenAI-style) API. It reports
// whether out was filled; any problem only means "not known".
func (c *Client) getOwnJSON(ctx context.Context, url string, hdr map[string]string, out any) bool {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out) == nil
}
