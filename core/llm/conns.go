package llm

// Connections: the providers the user added in Settings → Models →
// Providers, each with its own name and key ("OpenRouter Work",
// "OpenRouter Private", "Anthropic"). A provider can be added more than
// once, so spending can be kept apart.
//
// A model ID names its connection: "<provider>@<connection>/<model>", for
// example "openrouter@work/openai/gpt-5.6" or
// "anthropic@personal/claude-opus-5-6". The first connection of a provider
// keeps the older, shorter IDs: plain OpenRouter IDs ("openai/gpt-5.6")
// and "claude/…".

import (
	"fmt"
	"strings"
)

// Provider IDs (the part before "@").
const (
	ProviderOpenRouter = "openrouter"
	ProviderAnthropic  = "anthropic"
	ProviderOpenAI     = "openai"
	ProviderGemini     = "gemini"
	ProviderXAI        = "xai"
	ProviderDeepSeek   = "deepseek"
	ProviderMistral    = "mistral"
	ProviderKimi       = "kimi"
	ProviderQwen       = "qwen"
	ProviderOther      = "other"
)

// API kinds: how Gotong talks to a provider.
const (
	APIOpenRouter = "openrouter" // OpenRouter's Chat Completions (fallbacks, PDF plugin, credits)
	APIAnthropic  = "anthropic"  // Anthropic's Messages API
	APIChat       = "chat"       // a plain OpenAI-compatible Chat Completions API
)

// ProviderInfo is one provider Gotong supports.
type ProviderInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	API       string `json:"api"`
	BaseURL   string `json:"baseUrl,omitempty"`   // the API root ("" = the client's default)
	KeyHint   string `json:"keyHint,omitempty"`   // how a key starts, for the placeholder
	KeyPrefix string `json:"keyPrefix,omitempty"` // a key must start with this ("" = any)
	KeyURL    string `json:"keyUrl,omitempty"`    // where to make a key
	NeedsURL  bool   `json:"needsUrl,omitempty"`  // the user types the address (Other)
	// ModelsDev is the provider's ID on models.dev, where prices and
	// abilities of its models come from ("" = none there).
	ModelsDev string `json:"-"`
	// ReadsFiles: the API takes PDFs as "file" parts.
	ReadsFiles bool `json:"-"`
	// Effort: the API takes reasoning_effort (the agent's Thinking).
	Effort bool `json:"-"`
	// NoStreamOptions: the API refuses stream_options (it sends the token
	// counts anyway).
	NoStreamOptions bool `json:"-"`
}

// Providers is the list the user picks from (Settings → Models → Add
// provider). Local servers have their own section and are not here.
var Providers = []ProviderInfo{
	{ID: ProviderOpenRouter, Name: "OpenRouter", API: APIOpenRouter, KeyHint: "sk-or-v1-…", KeyURL: "https://openrouter.ai/settings/keys"},
	{ID: ProviderAnthropic, Name: "Anthropic (Claude)", API: APIAnthropic, KeyHint: "sk-ant-…", KeyPrefix: "sk-ant-", KeyURL: "https://platform.claude.com/settings/keys"},
	{ID: ProviderOpenAI, Name: "OpenAI", API: APIChat, BaseURL: "https://api.openai.com/v1", KeyHint: "sk-…", KeyPrefix: "sk-",
		KeyURL: "https://platform.openai.com/api-keys", ModelsDev: "openai", ReadsFiles: true, Effort: true},
	{ID: ProviderGemini, Name: "Google Gemini", API: APIChat, BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai", KeyHint: "AIza…",
		KeyURL: "https://aistudio.google.com/app/apikey", ModelsDev: "google", Effort: true},
	{ID: ProviderXAI, Name: "xAI (Grok)", API: APIChat, BaseURL: "https://api.x.ai/v1", KeyHint: "xai-…", KeyPrefix: "xai-",
		KeyURL: "https://console.x.ai", ModelsDev: "xai", Effort: true},
	{ID: ProviderDeepSeek, Name: "DeepSeek", API: APIChat, BaseURL: "https://api.deepseek.com", KeyHint: "sk-…", KeyPrefix: "sk-",
		KeyURL: "https://platform.deepseek.com", ModelsDev: "deepseek"},
	{ID: ProviderMistral, Name: "Mistral", API: APIChat, BaseURL: "https://api.mistral.ai/v1",
		KeyURL: "https://console.mistral.ai", ModelsDev: "mistral", NoStreamOptions: true},
	{ID: ProviderKimi, Name: "Kimi (Moonshot AI)", API: APIChat, BaseURL: "https://api.moonshot.ai/v1", KeyHint: "sk-…", KeyPrefix: "sk-",
		KeyURL: "https://platform.moonshot.ai", ModelsDev: "moonshotai"},
	{ID: ProviderQwen, Name: "Qwen (Alibaba Cloud)", API: APIChat, BaseURL: "https://dashscope-intl.aliyuncs.com/compatible-mode/v1", KeyHint: "sk-…", KeyPrefix: "sk-",
		KeyURL: "https://www.alibabacloud.com/en/product/modelstudio", ModelsDev: "alibaba"},
	{ID: ProviderOther, Name: "Other (OpenAI-compatible)", API: APIChat, NeedsURL: true},
}

// ProviderByID finds a supported provider.
func ProviderByID(id string) (ProviderInfo, bool) {
	for _, p := range Providers {
		if p.ID == id {
			return p, true
		}
	}
	return ProviderInfo{}, false
}

// Conn is one connection the user added.
type Conn struct {
	ID       string // short, stable: the part after "@" in model IDs
	Provider string
	Key      string
	BaseURL  string // for Other; "" = the provider's own
}

// SetConns sets the connections. Safe while requests run. The default
// OpenRouter and Anthropic keys are still set with SetAPIKey and
// SetAnthropicKey (they serve the short IDs).
func (c *Client) SetConns(cs []Conn) {
	m := make(map[string]Conn, len(cs))
	for _, x := range cs {
		m[x.ID] = x
	}
	c.keyMu.Lock()
	c.conns = m
	c.keyMu.Unlock()
}

func (c *Client) conn(id string) (Conn, bool) {
	c.keyMu.RLock()
	defer c.keyMu.RUnlock()
	x, ok := c.conns[id]
	return x, ok
}

// SplitConn splits "<provider>@<connection>/<model>". The provider must be
// one Gotong knows (so OpenRouter IDs are never mistaken for it).
func SplitConn(model string) (provider, conn, rest string, ok bool) {
	head, rest, found := strings.Cut(model, "/")
	if !found || rest == "" {
		return "", "", "", false
	}
	provider, conn, found = strings.Cut(head, "@")
	if !found || conn == "" {
		return "", "", "", false
	}
	if _, known := ProviderByID(provider); !known {
		return "", "", "", false
	}
	return provider, conn, rest, true
}

// ConnModel builds a model ID for a connection. The first connection of a
// provider (whose ID is the provider's own: "openrouter", "anthropic")
// keeps the short IDs.
func ConnModel(provider, conn, model string) string {
	switch {
	case provider == ProviderOpenRouter && conn == ProviderOpenRouter:
		return model
	case provider == ProviderAnthropic && conn == ProviderAnthropic:
		return ClaudePrefix + model
	}
	return provider + "@" + conn + "/" + model
}

// ConnOf names who serves a model, for spending per connection: a
// connection ID, "openrouter" for plain OpenRouter IDs, "anthropic" for
// claude/…, "local" or "local@<name>" for local servers.
func ConnOf(model string) string {
	if server, _, ok := SplitLocal(model); ok {
		if server == "" {
			return "local"
		}
		return localAt + server
	}
	if _, conn, _, ok := SplitConn(model); ok {
		return conn
	}
	if IsClaude(model) {
		return ProviderAnthropic
	}
	return ProviderOpenRouter
}

// errNoConn: a model names a connection that isn't there (removed, or a
// team file from another server).
func errNoConn(provider, conn string) error {
	return fmt.Errorf("no %s connection %q: add it in Settings → Models → Providers, or give this agent another model", provider, conn)
}
