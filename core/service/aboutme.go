package service

import (
	"strings"

	"github.com/aslamabdurrohim/gotong/core/agent"
)

// About me is one text about the user (name, work, family, preferences).
// Every agent reads it in its instructions, unless its "Reads About me"
// switch is off (agent.SkipAboutMe), so you don't tell each agent the same
// things. The app keeps the text in settings.json and gives it here with
// SetAboutMe.

// MaxAboutMe is the longest About me text, in characters. Every reply of
// every agent that reads it sends it to the model.
const MaxAboutMe = 4000

// SetAboutMe sets where the About me text comes from.
func (s *Service) SetAboutMe(f func() string) {
	s.mu.Lock()
	s.aboutText = f
	s.mu.Unlock()
}

func (s *Service) aboutMe() string {
	s.mu.Lock()
	f := s.aboutText
	s.mu.Unlock()
	if f == nil {
		return ""
	}
	return strings.TrimSpace(f())
}

// aboutMeHint is the part of an agent's instructions with About me. It is
// the user's own text (written in Settings, or approved on a card), so it is
// not marked as outside data the way notes are.
func aboutMeHint(a agent.Agent, text string) string {
	if a.SkipAboutMe {
		return ""
	}
	var b strings.Builder
	if text != "" {
		b.WriteString("\n\nAbout the user (they wrote this themselves; use it when it helps, don't repeat it back to them):\n")
		b.WriteString(text)
	}
	if a.UseTools && a.PolicyFor(agent.ToolUpdateAboutMe) != agent.PolicyDeny {
		b.WriteString("\n\nWhen the user tells you a lasting fact about themselves that every agent should know " +
			"(a new job, a preference, family), you may suggest an updated About me with update_about_me: " +
			"send the whole new text. The user sees the old and the new text and decides. " +
			"Facts only you need go in your own notes (remember) instead.")
	}
	return b.String()
}
