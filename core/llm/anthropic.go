package llm

// Claude models through the user's own Anthropic API key (Settings →
// Models → Claude). They are "claude/<Anthropic model ID>", for example
// "claude/claude-opus-5-6", so they never clash with OpenRouter's
// "anthropic/…" models. Gotong talks to Anthropic's Messages API directly:
// streaming, tools, pictures, PDFs, thinking and prompt caching.
//
// Only an API key from the Claude Console is used. Gotong never signs in to
// a Claude account and never reads Claude's login (Anthropic does not allow
// other apps to use Claude subscriptions).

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

// ClaudePrefix marks a model served with the Anthropic API key.
const ClaudePrefix = "claude/"

// DefaultAnthropicURL is Anthropic's API root.
const DefaultAnthropicURL = "https://api.anthropic.com/v1"

// anthropicVersion is the Messages API version header.
const anthropicVersion = "2023-06-01"

// claudeMaxTokens is the reply limit when the request has none. Every
// Claude model that Gotong lists can write at least this much.
const claudeMaxTokens = 32000

// ErrNoClaudeKey: a claude/… model was asked for without an Anthropic key.
var ErrNoClaudeKey = errors.New("no Anthropic API key: add one in Settings → Models → Providers, or give this agent another model")

// IsClaude reports whether model is served with the Anthropic API key.
func IsClaude(model string) bool {
	return strings.HasPrefix(model, ClaudePrefix) && len(model) > len(ClaudePrefix)
}

// SetAnthropicKey sets the Anthropic API key ("" turns Claude models off).
// Safe while requests run.
func (c *Client) SetAnthropicKey(key string) {
	c.keyMu.Lock()
	c.claudeKey = strings.TrimSpace(key)
	c.keyMu.Unlock()
}

// HasAnthropicKey reports whether an Anthropic API key is set.
func (c *Client) HasAnthropicKey() bool { return c.anthropicKey() != "" }

func (c *Client) anthropicKey() string {
	c.keyMu.RLock()
	defer c.keyMu.RUnlock()
	return c.claudeKey
}

func (c *Client) anthropicURL() string {
	if c.AnthropicURL != "" {
		return strings.TrimRight(c.AnthropicURL, "/")
	}
	return DefaultAnthropicURL
}

func (c *Client) anthropicRequest(ctx context.Context, method, path, key string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.anthropicURL()+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("x-api-key", key)
	req.Header.Set("anthropic-version", anthropicVersion)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, nil
}

// ClaudeModel is one model the Anthropic key can use.
type ClaudeModel struct {
	ID            string // with the claude/ prefix
	Name          string // Anthropic's display name, e.g. "Claude Opus 5.6"
	ContextLength int    // 0 when Anthropic does not say
	Price         ClaudePrice
}

// ListClaudeModels lists the Claude models the key can use that Gotong
// knows the price of (Anthropic's model list has no prices; a model
// without one can't be counted in the budget, so it is left out).
func (c *Client) ListClaudeModels(ctx context.Context) ([]ClaudeModel, error) {
	return c.listClaudeModels(ctx, c.anthropicKey())
}

// ListClaudeModelsOn lists the Claude models of the Anthropic connection
// conn, with that connection's model IDs.
func (c *Client) ListClaudeModelsOn(ctx context.Context, conn string) ([]ClaudeModel, error) {
	x, ok := c.conn(conn)
	if !ok || x.Provider != ProviderAnthropic {
		return nil, errNoConn(ProviderAnthropic, conn)
	}
	ms, err := c.listClaudeModels(ctx, x.Key)
	for i := range ms {
		ms[i].ID = ConnModel(ProviderAnthropic, conn, strings.TrimPrefix(ms[i].ID, ClaudePrefix))
	}
	return ms, err
}

// CheckAnthropicKey asks Anthropic whether key works (it lists the models).
func (c *Client) CheckAnthropicKey(ctx context.Context, key string) error {
	_, err := c.listClaudeModels(ctx, key)
	return err
}

func (c *Client) listClaudeModels(ctx context.Context, key string) ([]ClaudeModel, error) {
	if key == "" {
		return nil, ErrNoClaudeKey
	}
	var out []ClaudeModel
	after := ""
	for page := 0; page < 10; page++ {
		path := "/models?limit=1000"
		if after != "" {
			path += "&after_id=" + after
		}
		req, err := c.anthropicRequest(ctx, http.MethodGet, path, key, nil)
		if err != nil {
			return nil, err
		}
		resp, err := c.httpClient().Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			err := readAnthropicError(resp)
			resp.Body.Close()
			return nil, err
		}
		var body struct {
			Data []struct {
				ID             string `json:"id"`
				DisplayName    string `json:"display_name"`
				MaxInputTokens int    `json:"max_input_tokens"`
			} `json:"data"`
			HasMore bool   `json:"has_more"`
			LastID  string `json:"last_id"`
		}
		err = json.NewDecoder(resp.Body).Decode(&body)
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("read Anthropic's model list: %w", err)
		}
		for _, m := range body.Data {
			p, ok := claudePrice(m.ID)
			if !ok {
				continue
			}
			name := m.DisplayName
			if name == "" {
				name = m.ID
			}
			out = append(out, ClaudeModel{ID: ClaudePrefix + m.ID, Name: name, ContextLength: m.MaxInputTokens, Price: p})
		}
		if !body.HasMore || body.LastID == "" {
			break
		}
		after = body.LastID
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// streamClaude runs one request on Anthropic's Messages API with key, for
// model (Anthropic's own ID, without claude/).
func (c *Client) streamClaude(ctx context.Context, key, model string, req Request, onDelta func(Delta)) (*Result, error) {
	if key == "" {
		return nil, ErrNoClaudeKey
	}
	body, err := json.Marshal(claudeBody(model, req))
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
	for attempt := 0; ; attempt++ {
		res, retry, err := c.claudeOnce(ctx, key, body, idle, onDelta)
		if res != nil {
			res.Usage.Cost = ClaudeCost(model, res.Usage)
		}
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

func (c *Client) claudeOnce(ctx context.Context, key string, body []byte, idle time.Duration, onDelta func(Delta)) (res *Result, retry bool, err error) {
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
			return fmt.Errorf("no data from Anthropic for %s; the request was stopped", idle)
		}
		return err
	}
	httpReq, err := c.anthropicRequest(rctx, http.MethodPost, "/messages", key, bytes.NewReader(body))
	if err != nil {
		return nil, false, err
	}
	httpReq.Header.Set("Accept", "text/event-stream")
	resp, err := c.httpClient().Do(httpReq)
	if err != nil {
		return nil, !stalled.Load(), idleErr(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, true, readAnthropicError(resp)
	}
	timer.Reset(idle)
	res, started, err := parseClaudeStream(&idleReader{r: resp.Body, t: timer, d: idle}, onDelta)
	if err != nil {
		err = idleErr(err)
		// An overloaded error before any output may be tried again.
		var apiErr *APIError
		if !started && errors.As(err, &apiErr) && apiErr.Retryable() {
			return nil, true, err
		}
	}
	return res, false, err
}

// readAnthropicError reads {"type":"error","error":{"type":…,"message":…}}.
func readAnthropicError(resp *http.Response) error {
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	e := &APIError{Provider: "anthropic", Status: resp.StatusCode, Message: strings.TrimSpace(string(raw))}
	var eb struct {
		Error *struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &eb) == nil && eb.Error != nil {
		e.Code, e.Message = eb.Error.Type, eb.Error.Message
	}
	if e.Message == "" {
		e.Message = http.StatusText(resp.StatusCode)
	}
	if ra := resp.Header.Get("Retry-After"); ra != "" {
		if secs, err := strconv.Atoi(ra); err == nil {
			e.RetryAfter = time.Duration(secs) * time.Second
		}
	}
	return e
}

// ---- request ----

type claudeRequest struct {
	Model        string          `json:"model"`
	MaxTokens    int             `json:"max_tokens"`
	System       []claudeBlock   `json:"system,omitempty"`
	Messages     []claudeMessage `json:"messages"`
	Tools        []claudeTool    `json:"tools,omitempty"`
	ToolChoice   *claudeChoice   `json:"tool_choice,omitempty"`
	Thinking     *claudeThinking `json:"thinking,omitempty"`
	OutputConfig *claudeOutput   `json:"output_config,omitempty"`
	Stream       bool            `json:"stream"`
}

type claudeMessage struct {
	Role    string        `json:"role"`
	Content []claudeBlock `json:"content"`
}

// claudeBlock is any content block. Raw, when set, is sent as it is (a
// thinking block returned by the model).
type claudeBlock struct {
	Type         string          `json:"type"`
	Text         string          `json:"text,omitempty"`
	Source       *claudeSource   `json:"source,omitempty"`
	ID           string          `json:"id,omitempty"`
	Name         string          `json:"name,omitempty"`
	Input        json.RawMessage `json:"input,omitempty"`
	ToolUseID    string          `json:"tool_use_id,omitempty"`
	Content      string          `json:"content,omitempty"`
	Title        string          `json:"title,omitempty"`
	CacheControl *CacheControl   `json:"cache_control,omitempty"`
	Raw          json.RawMessage `json:"-"`
}

func (b claudeBlock) MarshalJSON() ([]byte, error) {
	if len(b.Raw) > 0 {
		return b.Raw, nil
	}
	type plain claudeBlock
	return json.Marshal(plain(b))
}

type claudeSource struct {
	Type      string `json:"type"` // "base64" or "url"
	MediaType string `json:"media_type,omitempty"`
	Data      string `json:"data,omitempty"`
	URL       string `json:"url,omitempty"`
}

type claudeTool struct {
	Name         string          `json:"name"`
	Description  string          `json:"description,omitempty"`
	InputSchema  json.RawMessage `json:"input_schema"`
	CacheControl *CacheControl   `json:"cache_control,omitempty"`
}

type claudeChoice struct {
	Type string `json:"type"`
}

type claudeThinking struct {
	Type         string `json:"type"` // "adaptive" or, for older models, "enabled"
	BudgetTokens int    `json:"budget_tokens,omitempty"`
}

type claudeOutput struct {
	Effort string `json:"effort,omitempty"`
}

// oldThinking lists the models that think with a token budget instead of
// adaptive thinking ("claude-opus-4-2…" and "claude-sonnet-4-2…" are the
// dated IDs of Opus 4 and Sonnet 4, like claude-opus-4-20250514).
var oldThinking = []string{"claude-opus-4-5", "claude-opus-4-1", "claude-opus-4-2", "claude-sonnet-4-5", "claude-sonnet-4-2", "claude-haiku-4-5"}

func usesBudgetThinking(model string) bool {
	for _, p := range oldThinking {
		if strings.HasPrefix(model, p) {
			return true
		}
	}
	return false
}

var thinkingBudget = map[string]int{"low": 4000, "medium": 10000, "high": 24000}

// claudeBody turns a chat request into a Messages API request. Temperature
// is not sent: newer Claude models refuse it, and thinking needs the
// default.
func claudeBody(model string, req Request) claudeRequest {
	out := claudeRequest{Model: model, MaxTokens: req.MaxTokens, Stream: true}
	if out.MaxTokens <= 0 {
		out.MaxTokens = claudeMaxTokens
	}
	cache := &CacheControl{Type: "ephemeral"}

	i := 0
	for ; i < len(req.Messages) && req.Messages[i].Role == RoleSystem; i++ {
		if t := req.Messages[i].Content; t != "" {
			out.System = append(out.System, claudeBlock{Type: "text", Text: t})
		}
	}
	if n := len(out.System); n > 0 {
		out.System[n-1].CacheControl = cache
	}
	for _, m := range req.Messages[i:] {
		role, blocks := claudeBlocks(m)
		if len(blocks) == 0 {
			continue
		}
		if n := len(out.Messages); n > 0 && out.Messages[n-1].Role == role {
			out.Messages[n-1].Content = append(out.Messages[n-1].Content, blocks...)
			continue
		}
		out.Messages = append(out.Messages, claudeMessage{Role: role, Content: blocks})
	}
	if len(out.Messages) == 0 || out.Messages[0].Role != RoleUser {
		out.Messages = append([]claudeMessage{{Role: RoleUser, Content: []claudeBlock{{Type: "text", Text: "(start)"}}}}, out.Messages...)
	}
	// Cache the conversation so far: the next step of the same reply reads
	// it from the cache.
	if last := &out.Messages[len(out.Messages)-1]; last.Role == RoleUser {
		for j := len(last.Content) - 1; j >= 0; j-- {
			if len(last.Content[j].Raw) == 0 {
				last.Content[j].CacheControl = cache
				break
			}
		}
	}

	for _, t := range req.Tools {
		schema := t.Function.Parameters
		if len(schema) == 0 || string(schema) == "null" {
			schema = json.RawMessage(`{"type":"object","properties":{}}`)
		}
		out.Tools = append(out.Tools, claudeTool{Name: t.Function.Name, Description: t.Function.Description, InputSchema: schema})
	}
	if n := len(out.Tools); n > 0 {
		out.Tools[n-1].CacheControl = cache
		if req.ToolChoice == "none" {
			out.ToolChoice = &claudeChoice{Type: "none"}
		}
	}

	if req.Reasoning != nil && req.Reasoning.Effort != "" {
		effort := req.Reasoning.Effort
		if usesBudgetThinking(model) {
			b := thinkingBudget[effort]
			if b == 0 {
				b = thinkingBudget["medium"]
			}
			if out.MaxTokens <= b {
				out.MaxTokens = b + claudeMaxTokens/2
			}
			out.Thinking = &claudeThinking{Type: "enabled", BudgetTokens: b}
		} else {
			out.Thinking = &claudeThinking{Type: "adaptive"}
			out.OutputConfig = &claudeOutput{Effort: effort}
		}
	}
	return out
}

// claudeBlocks turns one chat message into content blocks.
func claudeBlocks(m Message) (role string, blocks []claudeBlock) {
	switch m.Role {
	case RoleTool:
		content := m.Content
		if content == "" {
			content = "(no output)"
		}
		return RoleUser, []claudeBlock{{Type: "tool_result", ToolUseID: m.ToolCallID, Content: content}}
	case RoleAssistant:
		blocks = append(blocks, claudeThinkingBlocks(m.ReasoningDetails)...)
		if strings.TrimSpace(m.Content) != "" {
			blocks = append(blocks, claudeBlock{Type: "text", Text: m.Content})
		}
		for _, tc := range m.ToolCalls {
			input := json.RawMessage(tc.Function.Arguments)
			var obj map[string]any
			if json.Unmarshal(input, &obj) != nil || obj == nil {
				input = json.RawMessage(`{}`)
			}
			blocks = append(blocks, claudeBlock{Type: "tool_use", ID: tc.ID, Name: tc.Function.Name, Input: input})
		}
		if len(m.ToolCalls) == 0 && len(blocks) > 0 && blocks[len(blocks)-1].Type != "text" {
			return RoleAssistant, nil // thinking alone can't end a message
		}
		return RoleAssistant, blocks
	}
	// user, and a system message in the middle of the chat (as a note).
	text := m.Content
	if m.Role == RoleSystem && text != "" {
		text = "[Note] " + text
	}
	if strings.TrimSpace(text) != "" {
		blocks = append(blocks, claudeBlock{Type: "text", Text: text})
	}
	for _, p := range m.Parts {
		if b, ok := claudePart(p); ok {
			blocks = append(blocks, b)
		}
	}
	return RoleUser, blocks
}

// claudePart turns an image or PDF part into a block.
func claudePart(p ContentPart) (claudeBlock, bool) {
	switch p.Type {
	case "text":
		if p.Text == "" {
			return claudeBlock{}, false
		}
		return claudeBlock{Type: "text", Text: p.Text}, true
	case "image_url":
		if p.ImageURL == nil {
			return claudeBlock{}, false
		}
		if mt, data, ok := splitDataURL(p.ImageURL.URL); ok {
			return claudeBlock{Type: "image", Source: &claudeSource{Type: "base64", MediaType: mt, Data: data}}, true
		}
		if strings.HasPrefix(p.ImageURL.URL, "https://") {
			return claudeBlock{Type: "image", Source: &claudeSource{Type: "url", URL: p.ImageURL.URL}}, true
		}
	case "file":
		if p.File == nil {
			return claudeBlock{}, false
		}
		if mt, data, ok := splitDataURL(p.File.FileData); ok && mt == "application/pdf" {
			return claudeBlock{Type: "document", Title: p.File.Filename, Source: &claudeSource{Type: "base64", MediaType: mt, Data: data}}, true
		}
	}
	return claudeBlock{}, false
}

// splitDataURL splits "data:<type>;base64,<data>".
func splitDataURL(u string) (mediaType, data string, ok bool) {
	rest, found := strings.CutPrefix(u, "data:")
	if !found {
		return "", "", false
	}
	head, data, found := strings.Cut(rest, ",")
	mediaType, isB64 := strings.CutSuffix(head, ";base64")
	if !found || !isB64 || mediaType == "" {
		return "", "", false
	}
	return mediaType, data, true
}

// claudeThinkingBlocks returns the native thinking blocks among an
// assistant step's ReasoningDetails (blocks from another provider are
// left out).
func claudeThinkingBlocks(raw json.RawMessage) []claudeBlock {
	if len(raw) == 0 {
		return nil
	}
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		return nil
	}
	var out []claudeBlock
	for _, it := range items {
		var head struct {
			Type      string `json:"type"`
			Signature string `json:"signature"`
			Data      string `json:"data"`
		}
		if json.Unmarshal(it, &head) != nil {
			continue
		}
		if (head.Type == "thinking" && head.Signature != "") || (head.Type == "redacted_thinking" && head.Data != "") {
			out = append(out, claudeBlock{Type: head.Type, Raw: it})
		}
	}
	return out
}

// isClaudeThinking reports whether ReasoningDetails holds native Claude
// thinking blocks (they mean nothing to OpenRouter).
func isClaudeThinking(raw json.RawMessage) bool {
	return len(claudeThinkingBlocks(raw)) > 0
}

// ---- stream ----

type claudeUsage struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
}

type claudeEvent struct {
	Type    string `json:"type"`
	Index   int    `json:"index"`
	Message *struct {
		ID    string       `json:"id"`
		Model string       `json:"model"`
		Usage *claudeUsage `json:"usage"`
	} `json:"message"`
	ContentBlock json.RawMessage `json:"content_block"`
	Delta        *struct {
		Type        string `json:"type"`
		Text        string `json:"text"`
		PartialJSON string `json:"partial_json"`
		Thinking    string `json:"thinking"`
		Signature   string `json:"signature"`
		StopReason  string `json:"stop_reason"`
	} `json:"delta"`
	Usage *claudeUsage `json:"usage"`
	Error *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

// claudeBuilt is one content block being streamed.
type claudeBuilt struct {
	kind      string // text, tool_use, thinking, redacted_thinking
	id, name  string
	text      strings.Builder // text, tool input JSON or thinking
	signature string
	data      string
}

// parseClaudeStream reads the Messages API's event stream. started reports
// whether any output arrived (then the request must not be retried).
func parseClaudeStream(r io.Reader, onDelta func(Delta)) (res *Result, started bool, err error) {
	res = &Result{}
	var usage claudeUsage
	blocks := map[int]*claudeBuilt{}
	var content, reasoning strings.Builder

	handle := func(data string) (done bool, err error) {
		var ev claudeEvent
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			return false, fmt.Errorf("decode stream event: %w", err)
		}
		switch ev.Type {
		case "message_start":
			if ev.Message != nil {
				res.GenerationID = ev.Message.ID
				if ev.Message.Model != "" {
					res.Model = ClaudePrefix + ev.Message.Model
				}
				if ev.Message.Usage != nil {
					usage = *ev.Message.Usage
				}
			}
		case "content_block_start":
			started = true
			var cb struct {
				Type      string `json:"type"`
				ID        string `json:"id"`
				Name      string `json:"name"`
				Text      string `json:"text"`
				Thinking  string `json:"thinking"`
				Signature string `json:"signature"`
				Data      string `json:"data"`
			}
			_ = json.Unmarshal(ev.ContentBlock, &cb)
			b := &claudeBuilt{kind: cb.Type, id: cb.ID, name: cb.Name, signature: cb.Signature, data: cb.Data}
			b.text.WriteString(cb.Text + cb.Thinking)
			blocks[ev.Index] = b
			content.WriteString(cb.Text)
			reasoning.WriteString(cb.Thinking)
			if onDelta != nil && (cb.Text != "" || cb.Thinking != "") {
				onDelta(Delta{Content: cb.Text, Reasoning: cb.Thinking})
			}
			if cb.Type == "tool_use" && onDelta != nil {
				onDelta(Delta{Tool: cb.Name})
			}
		case "content_block_delta":
			b := blocks[ev.Index]
			if b == nil || ev.Delta == nil {
				return false, nil
			}
			d := ev.Delta
			switch d.Type {
			case "text_delta":
				b.text.WriteString(d.Text)
				content.WriteString(d.Text)
				if onDelta != nil && d.Text != "" {
					onDelta(Delta{Content: d.Text})
				}
			case "thinking_delta":
				b.text.WriteString(d.Thinking)
				reasoning.WriteString(d.Thinking)
				if onDelta != nil && d.Thinking != "" {
					onDelta(Delta{Reasoning: d.Thinking})
				}
			case "signature_delta":
				b.signature += d.Signature
			case "input_json_delta":
				b.text.WriteString(d.PartialJSON)
				if onDelta != nil {
					onDelta(Delta{Tool: b.name, ToolBytes: b.text.Len()})
				}
			}
		case "message_delta":
			if ev.Delta != nil && ev.Delta.StopReason != "" {
				res.FinishReason = claudeFinish(ev.Delta.StopReason)
			}
			if u := ev.Usage; u != nil {
				usage.OutputTokens = u.OutputTokens
				if u.InputTokens > 0 {
					usage.InputTokens = u.InputTokens
				}
				if u.CacheReadInputTokens > 0 {
					usage.CacheReadInputTokens = u.CacheReadInputTokens
				}
				if u.CacheCreationInputTokens > 0 {
					usage.CacheCreationInputTokens = u.CacheCreationInputTokens
				}
			}
		case "message_stop":
			return true, nil
		case "error":
			e := &APIError{Provider: "anthropic", Message: "stream error"}
			if ev.Error != nil {
				e.Code, e.Message = ev.Error.Type, ev.Error.Message
			}
			return false, e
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
	done := false
	for !done && sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			done, err = flush()
		case strings.HasPrefix(line, "data:"):
			data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
		if err != nil {
			break
		}
	}
	if err == nil && !done {
		if serr := sc.Err(); serr != nil {
			err = fmt.Errorf("read stream: %w", serr)
		} else {
			_, err = flush()
		}
	}
	finishClaude(res, blocks, &content, &reasoning, usage)
	return res, started, err
}

func claudeFinish(stop string) string {
	switch stop {
	case "end_turn", "stop_sequence":
		return "stop"
	case "tool_use":
		return "tool_calls"
	case "max_tokens":
		return "length"
	}
	return stop
}

func finishClaude(res *Result, blocks map[int]*claudeBuilt, content, reasoning *strings.Builder, u claudeUsage) {
	res.Content = content.String()
	res.Reasoning = reasoning.String()
	idx := make([]int, 0, len(blocks))
	for i := range blocks {
		idx = append(idx, i)
	}
	sort.Ints(idx)
	var thinking []map[string]any
	for _, i := range idx {
		b := blocks[i]
		switch b.kind {
		case "tool_use":
			args := b.text.String()
			if strings.TrimSpace(args) == "" {
				args = "{}"
			}
			id := b.id
			if id == "" {
				id = fmt.Sprintf("call_%d", i)
			}
			res.ToolCalls = append(res.ToolCalls, ToolCall{ID: id, Type: "function", Function: FunctionCall{Name: b.name, Arguments: args}})
		case "thinking":
			thinking = append(thinking, map[string]any{"type": "thinking", "thinking": b.text.String(), "signature": b.signature})
		case "redacted_thinking":
			thinking = append(thinking, map[string]any{"type": "redacted_thinking", "data": b.data})
		}
	}
	if len(thinking) > 0 {
		res.ReasoningDetails, _ = json.Marshal(thinking)
	}
	res.Usage = Usage{
		PromptTokens:     u.InputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens,
		CompletionTokens: u.OutputTokens,
	}
	res.Usage.TotalTokens = res.Usage.PromptTokens + res.Usage.CompletionTokens
	if u.CacheReadInputTokens > 0 || u.CacheCreationInputTokens > 0 {
		res.Usage.PromptDetails = &PromptDetails{CachedTokens: u.CacheReadInputTokens, CacheWriteTokens: u.CacheCreationInputTokens}
	}
}
