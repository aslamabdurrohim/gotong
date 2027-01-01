// Streaming chat completions (OpenAI-compatible): retries, the idle timer,
// and reading the server-sent events into a Result.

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
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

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
