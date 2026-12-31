package app

import (
	"errors"
	"os"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/config"
)

// KeyStatus says which keys are set, never the keys themselves.
type KeyStatus struct {
	OpenRouter        bool `json:"openRouter"`
	OpenRouterFromEnv bool `json:"openRouterFromEnv"` // OPENROUTER_API_KEY is set
	Tavily            bool `json:"tavily"`
	TavilyFromEnv     bool `json:"tavilyFromEnv"` // TAVILY_API_KEY is set
	Claude            bool `json:"claude"`        // an Anthropic API key is saved (claude/… models)
}

// Keys reports which keys are set. dir is the data folder.
func Keys(dir string) KeyStatus {
	var st KeyStatus
	st.OpenRouterFromEnv = strings.TrimSpace(os.Getenv("OPENROUTER_API_KEY")) != ""
	if _, err := config.LoadAPIKey(dir, Keychain); err == nil {
		st.OpenRouter = true
	}
	k, fromEnv, _ := tavilyKey()
	st.Tavily, st.TavilyFromEnv = k != "", fromEnv
	st.Claude = HasAnthropicKey()
	return st
}

// CheckKey rejects values that cannot be a key (empty, spaces, too long).
func CheckKey(key string) (string, error) {
	key = strings.TrimSpace(key)
	switch {
	case key == "":
		return "", errors.New("the key is empty")
	case strings.ContainsAny(key, " \t\r\n"):
		return "", errors.New("the key should be one word, without spaces")
	case len(key) > 512:
		return "", errors.New("that is too long to be a key")
	}
	return key, nil
}

// SetOpenRouterKey saves a new OpenRouter key and uses it for the next
// model calls, without a restart.
func (a *App) SetOpenRouterKey(key string) error {
	key, err := CheckKey(key)
	if err != nil {
		return err
	}
	if err := config.SaveAPIKey(a.dir, Keychain, key); err != nil {
		return err
	}
	a.LLM.SetAPIKey(key)
	a.modelsMu.Lock()
	a.models = nil // the model list may differ per account
	a.modelsMu.Unlock()
	return nil
}
