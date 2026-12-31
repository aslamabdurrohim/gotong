package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestChatProvider_StreamCostAndModels(t *testing.T) {
	var got map[string]any
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		if r.Header.Get("X-Title") != "" || r.Header.Get("HTTP-Referer") != "" {
			t.Error("OpenRouter's headers must not go to other providers")
		}
		if r.URL.Path == "/models" {
			fmt.Fprint(w, `{"data":[{"id":"models/gemini-x"},{"id":"gpt-5.6"}]}`)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		fmt.Fprint(w, sse(`{"id":"c","model":"gpt-5.6-2026","choices":[{"delta":{"content":"hi"},"finish_reason":"stop"}]}`,
			`{"id":"c","choices":[],"usage":{"prompt_tokens":1000,"completion_tokens":100,"prompt_tokens_details":{"cached_tokens":400}}}`, "[DONE]"))
	}))
	defer srv.Close()
	c := &Client{APIKey: "or", AppTitle: "Gotong", PriceOf: func(p, m string) (ChatPrice, bool) {
		if p == "openai" && m == "gpt-5.6" {
			return ChatPrice{Input: 2, Output: 10, CacheRead: 0.2}, true
		}
		return ChatPrice{}, false
	}}
	c.SetConns([]Conn{{ID: "openai", Provider: ProviderOpenAI, Key: "sk-test", BaseURL: srv.URL}})
	res, err := c.StreamChat(context.Background(), Request{Model: "openai@openai/gpt-5.6", Reasoning: &Reasoning{Effort: "low"},
		Models:   []string{"openai@openai/gpt-5.6", "openai/gpt-4o"},
		Messages: []Message{{Role: RoleUser, Content: "x", Parts: []ContentPart{{Type: "file", File: &FileData{Filename: "a.pdf", FileData: "data:application/pdf;base64,AA"}}}}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer sk-test" || got["model"] != "gpt-5.6" || got["reasoning_effort"] != "low" || got["reasoning"] != nil || got["models"] != nil {
		t.Errorf("auth %q body %v", auth, got)
	}
	if so, _ := got["stream_options"].(map[string]any); so["include_usage"] != true {
		t.Errorf("stream_options = %v", got["stream_options"])
	}
	raw, _ := json.Marshal(got["messages"])
	if !strings.Contains(string(raw), "file_data") {
		t.Errorf("OpenAI reads PDFs: %s", raw)
	}
	if res.Model != "openai@openai/gpt-5.6" || res.Content != "hi" {
		t.Errorf("res %+v", res)
	}
	want := (600*2 + 400*0.2 + 100*10) / 1e6
	if math.Abs(res.Usage.Cost-want) > 1e-12 {
		t.Errorf("cost %v, want %v", res.Usage.Cost, want)
	}
	ids, err := c.ListChatModels(context.Background(), "openai")
	if err != nil || strings.Join(ids, ",") != "gemini-x,gpt-5.6" {
		t.Errorf("ids %v err %v", ids, err)
	}
	if err := c.CheckChatKey(context.Background(), "openai", srv.URL, "sk-x"); err != nil {
		t.Error(err)
	}
}

func TestChatProvider_PDFNoteForProvidersWithoutFiles(t *testing.T) {
	msgs := []Message{{Role: RoleUser, Parts: []ContentPart{{Type: "file", File: &FileData{Filename: "cv.pdf"}}, {Type: "text", Text: "t"}}}}
	info, _ := ProviderByID(ProviderXAI)
	out := chatMessages(msgs, info)
	if out[0].Parts[0].Type != "text" || !strings.Contains(out[0].Parts[0].Text, "cv.pdf: xAI (Grok) models can't read PDFs") || msgs[0].Parts[0].Type != "file" {
		t.Errorf("parts = %+v (the original must not change)", out[0].Parts)
	}
}

func TestChatProvider_RefusedKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		fmt.Fprint(w, `{"error":{"message":"Incorrect API key provided"}}`)
	}))
	defer srv.Close()
	err := (&Client{}).CheckChatKey(context.Background(), "openai", srv.URL, "sk-bad")
	if err == nil || !strings.Contains(err.Error(), "OpenAI: HTTP 401: Incorrect API key provided") {
		t.Errorf("err = %v", err)
	}
}

func TestParseStream_ToolCallsWithoutIndex(t *testing.T) {
	// Two whole tool calls in one chunk, without "index" (seen from Gemini's
	// OpenAI-compatible API), and a thought signature that must be kept.
	body := sse(`{"choices":[{"delta":{"tool_calls":[`+
		`{"id":"a","type":"function","function":{"name":"one","arguments":"{\"x\":1}"},"extra_content":{"google":{"thought_signature":"sig"}}},`+
		`{"id":"b","type":"function","function":{"name":"two","arguments":"{}"}}]}}]}`,
		`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`, "[DONE]")
	res, err := parseStream(strings.NewReader(body), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.ToolCalls) != 2 || res.ToolCalls[0].Function.Name != "one" || res.ToolCalls[1].Function.Name != "two" ||
		res.ToolCalls[0].Function.Arguments != `{"x":1}` || !strings.Contains(string(res.ToolCalls[0].ExtraContent), "sig") {
		t.Errorf("calls = %+v", res.ToolCalls)
	}
	// The usual pieces with an index still join up.
	body = sse(`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c","function":{"name":"f","arguments":"{\"a\""}}]}}]}`,
		`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":":1}"}}]}}]}`, "[DONE]")
	res, _ = parseStream(strings.NewReader(body), nil)
	if len(res.ToolCalls) != 1 || res.ToolCalls[0].Function.Arguments != `{"a":1}` {
		t.Errorf("joined = %+v", res.ToolCalls)
	}
}
