package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// claudeSSE writes Anthropic-style events ("event: x" + "data: {...}").
func claudeSSE(events ...string) string {
	var b strings.Builder
	for _, e := range events {
		var head struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal([]byte(e), &head)
		fmt.Fprintf(&b, "event: %s\ndata: %s\n\n", head.Type, e)
	}
	return b.String()
}

func TestIsClaude(t *testing.T) {
	for m, want := range map[string]bool{"claude/claude-opus-5-6": true, "claude/": false, "anthropic/claude-opus-5-6": false, "local/claude": false} {
		if IsClaude(m) != want {
			t.Errorf("IsClaude(%q) = %v", m, !want)
		}
	}
}

func TestClaudeStream_TextToolsThinkingAndCost(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/messages" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.Header.Get("x-api-key") != "sk-ant-test" || r.Header.Get("anthropic-version") != anthropicVersion {
			t.Errorf("headers = %v", r.Header)
		}
		if r.Header.Get("Authorization") != "" {
			t.Error("the Anthropic key must not go in Authorization")
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, claudeSSE(
			`{"type":"message_start","message":{"id":"msg_1","model":"claude-opus-5-6","usage":{"input_tokens":1000,"cache_creation_input_tokens":2000,"cache_read_input_tokens":3000,"output_tokens":1}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Let me "}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"check."}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig1"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"ping"}`,
			`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Hel"}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"lo"}}`,
			`{"type":"content_block_stop","index":1}`,
			`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"toolu_1","name":"search","input":{}}}`,
			`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"q\":"}}`,
			`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"\"go\"}"}}`,
			`{"type":"content_block_stop","index":2}`,
			`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":500}}`,
			`{"type":"message_stop"}`,
		))
	}))
	defer srv.Close()

	c := &Client{AnthropicURL: srv.URL}
	c.SetAnthropicKey("sk-ant-test")
	temp := 0.2
	var text, thinking strings.Builder
	var tool string
	res, err := c.StreamChat(context.Background(), Request{
		Model:       "claude/claude-opus-5-6",
		Temperature: &temp,
		Reasoning:   &Reasoning{Effort: "high"},
		Messages:    []Message{{Role: RoleSystem, Content: "You are Sam."}, {Role: RoleUser, Content: "hi"}},
		Tools:       []Tool{{Type: "function", Function: ToolFunction{Name: "search", Parameters: json.RawMessage(`{"type":"object"}`)}}},
	}, func(d Delta) {
		text.WriteString(d.Content)
		thinking.WriteString(d.Reasoning)
		if d.Tool != "" {
			tool = d.Tool
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if got["model"] != "claude-opus-5-6" || got["stream"] != true {
		t.Errorf("model/stream = %v %v", got["model"], got["stream"])
	}
	if _, ok := got["temperature"]; ok {
		t.Error("temperature must not be sent to Claude")
	}
	if th, _ := got["thinking"].(map[string]any); th["type"] != "adaptive" {
		t.Errorf("thinking = %v", got["thinking"])
	}
	if oc, _ := got["output_config"].(map[string]any); oc["effort"] != "high" {
		t.Errorf("output_config = %v", got["output_config"])
	}
	if res.Content != "Hello" || text.String() != "Hello" || thinking.String() != "Let me check." || tool != "search" {
		t.Errorf("content %q streamed %q thinking %q tool %q", res.Content, text.String(), thinking.String(), tool)
	}
	if res.Model != "claude/claude-opus-5-6" || res.GenerationID != "msg_1" || res.FinishReason != "tool_calls" {
		t.Errorf("model %q id %q finish %q", res.Model, res.GenerationID, res.FinishReason)
	}
	if len(res.ToolCalls) != 1 || res.ToolCalls[0].ID != "toolu_1" || res.ToolCalls[0].Function.Arguments != `{"q":"go"}` {
		t.Errorf("tool calls = %+v", res.ToolCalls)
	}
	if !strings.Contains(string(res.ReasoningDetails), `"signature":"sig1"`) {
		t.Errorf("thinking blocks = %s", res.ReasoningDetails)
	}
	u := res.Usage
	if u.PromptTokens != 6000 || u.CompletionTokens != 500 || u.Cached() != 3000 || u.PromptDetails.CacheWriteTokens != 2000 {
		t.Errorf("usage = %+v %+v", u, u.PromptDetails)
	}
	// Opus 5.6: 1000×$4 + 2000×$5 + 3000×$0.20 + 500×$20, per million.
	want := (1000*4 + 2000*5 + 3000*0.20 + 500*20) / 1e6
	if math.Abs(u.Cost-want) > 1e-12 {
		t.Errorf("cost = %v, want %v", u.Cost, want)
	}
}

func TestClaudeBody_Messages(t *testing.T) {
	req := Request{
		Messages: []Message{
			{Role: RoleSystem, Content: "rules"},
			{Role: RoleSystem, Content: "about me"},
			{Role: RoleUser, Content: "look", Parts: []ContentPart{
				{Type: "image_url", ImageURL: &ImageURL{URL: "data:image/png;base64,AAAA"}},
				{Type: "file", File: &FileData{Filename: "cv.pdf", FileData: "data:application/pdf;base64,BBBB"}},
			}},
			{Role: RoleAssistant, Content: "", ReasoningDetails: json.RawMessage(`[{"type":"thinking","thinking":"hm","signature":"s"},{"type":"reasoning.text","text":"other"}]`),
				ToolCalls: []ToolCall{{ID: "t1", Type: "function", Function: FunctionCall{Name: "a", Arguments: `{"x":1}`}},
					{ID: "t2", Type: "function", Function: FunctionCall{Name: "b", Arguments: `not json`}}}},
			{Role: RoleTool, ToolCallID: "t1", Content: "one"},
			{Role: RoleTool, ToolCallID: "t2", Content: ""},
			{Role: RoleSystem, Content: "be short"},
		},
		ToolChoice: "none",
		Tools:      []Tool{{Function: ToolFunction{Name: "a"}}, {Function: ToolFunction{Name: "b"}}},
	}
	body := claudeBody("claude-sonnet-5-6", req)
	raw, _ := json.Marshal(body)
	s := string(raw)
	if len(body.System) != 2 || body.System[1].CacheControl == nil || body.System[0].CacheControl != nil {
		t.Errorf("system = %+v", body.System)
	}
	if len(body.Messages) != 3 {
		t.Fatalf("messages = %s", s)
	}
	user := body.Messages[0]
	if user.Content[1].Type != "image" || user.Content[1].Source.MediaType != "image/png" ||
		user.Content[2].Type != "document" || user.Content[2].Title != "cv.pdf" {
		t.Errorf("user blocks = %s", s)
	}
	asst := body.Messages[1]
	if len(asst.Content) != 3 || asst.Content[0].Type != "thinking" || asst.Content[2].Type != "tool_use" || string(asst.Content[2].Input) != `{}` {
		t.Errorf("assistant blocks = %s", s)
	}
	if strings.Contains(s, "reasoning.text") {
		t.Error("another provider's thinking was sent to Claude")
	}
	// Both tool results and the later note go in one user message.
	res := body.Messages[2]
	if res.Role != RoleUser || len(res.Content) != 3 || res.Content[0].ToolUseID != "t1" || res.Content[1].Content != "(no output)" ||
		res.Content[2].Text != "[Note] be short" || res.Content[2].CacheControl == nil {
		t.Errorf("tool results = %s", s)
	}
	if body.Tools[1].CacheControl == nil || string(body.Tools[0].InputSchema) != `{"type":"object","properties":{}}` {
		t.Errorf("tools = %s", s)
	}
	if body.ToolChoice == nil || body.ToolChoice.Type != "none" || body.MaxTokens != claudeMaxTokens || body.Thinking != nil {
		t.Errorf("choice/max/thinking = %s", s)
	}
}

func TestClaudeBody_OldModelThinksWithBudget(t *testing.T) {
	body := claudeBody("claude-haiku-4-5-20251001", Request{Reasoning: &Reasoning{Effort: "low"}, Messages: []Message{{Role: RoleUser, Content: "x"}}})
	if body.Thinking == nil || body.Thinking.Type != "enabled" || body.Thinking.BudgetTokens != 4000 || body.OutputConfig != nil {
		t.Errorf("thinking = %+v, output = %+v", body.Thinking, body.OutputConfig)
	}
	if body.MaxTokens <= body.Thinking.BudgetTokens {
		t.Errorf("max_tokens %d must be above the budget", body.MaxTokens)
	}
}

func TestClaude_RetriesWhenOverloaded(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(529)
			fmt.Fprint(w, `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`)
			return
		}
		fmt.Fprint(w, claudeSSE(
			`{"type":"message_start","message":{"id":"m","model":"claude-haiku-5-5","usage":{"input_tokens":5}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"ok"}}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}`,
			`{"type":"message_stop"}`,
		))
	}))
	defer srv.Close()
	c := &Client{AnthropicURL: srv.URL, MaxRetryAfter: 1}
	c.SetAnthropicKey("k")
	res, err := c.StreamChat(context.Background(), Request{Model: "claude/claude-haiku-5-5", Messages: []Message{{Role: RoleUser, Content: "x"}}}, nil)
	if err != nil || res.Content != "ok" || calls.Load() != 2 {
		t.Fatalf("res %+v err %v calls %d", res, err, calls.Load())
	}
}

func TestClaude_ErrorsAndBackupModel(t *testing.T) {
	claude := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		fmt.Fprint(w, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`)
	}))
	defer claude.Close()
	var orModel atomic.Value
	or := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req Request
		_ = json.NewDecoder(r.Body).Decode(&req)
		orModel.Store(req.Model)
		fmt.Fprint(w, sse(`{"id":"g","model":"openai/gpt-5","choices":[{"delta":{"content":"from backup"},"finish_reason":"stop"}]}`, "[DONE]"))
	}))
	defer or.Close()

	c := &Client{BaseURL: or.URL, APIKey: "or", AnthropicURL: claude.URL}
	c.SetAnthropicKey("bad")
	msgs := []Message{{Role: RoleUser, Content: "x"}}

	_, err := c.StreamChat(context.Background(), Request{Model: "claude/claude-opus-5-6", Messages: msgs}, nil)
	if err == nil || !strings.Contains(err.Error(), "anthropic: HTTP 401: invalid x-api-key") {
		t.Fatalf("err = %v", err)
	}
	res, err := c.StreamChat(context.Background(), Request{Model: "claude/claude-opus-5-6",
		Models: []string{"claude/claude-opus-5-6", "openai/gpt-5"}, Messages: msgs}, nil)
	if err != nil || res.Content != "from backup" || orModel.Load() != "openai/gpt-5" {
		t.Fatalf("backup: res %+v err %v model %v", res, err, orModel.Load())
	}

	c.SetAnthropicKey("")
	if _, err := c.StreamChat(context.Background(), Request{Model: "claude/claude-opus-5-6", Messages: msgs}, nil); err != ErrNoClaudeKey {
		t.Errorf("no key: err = %v", err)
	}
}

func TestOpenRouterGetsNoClaudeThinkingOrFallbacks(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		fmt.Fprint(w, sse(`{"id":"g","choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`, "[DONE]"))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, APIKey: "k"}
	_, err := c.StreamChat(context.Background(), Request{Model: "openai/gpt-5",
		Models: []string{"openai/gpt-5", "claude/claude-opus-5-6"},
		Messages: []Message{{Role: RoleUser, Content: "x"},
			{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "1", Type: "function", Function: FunctionCall{Name: "a", Arguments: "{}"}}},
				ReasoningDetails: json.RawMessage(`[{"type":"thinking","thinking":"t","signature":"s"}]`)},
			{Role: RoleTool, ToolCallID: "1", Content: "r"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got["models"]; ok {
		t.Errorf("models = %v (claude/ can't be an OpenRouter fallback)", got["models"])
	}
	raw, _ := json.Marshal(got["messages"])
	if strings.Contains(string(raw), "reasoning_details") {
		t.Errorf("Claude thinking went to OpenRouter: %s", raw)
	}
}

func TestListClaudeModels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" || r.Header.Get("x-api-key") != "k" {
			t.Errorf("%s %v", r.URL.Path, r.Header)
		}
		fmt.Fprint(w, `{"data":[
			{"id":"claude-opus-5-6","display_name":"Claude Opus 5.6","max_input_tokens":1000000},
			{"id":"claude-haiku-4-5-20251001","display_name":"Claude Haiku 4.5"},
			{"id":"claude-opus-5-7","display_name":"Claude Opus 5.7"}],"has_more":false}`)
	}))
	defer srv.Close()
	c := &Client{AnthropicURL: srv.URL}
	if _, err := c.ListClaudeModels(context.Background()); err != ErrNoClaudeKey {
		t.Errorf("no key: %v", err)
	}
	c.SetAnthropicKey("k")
	ms, err := c.ListClaudeModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 2 || ms[0].ID != "claude/claude-haiku-4-5-20251001" || ms[0].Price.Input != 1 ||
		ms[1].Name != "Claude Opus 5.6" || ms[1].ContextLength != 1000000 {
		t.Errorf("models = %+v (a model without a known price is left out)", ms)
	}
}

func TestClaudeCost(t *testing.T) {
	short := Usage{PromptTokens: 50_000, CompletionTokens: 1000}
	if got, want := ClaudeCost("claude/claude-haiku-5-5", short), (50_000*0.10+1000*0.50)/1e6; math.Abs(got-want) > 1e-12 {
		t.Errorf("Haiku 5.5 short prompt: %v, want %v", got, want)
	}
	long := Usage{PromptTokens: 150_000, CompletionTokens: 1000}
	if got, want := ClaudeCost("claude/claude-haiku-5-5", long), (150_000*0.50+1000*2.50)/1e6; math.Abs(got-want) > 1e-12 {
		t.Errorf("Haiku 5.5 long prompt: %v, want %v", got, want)
	}
	if ClaudeCost("claude/claude-opus-4-20250514", Usage{CompletionTokens: 1e6}) != 75 {
		t.Error("Opus 4 dated ID")
	}
	if ClaudeCost("claude/claude-opus-5-7", Usage{CompletionTokens: 1e6}) != 0 {
		t.Error("an unknown model must not get an older model's price")
	}
}
