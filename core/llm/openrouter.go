package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// DefaultBaseURL is OpenRouter's API root.
const DefaultBaseURL = "https://openrouter.ai/api/v1"

// Client talks to OpenRouter. The zero value is not usable; set at least APIKey.
type Client struct {
	BaseURL  string       // defaults to DefaultBaseURL
	APIKey   string       // OpenRouter key (sk-or-...)
	AppTitle string       // optional attribution header (X-OpenRouter-Title / X-Title)
	AppURL   string       // optional attribution header (HTTP-Referer)
	HTTP     *http.Client // defaults to a client with no overall timeout (streams can be long)

	MaxRetries    int           // retries before the stream starts; default 2
	MaxRetryAfter time.Duration // cap on waiting for Retry-After; default 30s

	// IdleTimeout stops a request when no data arrived for this long
	// (OpenRouter sends keep-alive comments while a model is thinking, so
	// silence means a stuck connection). Default DefaultIdleTimeout.
	IdleTimeout time.Duration

	// ReadsPDFs reports whether a model reads PDFs itself (OpenRouter's
	// "file" input). Those models get the PDF as it is (paid as input
	// tokens), so they also see pictures and layout. Other models, or all
	// when this is nil, get the free text reader (FreePDFEngine).
	ReadsPDFs func(model string) bool
	// PDFEngine is the reader for the other models (default FreePDFEngine).
	PDFEngine func() string

	// AnthropicURL is the Anthropic API root (default DefaultAnthropicURL;
	// tests use a fake server).
	AnthropicURL string

	// PriceOf gives a Chat Completions provider's price for a model (the
	// provider sends no cost). nil or not found: the cost counts as 0.
	PriceOf func(provider, model string) (ChatPrice, bool)

	keyMu     sync.RWMutex
	newKey    string          // set by SetAPIKey while requests may be running
	keySet    bool            // SetAPIKey was called (newKey wins, also when empty)
	claudeKey string          // the Anthropic API key, for claude/… models
	conns     map[string]Conn // set by SetConns: connections by ID
	locals    []LocalServer   // set by SetLocalServers; none = local models are off
}

// ErrNoKey: an OpenRouter model was asked for while the server runs with
// local models only (no OpenRouter key yet).
var ErrNoKey = errors.New("no OpenRouter key: add one on the server's setup page, or give this agent a local model (local/…)")

// LocalPrefix marks a model served by the first local OpenAI-compatible
// server (Ollama, LM Studio, llama.cpp …), for example "local/llama3.2".
// Models on another local server are "local@<name>/<model>", for example
// "local@pc2/qwen3:8b". Everything else goes to OpenRouter.
const LocalPrefix = "local/"

// localAt starts the model IDs of the other local servers.
const localAt = "local@"

// LocalServer is one local model server. The first one has no name (its
// models are local/…); the others have a short name (local@name/…).
type LocalServer struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// LocalModelPrefix is the start of the model IDs of the server named name.
func LocalModelPrefix(name string) string {
	if name == "" {
		return LocalPrefix
	}
	return localAt + name + "/"
}

// SplitLocal splits a local model ID into its server's name ("" for the
// first server) and the model's own name on that server.
func SplitLocal(model string) (server, name string, ok bool) {
	if strings.HasPrefix(model, LocalPrefix) {
		return "", model[len(LocalPrefix):], true
	}
	if rest, found := strings.CutPrefix(model, localAt); found {
		if server, name, found = strings.Cut(rest, "/"); found && server != "" && name != "" {
			return server, name, true
		}
	}
	return "", "", false
}

// LocalIdleTimeout replaces IdleTimeout for local models: loading a large
// model can take minutes before the first word, without any keep-alive.
const LocalIdleTimeout = 10 * time.Minute

// IsLocal reports whether model is served by a local server.
func IsLocal(model string) bool { _, _, ok := SplitLocal(model); return ok }

// ErrNoLocal means a local model was asked for but no address is set.
var ErrNoLocal = errors.New("local models are off: set the local models address in Settings")

// SetLocalServers sets the local model servers; the first one serves
// local/… (an empty URL there: those are off). Safe while requests run.
func (c *Client) SetLocalServers(ss []LocalServer) {
	out := make([]LocalServer, 0, len(ss))
	for _, s := range ss {
		out = append(out, LocalServer{Name: s.Name, URL: strings.TrimRight(strings.TrimSpace(s.URL), "/")})
	}
	c.keyMu.Lock()
	c.locals = out
	c.keyMu.Unlock()
}

// LocalServers returns the local model servers.
func (c *Client) LocalServers() []LocalServer {
	c.keyMu.RLock()
	defer c.keyMu.RUnlock()
	return append([]LocalServer(nil), c.locals...)
}

// SetLocalURL sets the first local server's base URL (for example
// http://127.0.0.1:11434/v1) and keeps the others. "" turns it off.
func (c *Client) SetLocalURL(u string) {
	ss := c.LocalServers()
	if len(ss) == 0 {
		ss = []LocalServer{{}}
	}
	ss[0] = LocalServer{URL: u}
	c.SetLocalServers(ss)
}

// LocalURL returns the first local server's base URL ("" = off).
func (c *Client) LocalURL() string {
	c.keyMu.RLock()
	defer c.keyMu.RUnlock()
	if len(c.locals) == 0 {
		return ""
	}
	return c.locals[0].URL
}

// localBase returns the URL of the local server named name.
func (c *Client) localBase(name string) (string, error) {
	for _, s := range c.LocalServers() {
		if s.Name == name {
			if s.URL == "" {
				break
			}
			return s.URL, nil
		}
	}
	if name == "" {
		return "", ErrNoLocal
	}
	return "", fmt.Errorf("no local model server named %q: add it in Settings → Local models", name)
}

// SetAPIKey replaces the key for the next requests. Safe while requests run.
func (c *Client) SetAPIKey(key string) {
	c.keyMu.Lock()
	c.newKey, c.keySet = key, true
	c.keyMu.Unlock()
}

// HasKey reports whether an OpenRouter key is set. Without one, only local
// models can run.
func (c *Client) HasKey() bool { return c.apiKey() != "" }

func (c *Client) apiKey() string {
	c.keyMu.RLock()
	defer c.keyMu.RUnlock()
	if c.keySet {
		return c.newKey
	}
	return c.APIKey
}

// DefaultIdleTimeout is used when Client.IdleTimeout is zero.
const DefaultIdleTimeout = 2 * time.Minute

// ErrIdle means the connection went silent and the request was stopped.
var ErrIdle = errors.New("no data from OpenRouter")

func (c *Client) baseURL() string {
	if c.BaseURL != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return DefaultBaseURL
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

// endpoint is where one request goes: OpenRouter, or the local server.
type endpoint struct {
	base, key string
	local     bool
}

func (c *Client) openRouter() endpoint { return endpoint{base: c.baseURL(), key: c.apiKey()} }

func (c *Client) newRequest(ctx context.Context, method string, ep endpoint, path string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, ep.base+path, body)
	if err != nil {
		return nil, err
	}
	if ep.key != "" {
		req.Header.Set("Authorization", "Bearer "+ep.key)
	}
	if ep.local {
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		return req, nil // no OpenRouter headers for a local server
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.AppURL != "" {
		req.Header.Set("HTTP-Referer", c.AppURL)
	}
	if c.AppTitle != "" {
		req.Header.Set("X-OpenRouter-Title", c.AppTitle)
		req.Header.Set("X-Title", c.AppTitle)
	}
	return req, nil
}

// StreamChat sends a streaming chat completion request. onDelta (may be nil)
// is called for every content/reasoning piece as it arrives. The returned
// Result holds the full content, assembled tool calls and usage.
//
// Retries (for 429/5xx and 402 with Retry-After) only happen before any
// output was streamed, so the caller never sees duplicated text. When the
// model fails before writing anything, the backup models in req.Models are
// tried in order (OpenRouter tries the ones on the same OpenRouter key
// itself).
func (c *Client) StreamChat(ctx context.Context, req Request, onDelta func(Delta)) (*Result, error) {
	req.Stream = true
	res, native, err := c.streamOne(ctx, req, onDelta)
	if err == nil || ctx.Err() != nil || wrote(res) {
		return res, err
	}
	tried := map[string]bool{req.Model: true}
	for _, m := range native {
		tried[m] = true
	}
	for _, m := range req.Models {
		if m == "" || tried[m] {
			continue
		}
		tried[m] = true
		next := req
		next.Model, next.Models = m, nil
		res2, _, err2 := c.streamOne(ctx, next, onDelta)
		if err2 == nil || ctx.Err() != nil || wrote(res2) {
			return res2, err2
		}
		err = errors.Join(err, err2)
	}
	return res, err
}

// wrote reports whether a failed request already streamed output (then no
// backup may take over).
func wrote(res *Result) bool {
	return res != nil && (res.Content != "" || len(res.ToolCalls) > 0)
}

// streamOne runs req.Model on whoever serves it. native lists the backup
// models the provider tried itself (OpenRouter's fallbacks).
func (c *Client) streamOne(ctx context.Context, req Request, onDelta func(Delta)) (res *Result, native []string, err error) {
	if IsClaude(req.Model) {
		res, err = c.streamClaude(ctx, c.anthropicKey(), strings.TrimPrefix(req.Model, ClaudePrefix), req, onDelta)
		return res, nil, err
	}
	if provider, id, rest, ok := SplitConn(req.Model); ok {
		conn, found := c.conn(id)
		if !found || conn.Provider != provider {
			return nil, nil, errNoConn(provider, id)
		}
		info, _ := ProviderByID(provider)
		prefix := provider + "@" + id + "/"
		switch info.API {
		case APIAnthropic:
			res, err = c.streamClaude(ctx, conn.Key, rest, req, onDelta)
			if res != nil {
				res.Model = prefix + strings.TrimPrefix(res.Model, ClaudePrefix)
			}
			return res, nil, err
		case APIChat:
			if conn.Key == "" {
				return nil, nil, fmt.Errorf("the %s connection %q has no key: add one in Settings → Models → Providers", provider, id)
			}
			res, err = c.streamChat(ctx, info, conn, prefix, rest, req, onDelta)
			return res, nil, err
		case APIOpenRouter:
			if conn.Key == "" {
				return nil, nil, fmt.Errorf("the %s connection %q has no key: add one in Settings → Models → Providers", provider, id)
			}
			return c.streamOpenRouter(ctx, endpoint{base: c.baseURL(), key: conn.Key}, prefix, req, onDelta)
		}
		return nil, nil, fmt.Errorf("%s models can't be used yet", info.Name)
	}
	if server, name, local := SplitLocal(req.Model); local {
		base, err := c.localBase(server)
		if err != nil {
			return nil, nil, err
		}
		req.Messages = withoutClaudeThinking(req.Messages)
		req.Model = name
		req.Models = nil    // fallbacks are an OpenRouter feature
		req.Reasoning = nil // an OpenRouter parameter; local servers may refuse it
		req.StreamOptions = &StreamOptions{IncludeUsage: true}
		res, err := c.streamBody(ctx, endpoint{base: base, local: true}, req, onDelta)
		if res != nil && res.Model != "" && !IsLocal(res.Model) {
			res.Model = LocalModelPrefix(server) + res.Model // so usage shows it was local
		}
		return res, nil, err
	}
	if c.apiKey() == "" {
		return nil, nil, ErrNoKey
	}
	return c.streamOpenRouter(ctx, c.openRouter(), "", req, onDelta)
}

// streamOpenRouter sends req to OpenRouter with ep's key. prefix is the
// connection's part of the model IDs ("" for the default key): backup
// models on the same key go to OpenRouter as its own fallbacks.
func (c *Client) streamOpenRouter(ctx context.Context, ep endpoint, prefix string, req Request, onDelta func(Delta)) (*Result, []string, error) {
	req.Messages = withoutClaudeThinking(req.Messages)
	req.Model = strings.TrimPrefix(req.Model, prefix)
	if HasFileParts(req.Messages) && len(req.Plugins) == 0 {
		engine := FreePDFEngine
		if c.PDFEngine != nil {
			if e := c.PDFEngine(); e != "" {
				engine = e
			}
		}
		// The agent's own model decides (a backup model is only used
		// when it fails).
		if c.ReadsPDFs != nil && c.ReadsPDFs(req.Model) {
			engine = NativePDFEngine
		}
		req.Plugins = []Plugin{{ID: "file-parser", PDF: &PDFPlugin{Engine: engine}}}
	}
	// OpenRouter can only fall back to models on the same key.
	var keep, native []string
	for _, m := range req.Models {
		own := m
		if prefix != "" {
			var ok bool
			if own, ok = strings.CutPrefix(m, prefix); !ok {
				continue
			}
		} else if IsLocal(m) || IsClaude(m) {
			continue
		} else if _, _, _, conn := SplitConn(m); conn {
			continue
		}
		keep = append(keep, own)
		native = append(native, m)
	}
	if len(keep) < 2 {
		keep, native = nil, nil // only the model itself is left
	}
	req.Models = keep
	if req.CacheControl == nil && UsesPromptCache(req.Model) {
		req.CacheControl = &CacheControl{Type: "ephemeral"}
	}
	res, err := c.streamBody(ctx, ep, req, onDelta)
	if res != nil && prefix != "" && res.Model != "" {
		res.Model = prefix + res.Model // so usage shows which key paid
	}
	return res, native, err
}

// streamBody sends a Chat Completions request to ep, retrying before any
// output.
func (c *Client) streamBody(ctx context.Context, ep endpoint, req Request, onDelta func(Delta)) (*Result, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("encode request: %w", err)
	}
	maxRetries := c.MaxRetries
	if maxRetries == 0 {
		maxRetries = 2
	}
	idle := c.IdleTimeout
	if idle <= 0 {
		idle = DefaultIdleTimeout
	}
	if ep.local && idle < LocalIdleTimeout {
		idle = LocalIdleTimeout
	}
	for attempt := 0; ; attempt++ {
		res, retry, err := c.streamOnce(ctx, ep, body, idle, onDelta)
		if !retry {
			return res, err
		}
		var apiErr *APIError
		if attempt >= maxRetries || !errors.As(err, &apiErr) || !apiErr.Retryable() {
			return nil, err
		}
		if err := sleep(ctx, c.retryDelay(apiErr, attempt)); err != nil {
			return nil, err
		}
	}
}

// UsesPromptCache reports whether StreamChat turns on prompt caching for
// model. Anthropic models cache only when asked; a reply in several steps
// sends the same instructions and tools each time, so later steps read
// them from the cache at a tenth of the price. OpenAI, Gemini and DeepSeek
// cache by themselves.
func UsesPromptCache(model string) bool {
	return strings.HasPrefix(strings.TrimPrefix(model, "~"), "anthropic/")
}

// streamOnce makes one request, watched by an idle timer that cancels it
// when the server sends nothing for idle. retry reports a failure before
// any output, so StreamChat may try again.
func (c *Client) streamOnce(ctx context.Context, ep endpoint, body []byte, idle time.Duration, onDelta func(Delta)) (res *Result, retry bool, err error) {
	rctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var stalled atomic.Bool
	timer := time.AfterFunc(idle, func() {
		stalled.Store(true)
		cancel()
	})
	defer timer.Stop()
	idleErr := func(err error) error {
		if stalled.Load() && ctx.Err() == nil {
			return fmt.Errorf("%w for %s; the request was stopped", ErrIdle, idle)
		}
		return err
	}

	resp, err := c.post(rctx, ep, body)
	if err != nil {
		return nil, !stalled.Load(), idleErr(err)
	}
	defer resp.Body.Close()
	timer.Reset(idle)
	res, err = parseStream(&idleReader{r: resp.Body, t: timer, d: idle}, onDelta)
	if err != nil {
		err = idleErr(err)
	}
	return res, false, err
}

// idleReader restarts the idle timer whenever data arrives.
type idleReader struct {
	r io.Reader
	t *time.Timer
	d time.Duration
}

func (ir *idleReader) Read(p []byte) (int, error) {
	n, err := ir.r.Read(p)
	if n > 0 {
		ir.t.Reset(ir.d)
	}
	return n, err
}

func (c *Client) post(ctx context.Context, ep endpoint, body []byte) (*http.Response, error) {
	httpReq, err := c.newRequest(ctx, http.MethodPost, ep, "/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Accept", "text/event-stream")
	resp, err := c.httpClient().Do(httpReq)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		return nil, readHTTPError(resp)
	}
	return resp, nil
}

func (c *Client) retryDelay(e *APIError, attempt int) time.Duration {
	max := c.MaxRetryAfter
	if max == 0 {
		max = 30 * time.Second
	}
	d := e.RetryAfter
	if d <= 0 {
		d = time.Duration(1<<attempt) * time.Second // 1s, 2s, 4s...
	}
	if d > max {
		d = max
	}
	return d
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// errorBody is the JSON error shape: {"error": {"code": ..., "message": ...}}.
type errorBody struct {
	Error *struct {
		Code    any    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func readHTTPError(resp *http.Response) error {
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	e := &APIError{Status: resp.StatusCode, Message: strings.TrimSpace(string(raw))}
	var eb errorBody
	if json.Unmarshal(raw, &eb) == nil && eb.Error != nil {
		e.Code, e.Message = eb.Error.Code, eb.Error.Message
	}
	if e.Message == "" {
		e.Message = http.StatusText(resp.StatusCode)
	}
	if ra := resp.Header.Get("Retry-After"); ra != "" {
		if secs, err := strconv.Atoi(ra); err == nil {
			e.RetryAfter = time.Duration(secs) * time.Second
		} else if t, err := http.ParseTime(ra); err == nil {
			e.RetryAfter = time.Until(t)
		}
	}
	return e
}

// streamChunk is one SSE "data:" payload.
type streamChunk struct {
	ID      string `json:"id"`
	Model   string `json:"model"`
	Choices []struct {
		Delta struct {
			Content          string          `json:"content"`
			Reasoning        string          `json:"reasoning"`
			ReasoningDetails json.RawMessage `json:"reasoning_details"`
			ToolCalls        []struct {
				Index    *int   `json:"index"`
				ID       string `json:"id"`
				Type     string `json:"type"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
				// ExtraContent carries Gemini's thought signature; it must
				// go back with the tool call.
				ExtraContent json.RawMessage `json:"extra_content"`
			} `json:"tool_calls"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *Usage `json:"usage"`
	Error *struct {
		Code    any    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// callIndex finds which tool call a streamed piece belongs to. Some
// providers leave "index" out (each piece then is a whole call, often with
// its own ID): an ID seen before wins; a new ID on a taken index starts a
// new call; no index at all counts by position in the chunk.
func callIndex(calls map[int]*ToolCall, byID map[string]int, index *int, id string, pos int) int {
	if id != "" {
		if j, ok := byID[id]; ok {
			return j
		}
	}
	idx := pos
	if index != nil {
		idx = *index
	}
	if c, taken := calls[idx]; taken && id != "" && c.ID != "" && c.ID != id {
		for idx = 0; calls[idx] != nil; idx++ {
		}
	}
	return idx
}

// parseStream reads an SSE body until [DONE] or EOF and assembles the result.
func parseStream(r io.Reader, onDelta func(Delta)) (*Result, error) {
	res := &Result{}
	var content, reasoning strings.Builder
	var details detailsAcc
	calls := map[int]*ToolCall{} // tool calls arrive in pieces, keyed by index
	byID := map[string]int{}     // and by their ID, for providers that leave the index out

	handle := func(data string) (done bool, err error) {
		if data == "[DONE]" {
			return true, nil
		}
		var ch streamChunk
		if err := json.Unmarshal([]byte(data), &ch); err != nil {
			return false, fmt.Errorf("decode stream chunk: %w", err)
		}
		if ch.Error != nil {
			return false, &APIError{Code: ch.Error.Code, Message: ch.Error.Message}
		}
		if ch.ID != "" {
			res.GenerationID = ch.ID
		}
		if ch.Model != "" {
			res.Model = ch.Model
		}
		if ch.Usage != nil {
			// The usage chunk is an accounting frame; it may repeat finish_reason.
			res.Usage = *ch.Usage
		}
		for _, c := range ch.Choices {
			d := c.Delta
			if len(d.ReasoningDetails) > 0 && string(d.ReasoningDetails) != "null" {
				if shown := details.add(d.ReasoningDetails); d.Reasoning == "" {
					d.Reasoning = shown // some providers send only the blocks
				}
			}
			if d.Content != "" || d.Reasoning != "" {
				content.WriteString(d.Content)
				reasoning.WriteString(d.Reasoning)
				if onDelta != nil {
					onDelta(Delta{Content: d.Content, Reasoning: d.Reasoning})
				}
			}
			for i, tc := range d.ToolCalls {
				idx := callIndex(calls, byID, tc.Index, tc.ID, i)
				call, ok := calls[idx]
				if !ok {
					call = &ToolCall{Type: "function"}
					calls[idx] = call
				}
				if tc.ID != "" {
					call.ID = tc.ID
					byID[tc.ID] = idx
				}
				if len(tc.ExtraContent) > 0 && string(tc.ExtraContent) != "null" {
					call.ExtraContent = tc.ExtraContent
				}
				if tc.Function.Name != "" {
					call.Function.Name = tc.Function.Name
				}
				call.Function.Arguments += tc.Function.Arguments
				if onDelta != nil && call.Function.Name != "" {
					onDelta(Delta{Tool: call.Function.Name, ToolBytes: len(call.Function.Arguments)})
				}
			}
			if c.FinishReason != nil && *c.FinishReason != "" {
				res.FinishReason = *c.FinishReason
			}
		}
		return false, nil
	}

	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	var data []string
	flush := func() (bool, error) {
		if len(data) == 0 {
			return false, nil
		}
		payload := strings.Join(data, "\n")
		data = data[:0]
		return handle(payload)
	}
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if done, err := flush(); err != nil || done {
				return finish(res, &content, &reasoning, &details, calls), err
			}
		case strings.HasPrefix(line, ":"):
			// SSE comment, e.g. ": OPENROUTER PROCESSING" keep-alives. Ignore.
		case strings.HasPrefix(line, "data:"):
			data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	if err := sc.Err(); err != nil {
		return finish(res, &content, &reasoning, &details, calls), fmt.Errorf("read stream: %w", err)
	}
	_, err := flush()
	return finish(res, &content, &reasoning, &details, calls), err
}

func finish(res *Result, content, reasoning *strings.Builder, details *detailsAcc, calls map[int]*ToolCall) *Result {
	res.Content = content.String()
	res.Reasoning = reasoning.String()
	res.ReasoningDetails = details.result()
	idx := make([]int, 0, len(calls))
	for i := range calls {
		idx = append(idx, i)
	}
	sort.Ints(idx)
	for _, i := range idx {
		c := calls[i]
		if c.ID == "" {
			c.ID = fmt.Sprintf("call_%d", i) // some providers omit IDs
		}
		res.ToolCalls = append(res.ToolCalls, *c)
	}
	return res
}

// Model is an entry from GET /models.
type Model struct {
	ID                  string   `json:"id"`
	Name                string   `json:"name"`
	ContextLength       int      `json:"context_length"`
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

// ListModels returns available models. If toolsOnly is true, only models
// that support tool calling are returned.
func (c *Client) ListModels(ctx context.Context, toolsOnly bool) ([]Model, error) {
	path := "/models"
	if toolsOnly {
		path += "?" + url.Values{"supported_parameters": {"tools"}}.Encode()
	}
	return c.listModels(ctx, c.openRouter(), path)
}

// ListLocalModels returns the models of the first local server, with IDs
// prefixed by LocalPrefix. The server decides which support tools.
func (c *Client) ListLocalModels(ctx context.Context) ([]Model, error) {
	return c.ListLocalModelsOn(ctx, "")
}

// ListLocalModelsOn returns the models of the local server named name,
// with IDs prefixed by LocalModelPrefix(name).
func (c *Client) ListLocalModelsOn(ctx context.Context, name string) ([]Model, error) {
	base, err := c.localBase(name)
	if err != nil {
		return nil, err
	}
	ms, err := c.listModels(ctx, endpoint{base: base, local: true}, "/models")
	if err != nil {
		return nil, err
	}
	for i := range ms {
		ms[i].ID = LocalModelPrefix(name) + ms[i].ID
		if ms[i].Name == "" {
			ms[i].Name = ms[i].ID
		}
	}
	return ms, nil
}

// LocalContexts asks the first local server which models are loaded and
// with how many tokens of context; see LocalContextsOn.
func (c *Client) LocalContexts(ctx context.Context) (map[string]int, error) {
	return c.LocalContextsOn(ctx, "")
}

// LocalContextsOn asks an Ollama server which models are loaded and with
// how many tokens of context (Ollama's own /api/ps, next to its /v1 API).
// Other local servers don't have it: then the map is empty and err is set.
func (c *Client) LocalContextsOn(ctx context.Context, name string) (map[string]int, error) {
	base, err := c.localBase(name)
	if err != nil {
		return nil, err
	}
	base = strings.TrimSuffix(base, "/v1")
	req, err := c.newRequest(ctx, http.MethodGet, endpoint{base: base, local: true}, "/api/ps", nil)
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
		Models []struct {
			Name          string `json:"name"`
			ContextLength int    `json:"context_length"`
		} `json:"models"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("decode /api/ps: %w", err)
	}
	m := map[string]int{}
	for _, x := range out.Models {
		if x.ContextLength > 0 {
			m[LocalModelPrefix(name)+x.Name] = x.ContextLength
		}
	}
	return m, nil
}

// LocalCapabilitiesOn asks an Ollama server what a model can do (Ollama's
// own POST /api/show): for example "completion", "tools", "vision". model is
// the server's own name for it (without the local/ prefix). Other local
// servers don't have it: then err is set.
func (c *Client) LocalCapabilitiesOn(ctx context.Context, name, model string) ([]string, error) {
	base, err := c.localBase(name)
	if err != nil {
		return nil, err
	}
	base = strings.TrimSuffix(base, "/v1")
	body, _ := json.Marshal(map[string]string{"model": model})
	req, err := c.newRequest(ctx, http.MethodPost, endpoint{base: base, local: true}, "/api/show", bytes.NewReader(body))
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
		Capabilities []string `json:"capabilities"`
	}
	// The answer also has the model's template and settings; 4 MB is plenty.
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("decode /api/show: %w", err)
	}
	return out.Capabilities, nil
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
