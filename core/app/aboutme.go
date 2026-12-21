package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// AboutMe returns the user's About me text (see core/service/aboutme.go).
func (a *App) AboutMe() string {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	return a.settings.AboutMe
}

// SetAboutMe saves the About me text; agents read the new text from their
// next reply on.
func (a *App) SetAboutMe(text string) (string, error) {
	text, err := checkAboutMe(text)
	if err != nil {
		return a.AboutMe(), err
	}
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	if fresh, err := config.LoadSettings(a.dir); err == nil {
		a.settings = fresh
	}
	a.settings.AboutMe = text
	return text, config.SaveSettings(a.dir, a.settings)
}

func checkAboutMe(text string) (string, error) {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if !utf8.ValidString(text) {
		return "", errors.New("about me: the text is not valid UTF-8")
	}
	if n := utf8.RuneCountInString(text); n > service.MaxAboutMe {
		return "", fmt.Errorf("about me: at most %d characters (this is %d); keep what every agent needs", service.MaxAboutMe, n)
	}
	return text, nil
}

type aboutMeArgs struct {
	Text string `json:"text"`
}

func parseAboutMeArgs(args json.RawMessage) (string, error) {
	var in aboutMeArgs
	if err := json.Unmarshal(args, &in); err != nil {
		return "", fmt.Errorf("the arguments don't match the tool's schema: %v", err)
	}
	if strings.TrimSpace(in.Text) == "" {
		return "", errors.New("text: send the whole new About me text (to clear it, the user does that in Settings)")
	}
	return checkAboutMe(in.Text)
}

// addAboutMeTool adds update_about_me: an agent suggests a new About me
// text, and the user approves it on a card (agent.AlwaysAsk).
func (a *App) addAboutMeTool(h *tools.FuncHost, svc func() *service.Service) {
	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name: "update_about_me",
			Description: "Suggest a new 'About me' text: what every agent knows about the user (name, work, family, " +
				"preferences, language). Send the whole new text, keeping what is still true. The user sees the " +
				"old and the new text and approves or denies it.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string","description":"The whole new About me text, at most 4000 characters"}},"required":["text"]}`),
		},
		Available: func(ctx context.Context) bool {
			s, handle := svc(), agent.AgentFrom(ctx)
			if s == nil || handle == "" {
				return false
			}
			ag, ok := s.Agent(handle)
			return ok && !ag.SkipAboutMe
		},
		Fn: func(ctx context.Context, args json.RawMessage) (string, error) {
			text, err := parseAboutMeArgs(args)
			if err != nil {
				return "", err
			}
			if _, err := a.SetAboutMe(text); err != nil {
				return "", err
			}
			return "Saved. Every agent that reads About me uses the new text from its next reply.", nil
		},
	})
}

// describeAboutMe is the card's detail: the text the change replaces.
func (a *App) describeAboutMe() string {
	if old := a.AboutMe(); old != "" {
		return old
	}
	return "(empty)"
}
