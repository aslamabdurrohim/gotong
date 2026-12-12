package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func sse(lines ...string) string {
	var b strings.Builder
	for _, l := range lines {
		if strings.HasPrefix(l, ":") {
			b.WriteString(l + "\n\n")
			continue
		}
		b.WriteString("data: " + l + "\n\n")
	}
	return b.String()
}

func TestStreamChat_ContentAndUsage(t *testing.T) {
	var gotReq Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer k" {
			t.Errorf("auth = %q", got)
		}
		if got := r.Header.Get("X-OpenRouter-Title"); got != "Gotong" {
			t.Errorf("title = %q", got)
		}
		_ = json.NewDecoder(r.Body).Decode(&gotReq)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, sse(
			": OPENROUTER PROCESSING",
			`{"id":"gen-1","model":"m","choices":[{"delta":{"role":"assistant","content":"Hel"}}]}`,
			`{"id":"gen-1","choices":[{"delta":{"content":"lo"},"finish_reason":"stop"}]}`,
			`{"id":"gen-1","choices":[{"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5,"cost":0.0001}}`,
			"[DONE]",
		))
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, APIKey: "k", AppTitle: "Gotong"}
	var streamed strings.Builder
	res, err := c.StreamChat(context.Background(), Request{Model: "m", Messages: []Message{{Role: RoleUser, Content: "hi"}}},
		func(d Delta) { streamed.WriteString(d.Content) })
	if err != nil {
		t.Fatal(err)
	}
	if !gotReq.Stream {
		t.Error("stream flag not set")
	}
	if res.Content != "Hello" || streamed.String() != "Hello" {
		t.Errorf("content = %q, streamed = %q", res.Content, streamed.String())
	}
	if res.FinishReason != "stop" || res.GenerationID != "gen-1" {
		t.Errorf("finish=%q id=%q", res.FinishReason, res.GenerationID)
	}
	if res.Usage.TotalTokens != 5 || res.Usage.Cost != 0.0001 {
		t.Errorf("usage = %+v", res.Usage)
	}
}

func TestStreamChat_FragmentedToolCalls(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, sse(
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_a","type":"function","function":{"name":"get_time","arguments":""}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"tz\":"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":1,"id":"call_b","type":"function","function":{"name":"echo","arguments":"{}"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"Asia/Jakarta\"}"}}]},"finish_reason":"tool_calls"}]}`,
			"[DONE]",
		))
	}))
	defer srv.Close()

	res, err := (&Client{BaseURL: srv.URL, APIKey: "k"}).StreamChat(context.Background(), Request{Model: "m"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.ToolCalls) != 2 {
		t.Fatalf("got %d tool calls", len(res.ToolCalls))
	}
	a, b := res.ToolCalls[0], res.ToolCalls[1]
	if a.ID != "call_a" || a.Function.Name != "get_time" || a.Function.Arguments != `{"tz":"Asia/Jakarta"}` {
		t.Errorf("call a = %+v", a)
	}
	if b.ID != "call_b" || b.Function.Name != "echo" {
		t.Errorf("call b = %+v", b)
	}
	if res.FinishReason != "tool_calls" {
		t.Errorf("finish = %q", res.FinishReason)
	}
}

func TestStreamChat_MidStreamError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, sse(
			`{"choices":[{"delta":{"content":"partial"}}]}`,
			`{"error":{"code":"server_error","message":"provider died"}}`,
		))
	}))
	defer srv.Close()

	res, err := (&Client{BaseURL: srv.URL, APIKey: "k"}).StreamChat(context.Background(), Request{Model: "m"}, nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Message != "provider died" {
		t.Fatalf("err = %v", err)
	}
	if res == nil || res.Content != "partial" {
		t.Errorf("partial content should be kept, got %+v", res)
	}
}

func TestStreamChat_RetriesThenFails(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if n == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(429)
			fmt.Fprint(w, `{"error":{"code":429,"message":"slow down"}}`)
			return
		}
		w.WriteHeader(401)
		fmt.Fprint(w, `{"error":{"code":401,"message":"bad key"}}`)
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, APIKey: "k", MaxRetryAfter: 1}
	_, err := c.StreamChat(context.Background(), Request{Model: "m"}, nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 401 || apiErr.Message != "bad key" {
		t.Fatalf("err = %v", err)
	}
	if calls.Load() != 2 {
		t.Errorf("calls = %d, want 2 (one retry on 429, none on 401)", calls.Load())
	}
}

func TestListModels_ToolsFilter(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("supported_parameters") != "tools" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
		fmt.Fprint(w, `{"data":[{"id":"a/b","name":"B","supported_parameters":["tools","temperature"]}]}`)
	}))
	defer srv.Close()

	ms, err := (&Client{BaseURL: srv.URL, APIKey: "k"}).ListModels(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 1 || !ms[0].SupportsTools() {
		t.Fatalf("models = %+v", ms)
	}
}

func TestIdleTimeoutStopsStuckStream(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Hel\"}}]}\n\n")
		w.(http.Flusher).Flush()
		select { // then goes silent
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	c := &Client{BaseURL: srv.URL, APIKey: "k", IdleTimeout: 150 * time.Millisecond}
	start := time.Now()
	res, err := c.StreamChat(context.Background(), Request{Model: "m"}, nil)
	if !errors.Is(err, ErrIdle) {
		t.Fatalf("err = %v, want ErrIdle", err)
	}
	if res == nil || res.Content != "Hel" {
		t.Fatalf("partial content lost: %+v", res)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatal("took too long")
	}
}

func TestIdleTimeoutKeptAliveByComments(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for i := 0; i < 4; i++ { // keep-alives slower than nothing, faster than the timeout
			fmt.Fprint(w, ": OPENROUTER PROCESSING\n\n")
			w.(http.Flusher).Flush()
			time.Sleep(80 * time.Millisecond)
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, APIKey: "k", IdleTimeout: 200 * time.Millisecond}
	res, err := c.StreamChat(context.Background(), Request{Model: "m"}, nil)
	if err != nil || res.Content != "ok" {
		t.Fatalf("res %+v err %v", res, err)
	}
}

func TestSetAPIKey(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, sse(`{"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`, "[DONE]"))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, APIKey: "old"}
	req := Request{Model: "m", Messages: []Message{{Role: RoleUser, Content: "hi"}}}
	if _, err := c.StreamChat(context.Background(), req, nil); err != nil {
		t.Fatal(err)
	}
	c.SetAPIKey("new")
	if _, err := c.StreamChat(context.Background(), req, nil); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "Bearer old" || got[1] != "Bearer new" {
		t.Fatalf("auth headers = %v", got)
	}
}

func TestStreamChat_PromptCache(t *testing.T) {
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		bodies = append(bodies, m)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, sse(
			`{"id":"g","choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`,
			`{"id":"g","choices":[],"usage":{"prompt_tokens":1000,"completion_tokens":2,"total_tokens":1002,"cost":0.001,"prompt_tokens_details":{"cached_tokens":900,"cache_write_tokens":0}}}`,
			"[DONE]",
		))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, APIKey: "k"}
	var total Usage
	for _, model := range []string{"anthropic/claude-sonnet-4.5", "~anthropic/claude-sonnet-latest", "openai/gpt-4o-mini"} {
		res, err := c.StreamChat(context.Background(), Request{Model: model, Messages: []Message{{Role: RoleUser, Content: "hi"}}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		total = total.Add(res.Usage)
	}
	for i, want := range []bool{true, true, false} {
		cc, ok := bodies[i]["cache_control"].(map[string]any)
		if ok != want || (ok && cc["type"] != "ephemeral") {
			t.Errorf("request %d: cache_control = %v, want %v", i, bodies[i]["cache_control"], want)
		}
	}
	if total.Cached() != 2700 || total.PromptTokens != 3000 {
		t.Errorf("usage = %+v cached %d", total, total.Cached())
	}
	if (Usage{}).Cached() != 0 || (Usage{}).Add(Usage{}).PromptDetails != nil {
		t.Error("no cache details should stay nil")
	}
}
