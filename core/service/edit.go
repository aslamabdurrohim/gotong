package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/store"
)

// EvMessageUpdate: a message was edited or deleted (data: the Message).
const EvMessageUpdate = "chat:message-update"

// errNotYours: only your own messages can be changed.
var errNotYours = errors.New("you can only edit or delete your own messages")

// ownMessage returns a message you wrote that is not deleted.
func (s *Service) ownMessage(id string) (Message, error) {
	m, err := s.st.GetMessage(context.Background(), id)
	if err != nil {
		return Message{}, err
	}
	if m.AuthorType != "user" {
		return Message{}, errNotYours
	}
	if m.Status == store.StatusDeleted {
		return Message{}, errors.New("this message was deleted")
	}
	if ch, err := s.st.GetChannel(context.Background(), m.ChannelID); err == nil && ch.Archived {
		return Message{}, errors.New("#" + ch.Name + " is archived: unarchive it to change messages")
	}
	return m, nil
}

// EditMessage changes the text of a message you sent. Agents that already
// answered are not asked again; from now on they read the new text.
func (s *Service) EditMessage(id, text string) (Message, error) {
	m, err := s.ownMessage(id)
	if err != nil {
		return Message{}, err
	}
	text = strings.TrimSpace(text)
	if text == "" && len(m.Files) == 0 {
		return Message{}, errors.New("the message can't be empty: delete it instead")
	}
	if text == m.Text {
		return m, nil
	}
	now := time.Now()
	if err := s.st.EditMessage(context.Background(), id, text, now); err != nil {
		return Message{}, err
	}
	m.Text, m.EditedAt = text, &now
	s.emit.Emit(EvMessageUpdate, m)
	return m, nil
}

// DeleteMessage deletes a message you sent, with its files. A message that
// started a thread stays as "deleted" so the thread keeps its root.
func (s *Service) DeleteMessage(id string) error {
	m, err := s.ownMessage(id)
	if err != nil {
		return err
	}
	ctx := context.Background()
	for _, f := range m.Files {
		if err := s.st.DeleteFile(ctx, f.ID); err != nil {
			return err
		}
	}
	if err := s.st.DeleteMessage(ctx, id); err != nil {
		return err
	}
	m.Text, m.Files, m.Status = "", nil, store.StatusDeleted
	s.emit.Emit(EvMessageUpdate, m)
	return nil
}

// Message returns one message (a deleted one has no text).
func (s *Service) Message(id string) (Message, error) {
	return s.st.GetMessage(context.Background(), id)
}
