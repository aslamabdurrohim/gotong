// Package llm is a thin client for OpenRouter's OpenAI-compatible
// Chat Completions API, with SSE streaming and tool calling.
package llm

import (
	"encoding/json"
	"fmt"
	"time"
)

// Roles used in chat messages.
const (
	RoleSystem    = "system"
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleTool      = "tool"
)

// Message is one chat message sent to the model.
type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

// ToolCall is a function call requested by the model.
type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"` // always "function"
	Function FunctionCall `json:"function"`
}

// FunctionCall holds the function name and its JSON-encoded arguments.
type FunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// Tool describes a function the model may call.
type Tool struct {
	Type     string       `json:"type"` // always "function"
	Function ToolFunction `json:"function"`
}

// ToolFunction is the schema of a callable function.
type ToolFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters"`
}

// Request is a chat completion request. Stream is always forced on by StreamChat.
type Request struct {
	Model string `json:"model"`
	// Models lists fallbacks: OpenRouter tries them in order when the
	// first one is down, rate-limited or refuses the request.
	Models   []string  `json:"models,omitempty"`
	Messages []Message `json:"messages"`
	Tools    []Tool    `json:"tools,omitempty"`
	// ToolChoice "none" asks the model to answer in text without calling
	// a tool (empty = the model decides).
	ToolChoice  string   `json:"tool_choice,omitempty"`
	Temperature *float64 `json:"temperature,omitempty"`
	MaxTokens   int      `json:"max_tokens,omitempty"`
	Stream      bool     `json:"stream"`
	// StreamOptions asks for a usage chunk at the end of the stream (local
	// servers such as Ollama only send token counts when asked).
	StreamOptions *StreamOptions `json:"stream_options,omitempty"`
}

// StreamOptions are the OpenAI stream options.
type StreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

// Usage is token and cost accounting. OpenRouter adds Cost (in USD credits).
type Usage struct {
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	TotalTokens      int     `json:"total_tokens"`
	Cost             float64 `json:"cost"`
}

// Add sums two usages.
func (u Usage) Add(o Usage) Usage {
	return Usage{
		PromptTokens:     u.PromptTokens + o.PromptTokens,
		CompletionTokens: u.CompletionTokens + o.CompletionTokens,
		TotalTokens:      u.TotalTokens + o.TotalTokens,
		Cost:             u.Cost + o.Cost,
	}
}

// Delta is one streamed piece of output, passed to the caller as it arrives.
type Delta struct {
	Content   string
	Reasoning string
}

// Result is the fully assembled response of one streamed call.
type Result struct {
	GenerationID string
	Model        string
	Content      string
	Reasoning    string
	ToolCalls    []ToolCall
	FinishReason string
	Usage        Usage
}

// APIError is an error returned by OpenRouter, either as an HTTP error
// status or as an error payload inside a 200 stream.
type APIError struct {
	Status     int           // HTTP status; 0 if the error came mid-stream
	Code       any           // provider/OpenRouter error code (number or string)
	Message    string        // human-readable message
	RetryAfter time.Duration // from the Retry-After header, if any
}

func (e *APIError) Error() string {
	if e.Status != 0 {
		return fmt.Sprintf("openrouter: HTTP %d: %s", e.Status, e.Message)
	}
	return fmt.Sprintf("openrouter: stream error (%v): %s", e.Code, e.Message)
}

// Retryable reports whether the request may succeed if sent again later.
// 402 is included because new accounts can hit a temporary
// "in-flight budget" limit that comes with a Retry-After header.
func (e *APIError) Retryable() bool {
	switch e.Status {
	case 429, 502, 503, 504:
		return true
	case 402:
		return e.RetryAfter > 0
	}
	return false
}
