package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/store"
)

// Reactions you can put on a message. A fixed set keeps them short and
// lets agents read them as plain feedback.
var Reactions = []string{"👍", "👎", "❤️", "😂", "🎉", "👀", "✅", "🙏"}

// MaxPinned is how many messages a channel can have pinned.
const MaxPinned = 50

// PinnedInContext is how many pinned messages an agent sees (the newest
// pins), each cut to PinnedChars.
const (
	PinnedInContext = 10
	PinnedChars     = 400
)

// liveMessage returns a message that can get a reaction or a pin: not
// deleted, not a notice, not in an archived channel.
func (s *Service) liveMessage(id string) (Message, error) {
	ctx := context.Background()
	m, err := s.st.GetMessage(ctx, id)
	if err != nil {
		return Message{}, err
	}
	if m.Status == store.StatusDeleted {
		return Message{}, errors.New("this message was deleted")
	}
	if m.AuthorType == "system" {
		return Message{}, errors.New("notices can't get reactions or pins")
	}
	if ch, err := s.st.GetChannel(ctx, m.ChannelID); err == nil && ch.Archived {
		return Message{}, errors.New("#" + ch.Name + " is archived: unarchive it to change messages")
	}
	return m, nil
}

// React adds your reaction to a message, or removes it when it is there.
func (s *Service) React(id, emoji string) (Message, error) {
	emoji = strings.TrimSpace(emoji)
	if !slices.Contains(Reactions, emoji) {
		return Message{}, fmt.Errorf("pick one of %s", strings.Join(Reactions, " "))
	}
	m, err := s.liveMessage(id)
	if err != nil {
		return Message{}, err
	}
	if i := slices.Index(m.Reactions, emoji); i >= 0 {
		m.Reactions = slices.Delete(m.Reactions, i, i+1)
	} else {
		m.Reactions = append(m.Reactions, emoji)
	}
	if err := s.st.SetReactions(context.Background(), id, m.Reactions); err != nil {
		return Message{}, err
	}
	s.emit.Emit(EvMessageUpdate, m)
	return m, nil
}

// Pin pins a message in its channel (pin) or unpins it. Agents in the
// channel see the pinned messages as important (PinnedInContext).
func (s *Service) Pin(id string, pin bool) (Message, error) {
	m, err := s.liveMessage(id)
	if err != nil {
		return Message{}, err
	}
	if pin == (m.PinnedAt != nil) {
		return m, nil
	}
	ctx := context.Background()
	if pin {
		pins, err := s.st.ListPinned(ctx, m.ChannelID)
		if err != nil {
			return Message{}, err
		}
		if len(pins) >= MaxPinned {
			return Message{}, fmt.Errorf("a channel can have %d pinned messages: unpin one first", MaxPinned)
		}
		now := s.clock()
		m.PinnedAt = &now
	} else {
		m.PinnedAt = nil
	}
	if err := s.st.SetPinned(ctx, id, m.PinnedAt); err != nil {
		return Message{}, err
	}
	s.emit.Emit(EvMessageUpdate, m)
	return m, nil
}

// Pinned returns a channel's pinned messages, oldest pin first.
func (s *Service) Pinned(channelID string) ([]Message, error) {
	return s.st.ListPinned(context.Background(), channelID)
}

// pinnedPrompt is the part of an agent's instructions that lists the
// channel's pinned messages ("" when none).
func pinnedPrompt(pins []Message) string {
	if len(pins) == 0 {
		return ""
	}
	if len(pins) > PinnedInContext {
		pins = pins[len(pins)-PinnedInContext:]
	}
	var b strings.Builder
	b.WriteString("\n\nPinned in this channel by the user (important, keep them in mind):")
	for _, m := range pins {
		who := "the user"
		switch m.AuthorType {
		case "agent":
			who = "@" + m.Author
		case "routine", "webhook":
			who = m.AuthorType + " " + m.Author
		}
		text := strings.Join(strings.Fields(m.Text), " ")
		if len(text) > PinnedChars {
			text = text[:PinnedChars] + "…"
		}
		fmt.Fprintf(&b, "\n- %s: %s", who, text)
	}
	return b.String()
}

// MaxSaved is how many messages the Saved list shows.
const MaxSaved = 200

// Save puts a message in your Saved list (save) or takes it off. Saved
// messages are yours to come back to; agents don't see the list.
func (s *Service) Save(id string, save bool) (Message, error) {
	m, err := s.liveMessage(id)
	if err != nil {
		return Message{}, err
	}
	if save == (m.SavedAt != nil) {
		return m, nil
	}
	if save {
		now := s.clock()
		m.SavedAt = &now
	} else {
		m.SavedAt = nil
	}
	if err := s.st.SetSaved(context.Background(), id, m.SavedAt); err != nil {
		return Message{}, err
	}
	s.emit.Emit(EvMessageUpdate, m)
	return m, nil
}

// Saved returns your saved messages, newest saved first.
func (s *Service) Saved() ([]Message, error) {
	return s.st.ListSaved(context.Background(), MaxSaved)
}
