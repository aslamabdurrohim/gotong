package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestSplitConnAndConnModel(t *testing.T) {
	for _, tc := range []struct {
		id, provider, conn, rest string
		ok                       bool
	}{
		{"openrouter@work/openai/gpt-5.6", "openrouter", "work", "openai/gpt-5.6", true},
		{"anthropic@me/claude-opus-5-6", "anthropic", "me", "claude-opus-5-6", true},
		{"openai/gpt-5.6", "", "", "", false},
		{"local@pc2/qwen3:8b", "", "", "", false}, // local servers are not connections
		{"nobody@x/m", "", "", "", false},
		{"openrouter@/m", "", "", "", false},
	} {
		p, c, r, ok := SplitConn(tc.id)
		if ok != tc.ok || p != tc.provider || c != tc.conn || r != tc.rest {
			t.Errorf("SplitConn(%q) = %q %q %q %v", tc.id, p, c, r, ok)
		}
	}
	if ConnModel("openrouter", "openrouter", "openai/gpt-5.6") != "openai/gpt-5.6" ||
		ConnModel("anthropic", "anthropic", "claude-opus-5-6") != "claude/claude-opus-5-6" ||
		ConnModel("openrouter", "work", "openai/gpt-5.6") != "openrouter@work/openai/gpt-5.6" {
		t.Error("ConnModel: the first connection keeps the short IDs, others name their connection")
	}
	for id, want := range map[string]string{
		"openai/gpt-5.6": "openrouter", "claude/claude-opus-5-6": "anthropic", "local/llama": "local",
		"local@pc2/q": "local@pc2", "openrouter@work/openai/gpt-5.6": "work",
	} {
		if got := ConnOf(id); got != want {
			t.Errorf("ConnOf(%q) = %q, want %q", id, got, want)
		}
	}
}

// keyedOpenRouter is a fake OpenRouter that records which key asked for
// which model, and fails models that start with "bad/".
func keyedOpenRouter(t *testing.T) (*httptest.Server, func() []string) {
	var mu sync.Mutex
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req Request
		_ = json.NewDecoder(r.Body).Decode(&req)
		mu.Lock()
		calls = append(calls, fmt.Sprintf("%s %s %v", strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), req.Model, req.Models))
		mu.Unlock()
		if strings.HasPrefix(req.Model, "bad/") {
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":{"message":"no such model"}}`)
			return
		}
		fmt.Fprintf(w, "%s", sse(fmt.Sprintf(`{"id":"g","model":%q,"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"cost":0.5}}`, req.Model), "[DONE]"))
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), calls...) }
}

func TestConn_OpenRouterKeysAreKeptApart(t *testing.T) {
	srv, calls := keyedOpenRouter(t)
	c := &Client{BaseURL: srv.URL, APIKey: "default-key"}
	c.SetConns([]Conn{{ID: "work", Provider: ProviderOpenRouter, Key: "work-key"}})
	msgs := []Message{{Role: RoleUser, Content: "x"}}

	res, err := c.StreamChat(context.Background(), Request{Model: "openrouter@work/openai/gpt-5.6",
		Models: []string{"openrouter@work/openai/gpt-5.6", "openrouter@work/google/gemini", "openai/gpt-4o-mini"}, Messages: msgs}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Model != "openrouter@work/openai/gpt-5.6" || res.Usage.Cost != 0.5 {
		t.Errorf("model %q cost %v: the reply must say which key paid", res.Model, res.Usage.Cost)
	}
	// Only the backup on the same key goes to OpenRouter as a fallback.
	if got := calls(); len(got) != 1 || got[0] != "work-key openai/gpt-5.6 [openai/gpt-5.6 google/gemini]" {
		t.Errorf("calls = %q", got)
	}

	if _, err := c.StreamChat(context.Background(), Request{Model: "openai/gpt-4o-mini", Messages: msgs}, nil); err != nil {
		t.Fatal(err)
	}
	if got := calls(); got[len(got)-1] != "default-key openai/gpt-4o-mini []" {
		t.Errorf("plain IDs use the default key: %q", got)
	}

	if _, err := c.StreamChat(context.Background(), Request{Model: "openrouter@gone/openai/gpt-5.6", Messages: msgs}, nil); err == nil ||
		!strings.Contains(err.Error(), `no openrouter connection "gone"`) {
		t.Errorf("missing connection: %v", err)
	}
}

func TestConn_BackupOnAnotherKey(t *testing.T) {
	srv, calls := keyedOpenRouter(t)
	c := &Client{BaseURL: srv.URL, APIKey: "default-key"}
	c.SetConns([]Conn{{ID: "work", Provider: ProviderOpenRouter, Key: "work-key"}})
	res, err := c.StreamChat(context.Background(), Request{Model: "openrouter@work/bad/model",
		Models: []string{"openrouter@work/bad/model", "openai/gpt-4o-mini"}, Messages: []Message{{Role: RoleUser, Content: "x"}}}, nil)
	if err != nil || res.Model != "openai/gpt-4o-mini" {
		t.Fatalf("res %+v err %v", res, err)
	}
	if got := calls(); len(got) != 2 || !strings.HasPrefix(got[1], "default-key openai/gpt-4o-mini") {
		t.Errorf("calls = %q", got)
	}
}

func TestConn_AnthropicConnection(t *testing.T) {
	var key string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key = r.Header.Get("x-api-key")
		if r.URL.Path == "/models" {
			fmt.Fprint(w, `{"data":[{"id":"claude-haiku-5-5","display_name":"Claude Haiku 5.5"}]}`)
			return
		}
		fmt.Fprint(w, claudeSSE(
			`{"type":"message_start","message":{"id":"m","model":"claude-haiku-5-5","usage":{"input_tokens":10}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"hi"}}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}`,
			`{"type":"message_stop"}`))
	}))
	defer srv.Close()
	c := &Client{AnthropicURL: srv.URL}
	c.SetConns([]Conn{{ID: "work", Provider: ProviderAnthropic, Key: "sk-ant-work"}})
	res, err := c.StreamChat(context.Background(), Request{Model: "anthropic@work/claude-haiku-5-5", Messages: []Message{{Role: RoleUser, Content: "x"}}}, nil)
	if err != nil || res.Content != "hi" || key != "sk-ant-work" || res.Model != "anthropic@work/claude-haiku-5-5" || res.Usage.Cost == 0 {
		t.Fatalf("res %+v err %v key %q", res, err, key)
	}
	ms, err := c.ListClaudeModelsOn(context.Background(), "work")
	if err != nil || len(ms) != 1 || ms[0].ID != "anthropic@work/claude-haiku-5-5" {
		t.Errorf("models %+v err %v", ms, err)
	}
}

func TestConn_LocalModelFallsBackToBackup(t *testing.T) {
	srv, _ := keyedOpenRouter(t)
	c := &Client{BaseURL: srv.URL, APIKey: "k"}
	c.SetLocalServers([]LocalServer{{URL: "http://127.0.0.1:1"}}) // nothing listens there
	c.MaxRetries = -1
	res, err := c.StreamChat(context.Background(), Request{Model: "local/llama", Models: []string{"local/llama", "openai/gpt-4o-mini"},
		Messages: []Message{{Role: RoleUser, Content: "x"}}}, nil)
	if err != nil || res.Model != "openai/gpt-4o-mini" {
		t.Fatalf("a local model that fails uses the backup: res %+v err %v", res, err)
	}
}
