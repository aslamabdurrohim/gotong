// Package llm is a thin client for OpenRouter's OpenAI-compatible
// Chat Completions API, with SSE streaming and tool calling.
package llm

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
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
	// Parts are images and files sent after Content (user messages only).
	// With parts, "content" is sent as a list: the text first, then them.
	Parts []ContentPart `json:"-"`
	// ReasoningDetails are an assistant step's thinking blocks, sent back
	// unchanged with its tool calls (see reasoning.go).
	ReasoningDetails json.RawMessage `json:"-"`
}

// ContentPart is an image or a file in a user message (OpenAI / OpenRouter
// content parts).
type ContentPart struct {
	Type     string    `json:"type"` // "text", "image_url" or "file"
	Text     string    `json:"text,omitempty"`
	ImageURL *ImageURL `json:"image_url,omitempty"`
	File     *FileData `json:"file,omitempty"`
}

// ImageURL is an image, usually a data: URL.
type ImageURL struct {
	URL string `json:"url"`
}

// FileData is a file (a PDF) as a data: URL.
type FileData struct {
	Filename string `json:"filename"`
	FileData string `json:"file_data"`
}

type messageJSON struct {
	Role             string          `json:"role"`
	Content          any             `json:"content"`
	ToolCalls        []ToolCall      `json:"tool_calls,omitempty"`
	ToolCallID       string          `json:"tool_call_id,omitempty"`
	ReasoningDetails json.RawMessage `json:"reasoning_details,omitempty"`
}

// MarshalJSON sends content as a string, or as a list of parts when the
// message has images or files.
func (m Message) MarshalJSON() ([]byte, error) {
	out := messageJSON{Role: m.Role, Content: m.Content, ToolCalls: m.ToolCalls, ToolCallID: m.ToolCallID,
		ReasoningDetails: m.ReasoningDetails}
	if len(m.Parts) > 0 {
		parts := make([]ContentPart, 0, len(m.Parts)+1)
		if m.Content != "" {
			parts = append(parts, ContentPart{Type: "text", Text: m.Content})
		}
		out.Content = append(parts, m.Parts...)
	}
	return json.Marshal(out)
}

// UnmarshalJSON reads content as a string or as a list of parts.
func (m *Message) UnmarshalJSON(b []byte) error {
	var in struct {
		Role       string          `json:"role"`
		Content    json.RawMessage `json:"content"`
		ToolCalls  []ToolCall      `json:"tool_calls,omitempty"`
		ToolCallID string          `json:"tool_call_id,omitempty"`
		Details    json.RawMessage `json:"reasoning_details,omitempty"`
	}
	if err := json.Unmarshal(b, &in); err != nil {
		return err
	}
	*m = Message{Role: in.Role, ToolCalls: in.ToolCalls, ToolCallID: in.ToolCallID, ReasoningDetails: in.Details}
	if len(in.Content) == 0 || string(in.Content) == "null" {
		return nil
	}
	if in.Content[0] == '"' {
		return json.Unmarshal(in.Content, &m.Content)
	}
	var parts []ContentPart
	if err := json.Unmarshal(in.Content, &parts); err != nil {
		return err
	}
	for _, p := range parts {
		if p.Type == "text" && m.Content == "" && len(m.Parts) == 0 {
			m.Content = p.Text
			continue
		}
		m.Parts = append(m.Parts, p)
	}
	return nil
}

// HasFileParts reports whether any message has a file (PDF) part.
func HasFileParts(msgs []Message) bool {
	for _, m := range msgs {
		for _, p := range m.Parts {
			if p.Type == "file" {
				return true
			}
		}
	}
	return false
}

// ToolCall is a function call requested by the model.
type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"` // always "function"
	Function FunctionCall `json:"function"`
	// ExtraContent is provider data that must go back with the call
	// (Gemini's thought signature).
	ExtraContent json.RawMessage `json:"extra_content,omitempty"`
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
	// Plugins are OpenRouter plugins (the PDF reader for file parts).
	Plugins []Plugin `json:"plugins,omitempty"`
	// CacheControl turns on Anthropic's prompt caching (OpenRouter's
	// automatic mode). StreamChat sets it for Anthropic models.
	CacheControl *CacheControl `json:"cache_control,omitempty"`
	// Reasoning asks the model to think first (nil = the model's default).
	Reasoning *Reasoning `json:"reasoning,omitempty"`
	// ReasoningEffort is the same for plain Chat Completions APIs (OpenAI,
	// Gemini, xAI …), which don't know OpenRouter's "reasoning".
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
}

// CacheControl asks the provider to cache the prompt so later steps of the
// same reply read it at a lower price.
type CacheControl struct {
	Type string `json:"type"` // "ephemeral"
}

// Plugin is an OpenRouter plugin setting.
type Plugin struct {
	ID  string     `json:"id"`
	PDF *PDFPlugin `json:"pdf,omitempty"`
}

// PDFPlugin chooses how OpenRouter reads PDFs.
type PDFPlugin struct {
	Engine string `json:"engine"`
}

// FreePDFEngine reads PDFs into text for free on OpenRouter (the default
// may be a paid OCR). It only finds text: a PDF made of pictures (a
// scanned page, some resumes) comes out empty.
const FreePDFEngine = "cloudflare-ai"

// NativePDFEngine gives the PDF to the model as it is, for models that
// read files themselves (Claude, Gemini, GPT-4o …).
const NativePDFEngine = "native"

// OCRPDFEngine reads PDFs with OCR on OpenRouter (paid per page): it also
// finds the text in pictures.
const OCRPDFEngine = "mistral-ocr"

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
	// PromptDetails says how much of the prompt came from the provider's
	// cache (cheaper) and how much was written to it.
	PromptDetails *PromptDetails `json:"prompt_tokens_details,omitempty"`
}

// PromptDetails is OpenRouter's prompt_tokens_details.
type PromptDetails struct {
	CachedTokens     int `json:"cached_tokens"`
	CacheWriteTokens int `json:"cache_write_tokens,omitempty"`
}

// Cached is the number of prompt tokens read from the cache.
func (u Usage) Cached() int {
	if u.PromptDetails == nil {
		return 0
	}
	return u.PromptDetails.CachedTokens
}

// Add sums two usages.
func (u Usage) Add(o Usage) Usage {
	out := Usage{
		PromptTokens:     u.PromptTokens + o.PromptTokens,
		CompletionTokens: u.CompletionTokens + o.CompletionTokens,
		TotalTokens:      u.TotalTokens + o.TotalTokens,
		Cost:             u.Cost + o.Cost,
	}
	if u.PromptDetails != nil || o.PromptDetails != nil {
		out.PromptDetails = &PromptDetails{}
		for _, d := range []*PromptDetails{u.PromptDetails, o.PromptDetails} {
			if d != nil {
				out.PromptDetails.CachedTokens += d.CachedTokens
				out.PromptDetails.CacheWriteTokens += d.CacheWriteTokens
			}
		}
	}
	return out
}

// Delta is one streamed piece of output, passed to the caller as it arrives.
type Delta struct {
	Content   string
	Reasoning string
	// Tool and ToolBytes: the model is writing a call to Tool, ToolBytes
	// of arguments so far (a big call, like a whole file, takes a while).
	Tool      string
	ToolBytes int
}

// Result is the fully assembled response of one streamed call.
type Result struct {
	GenerationID string
	Model        string
	Content      string
	Reasoning    string
	// ReasoningDetails are the thinking blocks, to send back with the
	// tool calls (Message.ReasoningDetails).
	ReasoningDetails json.RawMessage
	ToolCalls        []ToolCall
	FinishReason     string
	Usage            Usage
}

// APIError is an error returned by OpenRouter, either as an HTTP error
// status or as an error payload inside a 200 stream.
type APIError struct {
	Provider   string        // "anthropic" for Claude models; "" = OpenRouter (or a local server)
	Status     int           // HTTP status; 0 if the error came mid-stream
	Code       any           // provider/OpenRouter error code (number or string)
	Message    string        // human-readable message
	RetryAfter time.Duration // from the Retry-After header, if any
}

func (e *APIError) Error() string {
	who := e.Provider
	if who == "" {
		who = "openrouter"
	}
	if e.Status != 0 {
		return fmt.Sprintf("%s: HTTP %d: %s", who, e.Status, e.Message)
	}
	return fmt.Sprintf("%s: stream error (%v): %s", who, e.Code, e.Message)
}

// Retryable reports whether the request may succeed if sent again later.
// 402 is included because new accounts can hit a temporary
// "in-flight budget" limit that comes with a Retry-After header.
func (e *APIError) Retryable() bool {
	switch e.Status {
	case 429, 502, 503, 504, 529: // 529: Anthropic is overloaded
		return true
	case 402:
		return e.RetryAfter > 0
	case 0:
		return e.Provider == "anthropic" && e.Code == "overloaded_error"
	}
	return false
}

// overflowWords are how providers say a request is bigger than the model's
// context window (OpenAI and OpenRouter "context_length_exceeded",
// Anthropic "prompt is too long", Gemini "exceeds the maximum number of
// tokens", llama.cpp "exceeds the available context size", …).
var overflowWords = []string{
	"context_length_exceeded", "context length", "context window", "context size",
	"prompt is too long", "input is too long", "too many tokens", "too many input tokens",
	"maximum number of tokens", "reduce the length", "request too large",
}

// IsContextOverflow reports whether err says the request was too long for
// the model. Only the model's own refusal counts (a 400 or 413, or an
// error inside the stream), never a network error.
func IsContextOverflow(err error) bool {
	var e *APIError
	if !errors.As(err, &e) {
		return false
	}
	if e.Status != 0 && e.Status != 400 && e.Status != 413 && e.Status != 422 {
		return false
	}
	text := strings.ToLower(fmt.Sprint(e.Code) + " " + e.Message)
	for _, w := range overflowWords {
		if strings.Contains(text, w) {
			return true
		}
	}
	return false
}
