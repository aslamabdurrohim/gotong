package llm

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIsContextOverflow(t *testing.T) {
	for _, c := range []struct {
		err  error
		want bool
	}{
		{&APIError{Status: 400, Code: "context_length_exceeded", Message: "Your input exceeds the context window of this model."}, true},
		{&APIError{Provider: "anthropic", Status: 400, Message: "prompt is too long: 210000 tokens > 200000 maximum"}, true},
		{&APIError{Status: 400, Message: "the request exceeds the available context size, try increasing it"}, true},  // llama.cpp
		{&APIError{Status: 400, Message: "The input token count exceeds the maximum number of tokens allowed"}, true}, // Gemini
		{&APIError{Status: 413, Message: "Request too large"}, true},
		{&APIError{Status: 0, Code: 400, Message: "This model's maximum context length is 8192 tokens"}, true},
		{&APIError{Status: 429, Message: "too many tokens per minute"}, false}, // a rate limit, not the window
		{&APIError{Status: 400, Message: "invalid tool schema"}, false},
		{fmt.Errorf("dial tcp: context length"), false}, // not the model's own answer
	} {
		if got := IsContextOverflow(c.err); got != c.want {
			t.Errorf("%v: %v, want %v", c.err, got, c.want)
		}
	}
}

func TestModelContext(t *testing.T) {
	var m Model
	if m.Context() != 0 {
		t.Error("unknown should be 0")
	}
	m.ContextLength = 1_000_000
	m.TopProvider.ContextLength = 400_000
	if m.Context() != 400_000 {
		t.Errorf("the smaller counts: %d", m.Context())
	}
	m.TopProvider.ContextLength = 0
	if m.Context() != 1_000_000 {
		t.Errorf("no provider number: %d", m.Context())
	}
}

// Providers give the size under different names; Gemini and Qwen in their
// own APIs next to the OpenAI-style one.
func TestListChatModelInfo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models": // xAI / Kimi / Mistral / vLLM style
			fmt.Fprint(w, `{"data":[{"id":"grok","context_length":256000},{"id":"mistral-large","max_context_length":128000},{"id":"vllm-model","max_model_len":32768},{"id":"plain"}]}`)
		case "/v1beta/openai/models": // Gemini's OpenAI-style list: no sizes
			fmt.Fprint(w, `{"data":[{"id":"models/gemini-x"},{"id":"models/gemini-y"}]}`)
		case "/v1beta/models": // Gemini's own API
			if r.Header.Get("x-goog-api-key") != "AIza-test" {
				http.Error(w, "no key", 403)
				return
			}
			fmt.Fprint(w, `{"models":[{"name":"models/gemini-x","inputTokenLimit":1048576}]}`)
		case "/compatible-mode/v1/models": // Qwen's OpenAI-style list
			fmt.Fprint(w, `{"data":[{"id":"qwen-max"},{"id":"qwen-unknown"}]}`)
		case "/api/v1/models": // Qwen's own list
			if r.Header.Get("Authorization") != "Bearer sk-q" {
				http.Error(w, "no key", 401)
				return
			}
			fmt.Fprint(w, `{"output":{"total":1,"models":[{"model":"qwen-max","model_info":{"context_window":131072,"max_input_tokens":129024}}]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &Client{}
	c.SetConns([]Conn{
		{ID: "x", Provider: ProviderXAI, Key: "xai-k", BaseURL: srv.URL + "/v1"},
		{ID: "g", Provider: ProviderGemini, Key: "AIza-test", BaseURL: srv.URL + "/v1beta/openai"},
		{ID: "q", Provider: ProviderQwen, Key: "sk-q", BaseURL: srv.URL + "/compatible-mode/v1"},
	})
	check := func(conn string, want map[string]int) {
		t.Helper()
		ms, err := c.ListChatModelInfo(context.Background(), conn)
		if err != nil {
			t.Fatal(conn, err)
		}
		got := map[string]int{}
		for _, m := range ms {
			got[m.ID] = m.Context
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: %v, want %v", conn, got, want)
		}
	}
	check("x", map[string]int{"grok": 256000, "mistral-large": 128000, "vllm-model": 32768, "plain": 0})
	check("g", map[string]int{"gemini-x": 1048576, "gemini-y": 0})
	check("q", map[string]int{"qwen-max": 129024, "qwen-unknown": 0}) // the input limit, below the whole window
}

// Local servers: the size a model is loaded with, from LM Studio or
// llama.cpp when Ollama's /api/ps isn't there.
func TestLocalContexts_LMStudioAndLlamaCpp(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/lms/api/v0/models":
			fmt.Fprint(w, `{"data":[{"id":"qwen3-8b","state":"loaded","max_context_length":131072,"loaded_context_length":4096},{"id":"other","state":"not-loaded","max_context_length":32768}]}`)
		case "/llama/props":
			fmt.Fprint(w, `{"default_generation_settings":{"n_ctx":8192}}`)
		case "/llama/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"gemma.gguf"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &Client{}
	c.SetLocalURL(srv.URL + "/lms/v1")
	m, err := c.LocalContexts(context.Background())
	if err != nil || fmt.Sprint(m) != "map[local/qwen3-8b:4096]" {
		t.Errorf("LM Studio: %v, %v", m, err)
	}
	c.SetLocalURL(srv.URL + "/llama/v1")
	m, err = c.LocalContexts(context.Background())
	if err != nil || fmt.Sprint(m) != "map[local/gemma.gguf:8192]" {
		t.Errorf("llama.cpp: %v, %v", m, err)
	}
}
