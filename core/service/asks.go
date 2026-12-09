package service

import (
	"context"
	"regexp"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/store"
)

// EvAsks is emitted with the open asks after any change.
const EvAsks = "chat:asks"

// Ask is an agent reply that waits for the user (it mentions @you).
type Ask = store.Ask

// youRE finds "@you" as a mention (not "@young" or an email address).
var youRE = regexp.MustCompile(`(?i)(?:^|[^\w@])@you\b`)

// youPrompt tells agents how to reach the user.
const youPrompt = " When you need a decision, information or an action that only the user can give, mention @you in your reply and wait for the answer."

func mentionsYou(text string) bool { return youRE.MatchString(withoutCode(text)) }

// NeedsYou returns the open asks, oldest first.
func (s *Service) NeedsYou() ([]Ask, error) {
	return s.st.ListAsks(context.Background())
}

// DismissAsk closes an ask without answering it.
func (s *Service) DismissAsk(id string) error {
	if err := s.st.DeleteAsk(context.Background(), id); err != nil {
		return err
	}
	s.emitAsks()
	return nil
}

// addAsk records an agent reply that mentions @you.
func (s *Service) addAsk(m Message) {
	text := strings.TrimSpace(m.Text)
	if r := []rune(text); len(r) > 200 {
		text = string(r[:200]) + "…"
	}
	err := s.st.AddAsk(context.Background(), Ask{ID: m.ID, ChannelID: m.ChannelID, ThreadRootID: m.ThreadRootID,
		Agent: m.Author, Text: text, CreatedAt: m.CreatedAt})
	if err == nil {
		s.emitAsks()
	}
}

// answerAsks closes the asks your message answers: the ones in the same
// conversation, i.e. the same thread, or the top level of the channel, or
// the thread that starts at the ask.
func (s *Service) answerAsks(channelID, threadRootID string) {
	asks, err := s.st.ListAsks(context.Background())
	if err != nil {
		return
	}
	changed := false
	for _, a := range asks {
		if a.ChannelID != channelID {
			continue
		}
		if a.ThreadRootID == threadRootID || (threadRootID != "" && a.ID == threadRootID) {
			if s.st.DeleteAsk(context.Background(), a.ID) == nil {
				changed = true
			}
		}
	}
	if changed {
		s.emitAsks()
	}
}

func (s *Service) emitAsks() {
	asks, err := s.st.ListAsks(context.Background())
	if err == nil {
		s.emit.Emit(EvAsks, asks)
	}
}
