package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Thinking streams as text and blocks; the blocks are joined back and go
// back with the tool calls. A tool call being written is reported as it
// grows. Local servers never get the reasoning parameter.
func TestReasoningStreamAndToolProgress(t *testing.T) {
	var got Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		fmt.Fprint(w, sse(
			`{"id":"g","model":"x","choices":[{"delta":{"reasoning":"Let me ","reasoning_details":[{"type":"reasoning.text","text":"Let me ","index":0,"format":"anthropic-claude-v1"}]}}]}`,
			`{"id":"g","model":"x","choices":[{"delta":{"reasoning":"look.","reasoning_details":[{"type":"reasoning.text","text":"look.","signature":"sig1","index":0}]}}]}`,
			`{"id":"g","model":"x","choices":[{"delta":{"reasoning_details":[{"type":"reasoning.encrypted","data":"xyz","index":1}]}}]}`,
			`{"id":"g","model":"x","choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"gh__write","arguments":"{\"content\":\""}}]}}]}`,
			`{"id":"g","model":"x","choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"hello\"}"}}]}}]}`,
			`{"id":"g","model":"x","choices":[{"delta":{},"finish_reason":"tool_calls"}]}`, "[DONE]"))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, APIKey: "k"}
	var shown strings.Builder
	var progress []int
	res, err := c.StreamChat(context.Background(), Request{Model: "anthropic/x", Messages: []Message{{Role: RoleUser, Content: "hi"}},
		Reasoning: &Reasoning{Effort: "low"}}, func(d Delta) {
		shown.WriteString(d.Reasoning)
		if d.Tool != "" {
			if d.Tool != "gh__write" {
				t.Errorf("tool = %q", d.Tool)
			}
			progress = append(progress, d.ToolBytes)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Reasoning == nil || got.Reasoning.Effort != "low" {
		t.Errorf("request reasoning = %+v", got.Reasoning)
	}
	if shown.String() != "Let me look." || res.Reasoning != "Let me look." {
		t.Errorf("thinking text = %q / %q", shown.String(), res.Reasoning)
	}
	var blocks []map[string]any
	if err := json.Unmarshal(res.ReasoningDetails, &blocks); err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 2 || blocks[0]["text"] != "Let me look." || blocks[0]["signature"] != "sig1" ||
		blocks[0]["format"] != "anthropic-claude-v1" || blocks[1]["data"] != "xyz" {
		t.Errorf("blocks = %v", blocks)
	}
	if len(progress) != 2 || progress[0] != 12 || progress[1] != len(`{"content":"hello"}`) {
		t.Errorf("tool progress = %v", progress)
	}

	// Sent back with the assistant's tool calls.
	b, _ := json.Marshal(Message{Role: RoleAssistant, ToolCalls: res.ToolCalls, ReasoningDetails: res.ReasoningDetails})
	var back Message
	if err := json.Unmarshal(b, &back); err != nil || !strings.Contains(string(b), `"reasoning_details":[`) ||
		string(back.ReasoningDetails) != string(res.ReasoningDetails) {
		t.Errorf("round trip: %s %v", b, err)
	}
	if b, _ := json.Marshal(Message{Role: RoleUser, Content: "x"}); strings.Contains(string(b), "reasoning") {
		t.Errorf("no thinking, no field: %s", b)
	}
}

func TestReasoningNotSentToLocalServers(t *testing.T) {
	var raw map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&raw)
		fmt.Fprint(w, sse(`{"id":"g","model":"x","choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`, "[DONE]"))
	}))
	defer srv.Close()
	c := &Client{}
	c.SetLocalServers([]LocalServer{{URL: srv.URL + "/v1"}})
	if _, err := c.StreamChat(context.Background(), Request{Model: "local/llama", Messages: []Message{{Role: RoleUser, Content: "hi"}},
		Reasoning: &Reasoning{Effort: "high"}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["reasoning"]; ok {
		t.Error("a local server got the reasoning parameter")
	}
	if !ValidThinking("") || !ValidThinking("high") || ValidThinking("max") {
		t.Error("ValidThinking")
	}
}
