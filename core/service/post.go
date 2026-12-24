package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/store"
)

// MaxPostLength is the longest message an agent may post elsewhere.
const MaxPostLength = 8000

// PostAs puts an agent's message in a channel or thread, for the
// post_to_channel tool. Unlike Send, it starts no agent, also when the text
// @mentions one: an agent hands work over in its own reply instead, where
// the hop limits apply. Other agents' DMs are private and refused.
func (s *Service) PostAs(handle, channelID, threadRootID, text string) (Message, error) {
	ctx := context.Background()
	text = strings.TrimSpace(text)
	switch {
	case text == "":
		return Message{}, errors.New("text is empty")
	case len(text) > MaxPostLength:
		return Message{}, fmt.Errorf("the text is too long (at most %d characters)", MaxPostLength)
	}
	ch, err := s.st.GetChannel(ctx, channelID)
	if err != nil {
		return Message{}, fmt.Errorf("channel %q: %w", channelID, err)
	}
	if err := CanAgentSee(ch, handle); err != nil {
		return Message{}, err
	}
	if ch.Archived {
		return Message{}, fmt.Errorf("#%s is archived", ch.Name)
	}
	if threadRootID != "" {
		root, err := s.st.GetMessage(ctx, threadRootID)
		if err != nil || root.ChannelID != ch.ID {
			return Message{}, fmt.Errorf("no message %q in that channel", threadRootID)
		}
		if root.ThreadRootID != "" {
			threadRootID = root.ThreadRootID
		}
	}
	msg := Message{
		ID: s.newID("msg"), ChannelID: ch.ID, ThreadRootID: threadRootID,
		AuthorType: "agent", Author: handle, Text: text, Status: "done", CreatedAt: time.Now(),
	}
	if err := s.st.AddMessage(ctx, msg); err != nil {
		return Message{}, err
	}
	s.emit.Emit(EvMessage, msg)
	return msg, nil
}

// CanAgentSee says why an agent may not read or post in a channel (nil if
// it may): a DM is between the user and one agent.
func CanAgentSee(ch Channel, handle string) error {
	if ch.Kind == store.KindDM && ch.DMAgent != handle {
		return fmt.Errorf("that is the user's private chat with @%s", ch.DMAgent)
	}
	return nil
}
