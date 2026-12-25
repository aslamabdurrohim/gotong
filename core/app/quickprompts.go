package app

// Quick prompts: your own saved prompts. Type / in the message box, pick
// one, and its text goes into the box (you can change it before sending).

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/config"
)

// MaxQuickPrompts and MaxQuickPromptText limit the list.
const (
	MaxQuickPrompts    = 50
	MaxQuickPromptText = 4000
)

var promptName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,29}$`)

// QuickPrompts returns your saved prompts.
func (a *App) QuickPrompts() []config.QuickPrompt {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	out := append([]config.QuickPrompt{}, a.settings.QuickPrompts...)
	return out
}

// SetQuickPrompts replaces the list. Names are short words (letters,
// numbers, - and _), each used once.
func (a *App) SetQuickPrompts(list []config.QuickPrompt) ([]config.QuickPrompt, error) {
	if len(list) > MaxQuickPrompts {
		return a.QuickPrompts(), fmt.Errorf("at most %d quick prompts", MaxQuickPrompts)
	}
	seen := map[string]bool{}
	clean := make([]config.QuickPrompt, 0, len(list))
	for i, p := range list {
		name := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(p.Name), "/"))
		text := strings.TrimSpace(p.Text)
		switch {
		case !promptName.MatchString(name):
			return a.QuickPrompts(), fmt.Errorf("prompt %d: the name is one short word (letters, numbers, - or _), like summary", i+1)
		case seen[name]:
			return a.QuickPrompts(), fmt.Errorf("prompt %d: /%s is used twice", i+1, name)
		case text == "":
			return a.QuickPrompts(), fmt.Errorf("/%s: write the prompt's text", name)
		case len(text) > MaxQuickPromptText:
			return a.QuickPrompts(), fmt.Errorf("/%s: the text is too long (at most %d characters)", name, MaxQuickPromptText)
		}
		seen[name] = true
		clean = append(clean, config.QuickPrompt{Name: name, Text: text})
	}
	a.settingsMu.Lock()
	if fresh, err := config.LoadSettings(a.dir); err == nil {
		a.settings = fresh
	}
	a.settings.QuickPrompts = clean
	err := config.SaveSettings(a.dir, a.settings)
	a.settingsMu.Unlock()
	return a.QuickPrompts(), err
}
