// Package config finds and loads Gotong's settings files.
//
// Files live in the OS config folder:
//   - macOS:   ~/Library/Application Support/gotong/
//   - Windows: %AppData%\gotong\
//   - Linux:   ~/.config/gotong/
//
// agents.json    – list of agents (optional; defaults are used if missing)
// gotong.db      – channels and messages (SQLite)
// openrouter.key – only on machines without a working keychain
// mcp.json       – {"mcpServers": {...}} (optional)
//
// The OpenRouter key lives in the OS keychain (service "gotong").
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/codeagent"
	"github.com/aslamabdurrohim/gotong/core/secrets"
)

// FallbackModel is used when neither the agent nor GOTONG_MODEL sets one.
// Check it still exists with `go run ./cmd/gotong-cli -models`.
const FallbackModel = "openai/gpt-4o-mini"

// Dir returns (and creates) the Gotong config folder.
func Dir() (string, error) {
	if d := os.Getenv("GOTONG_HOME"); d != "" {
		return d, os.MkdirAll(d, 0o700)
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	d := filepath.Join(base, "gotong")
	return d, os.MkdirAll(d, 0o700)
}

// DefaultModel returns GOTONG_MODEL or FallbackModel.
func DefaultModel() string {
	if m := os.Getenv("GOTONG_MODEL"); m != "" {
		return m
	}
	return FallbackModel
}

// AgentsFile is the shape of agents.json.
type AgentsFile struct {
	Default string        `json:"default"` // handle that answers messages without @mentions
	Agents  []agent.Agent `json:"agents"`
}

// DefaultAgents is used when agents.json does not exist: a new server starts
// with @assistant only (the owner adds the rest, or @assistant builds them).
func DefaultAgents() AgentsFile {
	return AgentsFile{
		Default: "assistant",
		Agents: []agent.Agent{
			{
				ID: "assistant", Handle: "assistant", Name: "Assistant",
				SystemPrompt:   "You are a helpful assistant. Use tools when they help. Be concise.",
				UseTools:       true,
				CanBuildAgents: true,
			},
		},
	}
}

// LoadAgents reads agents.json from dir, or returns the defaults. Agents
// without a model get DefaultModel().
func LoadAgents(dir string) (AgentsFile, error) {
	af := DefaultAgents()
	b, err := os.ReadFile(filepath.Join(dir, "agents.json"))
	switch {
	case os.IsNotExist(err):
	case err != nil:
		return af, err
	default:
		af = AgentsFile{}
		if err := json.Unmarshal(b, &af); err != nil {
			return af, fmt.Errorf("parse agents.json: %w", err)
		}
	}
	for i := range af.Agents {
		if af.Agents[i].Model == "" {
			af.Agents[i].Model = DefaultModel()
		}
	}
	return af, nil
}

// ErrNoAPIKey means no OpenRouter key was found.
var ErrNoAPIKey = errors.New("no OpenRouter API key: set OPENROUTER_API_KEY or enter it in the app")

// APIKeySecret is the name of the OpenRouter key in the secrets store.
const APIKeySecret = "openrouter-api-key"

// keyFileName is the Phase 0 key file. It is moved into the secrets store
// (the OS keychain) on first load, and only used again as a fallback on
// machines without a working keychain.
const keyFileName = "openrouter.key"

// LoadAPIKey finds the OpenRouter key, in this order:
//  1. the OPENROUTER_API_KEY environment variable;
//  2. the secrets store (the OS keychain in the app);
//  3. the old key file in the config folder — moved into the secrets store
//     and deleted, when the store works.
func LoadAPIKey(dir string, sec secrets.Store) (string, error) {
	if k := strings.TrimSpace(os.Getenv("OPENROUTER_API_KEY")); k != "" {
		return k, nil
	}
	k, err := sec.Get(APIKeySecret)
	if err == nil && strings.TrimSpace(k) != "" {
		return strings.TrimSpace(k), nil
	}
	keychainOK := err == nil || errors.Is(err, secrets.ErrNotFound)

	path := filepath.Join(dir, keyFileName)
	b, ferr := os.ReadFile(path)
	if os.IsNotExist(ferr) {
		if !keychainOK {
			return "", fmt.Errorf("%w (keychain error: %v)", ErrNoAPIKey, err)
		}
		return "", ErrNoAPIKey
	}
	if ferr != nil {
		return "", ferr
	}
	k = strings.TrimSpace(string(b))
	if k == "" {
		return "", ErrNoAPIKey
	}
	if keychainOK && sec.Set(APIKeySecret, k) == nil {
		_ = os.Remove(path) // migrated
	}
	return k, nil
}

// SaveAPIKey stores the key in the secrets store. If that fails (no
// working keychain), it falls back to a file readable only by the user.
func SaveAPIKey(dir string, sec secrets.Store, key string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("the key is empty")
	}
	if err := sec.Set(APIKeySecret, key); err == nil {
		_ = os.Remove(filepath.Join(dir, keyFileName)) // no stale copy
		return nil
	}
	return os.WriteFile(filepath.Join(dir, keyFileName), []byte(key+"\n"), 0o600)
}

// RemoveAPIKeyFile deletes the OpenRouter key file kept on machines
// without a working keychain (when the key is removed).
func RemoveAPIKeyFile(dir string) { _ = os.Remove(filepath.Join(dir, keyFileName)) }

// DBPath is where the chat database lives.
func DBPath(dir string) string { return filepath.Join(dir, "gotong.db") }

// Settings are app options changed from the UI, kept in settings.json.
type Settings struct {
	// Mode is "remote" when the desktop app uses a gotong-server instead of
	// its own core; empty or "local" otherwise.
	Mode      string `json:"mode,omitempty"`
	RemoteURL string `json:"remoteUrl,omitempty"`

	// WebReadModel is the model read_page uses to read long pages
	// (default DefaultWebReadModel).
	WebReadModel string `json:"webReadModel,omitempty"`

	// PDFReader is how PDFs are read for agents whose model can't read
	// PDFs itself: "" = OpenRouter's free text reader, "ocr" = OpenRouter's
	// OCR (paid per page), "model" = PDFReadModel turns the PDF into text.
	PDFReader    string `json:"pdfReader,omitempty"`
	PDFReadModel string `json:"pdfReadModel,omitempty"`
	// WeeklyReview posts a review of each agent's week on Mondays;
	// LastReview (RFC 3339) is when it was last posted.
	WeeklyReview bool   `json:"weeklyReview,omitempty"`
	LastReview   string `json:"lastReview,omitempty"`
	// PictureModel is the OpenRouter image model for make_picture ("" =
	// agents can't make pictures).
	PictureModel string `json:"pictureModel,omitempty"`

	// VoiceModel turns voice notes into text (an OpenRouter speech-to-text
	// model; default llm.DefaultVoiceModel). VoiceLanguage is the language
	// you speak ("en", "id"…; "" = the model guesses).
	VoiceModel    string `json:"voiceModel,omitempty"`
	VoiceLanguage string `json:"voiceLanguage,omitempty"`
	// QuickPrompts are your saved prompts: type /name in the message box.
	QuickPrompts []QuickPrompt `json:"quickPrompts,omitempty"`
	// Spoken replies (text to speech, an OpenRouter speech model; "" = off):
	// a Listen button on agent replies in the app, and, with
	// SpeechTelegram, a voice message after each reply in Telegram.
	SpeechModel    string `json:"speechModel,omitempty"`
	SpeechVoice    string `json:"speechVoice,omitempty"`
	SpeechTelegram bool   `json:"speechTelegram,omitempty"`

	// MaxHops and ChainCostCapUSD limit agents passing work to each other
	// after one message (0 = the defaults: 3 hand-offs, $0.25).
	MaxHops         int     `json:"maxHops,omitempty"`
	ChainCostCapUSD float64 `json:"chainCostCapUsd,omitempty"`

	// MonthlyCapUSD stops new agent replies once this calendar month's
	// runs cost this much (0 = no limit).
	MonthlyCapUSD float64 `json:"monthlyCapUsd,omitempty"`
	// SpendAlertMonth and SpendAlertLevel remember the last spending alert
	// (50, 80 or 100 percent of MonthlyCapUSD) told that month.
	SpendAlertMonth string `json:"spendAlertMonth,omitempty"`
	SpendAlertLevel int    `json:"spendAlertLevel,omitempty"`

	// LocalModelsURL is the base URL of a local OpenAI-compatible server
	// (Ollama, LM Studio, llama.cpp), e.g. http://127.0.0.1:11434/v1.
	// Its models are named local/<model>. Empty = off.
	LocalModelsURL string `json:"localModelsUrl,omitempty"`

	// LocalServers are all local model servers, the first one first (its
	// URL is also kept in LocalModelsURL, for older versions). The others
	// have a short name; their models are local@<name>/<model>. Empty =
	// only LocalModelsURL.
	LocalServers []LocalServer `json:"localServers,omitempty"`

	// Providers are the connections added in Settings → Models →
	// Providers (keys in the secrets store, see ProviderKeySecret). nil =
	// not set up yet: they come from the older OpenRouter and Anthropic
	// keys.
	Providers []ProviderConn `json:"providers,omitempty"`

	// Projects are git folders agents work on in coding tasks (see
	// core/project). A channel links to one by name.
	Projects []Project `json:"projects,omitempty"`

	// ClaudeCode lets agents in coding tasks hand a job to Claude Code
	// (claude -p) in the task's folder. Nil = off.
	ClaudeCode *codeagent.Settings `json:"claudeCode,omitempty"`
	// CodingAgents are the other coding agent programs (codeagent.Providers),
	// by provider ID ("codex"), with the same settings. Missing = off.
	CodingAgents map[string]codeagent.Settings `json:"codingAgents,omitempty"`

	// Telegram: per agent handle, its bot and the Telegram account linked
	// to it. The bot tokens are secrets (TelegramTokenSecret), not here.
	Telegram map[string]TelegramLink `json:"telegram,omitempty"`
	// TelegramGroups: per channel ID, the Telegram group linked to it and
	// the agent whose bot talks there.
	TelegramGroups map[string]TelegramGroup `json:"telegramGroups,omitempty"`

	// AboutMe is one text about the user (name, work, family,
	// preferences) that agents read unless their SkipAboutMe is set.
	AboutMe string `json:"aboutMe,omitempty"`
}

// Project is a git folder agents can work on (checked in core/project).
type Project struct {
	Name         string `json:"name"`
	Dir          string `json:"dir"`
	Base         string `json:"base"`
	Preview      string `json:"preview,omitempty"`
	PreviewSetup string `json:"previewSetup,omitempty"`
}

// LocalServer is one local model server (Name is "" for the first one).
type LocalServer struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// Locals returns the local model servers, the first one first, also from
// a settings file that only has LocalModelsURL. Nil when none are set.
func (s Settings) Locals() []LocalServer {
	if len(s.LocalServers) > 0 {
		out := append([]LocalServer(nil), s.LocalServers...)
		out[0] = LocalServer{URL: s.LocalModelsURL} // the first one is always LocalModelsURL
		return out
	}
	if s.LocalModelsURL != "" {
		return []LocalServer{{URL: s.LocalModelsURL}}
	}
	return nil
}

// SetLocals stores the local model servers (see Locals).
func (s *Settings) SetLocals(ss []LocalServer) {
	s.LocalModelsURL, s.LocalServers = "", nil
	if len(ss) == 0 {
		return
	}
	s.LocalModelsURL = ss[0].URL
	if len(ss) > 1 {
		s.LocalServers = append([]LocalServer{{URL: ss[0].URL}}, ss[1:]...)
	}
}

// AnyLocal reports whether a local model server address is set.
func (s Settings) AnyLocal() bool {
	for _, l := range s.Locals() {
		if strings.TrimSpace(l.URL) != "" {
			return true
		}
	}
	return false
}

// DefaultWebReadModel reads long web pages for agents: cheap and fast.
const DefaultWebReadModel = "openai/gpt-4o-mini"

// TavilyKeySecret is the name of the Tavily (web search) key in the
// keychain. TAVILY_API_KEY overrides it.
const TavilyKeySecret = "tavily-api-key"

// AnthropicKeySecret is the name of the Anthropic API key (for claude/…
// models) in the keychain.
const AnthropicKeySecret = "anthropic-api-key"

// Remote reports whether the app should use a gotong-server.
func (s Settings) Remote() bool { return s.Mode == ModeRemote && s.RemoteURL != "" }

// Connection modes.
const (
	ModeLocal  = "local"
	ModeRemote = "remote"
)

// ProviderConn is one connection: a provider with the user's name for it.
// ID is short and never changes (model IDs use it); the first connection
// of a provider has the provider's own ID ("openrouter", "anthropic").
type ProviderConn struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	Name     string `json:"name"`
	URL      string `json:"url,omitempty"` // only for providers where the user gives the address
	// MonthlyCapUSD stops agents on this provider once it spent this much
	// in the calendar month (0 = no own limit; the team's monthly limit
	// still counts).
	MonthlyCapUSD float64 `json:"monthlyCapUsd,omitempty"`
}

// ProviderKeySecret is the name of a connection's key in the secrets
// store. The first OpenRouter and Anthropic connections keep the older
// names, so their keys need no moving.
func ProviderKeySecret(id string) string {
	switch id {
	case "openrouter":
		return APIKeySecret
	case "anthropic":
		return AnthropicKeySecret
	}
	return "provider-key-" + id
}

// ServerTokenSecret is the name of this device's gotong-server token in the keychain.
const ServerTokenSecret = "server-token"

// LoadSettings reads settings.json; a missing file gives the defaults.
func LoadSettings(dir string) (Settings, error) {
	var s Settings
	b, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return s, fmt.Errorf("parse settings.json: %w", err)
	}
	return s, nil
}

// SaveSettings writes settings.json.
func SaveSettings(dir string, s Settings) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "settings.json"), b, 0o600)
}

// TelegramGroup is a Telegram group linked to a channel.
type TelegramGroup struct {
	Bot    string `json:"bot"` // the agent handle whose bot is in the group
	ChatID int64  `json:"chatId"`
	Title  string `json:"title,omitempty"`
}

// TelegramLink is an agent's Telegram bot and the account it answers.
type TelegramLink struct {
	Bot    string `json:"bot"`
	UserID int64  `json:"userId,omitempty"`
	ChatID int64  `json:"chatId,omitempty"`
	Name   string `json:"name,omitempty"`
}

// TelegramTokenSecret is the secret name of an agent's bot token.
func TelegramTokenSecret(handle string) string { return "telegram-bot-" + handle }

// QuickPrompt is one saved prompt: /Name in the message box puts Text there.
type QuickPrompt struct {
	Name string `json:"name"`
	Text string `json:"text"`
}
