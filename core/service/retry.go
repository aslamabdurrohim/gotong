package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Retry asks the agent that wrote a reply to answer again, once, with
// another model. The agent itself keeps its model. The new answer comes
// after a short note, and sees the conversation as it was before the old
// reply (not the old reply itself).
func (s *Service) Retry(messageID, model string) error {
	model = strings.TrimSpace(model)
	if model == "" {
		return errors.New("pick a model")
	}
	ctx := context.Background()
	m, err := s.st.GetMessage(ctx, messageID)
	if err != nil {
		return fmt.Errorf("message %q: %w", messageID, err)
	}
	if m.AuthorType != "agent" || m.Status == "deleted" {
		return errors.New("only an agent's reply can be tried again")
	}
	ch, err := s.st.GetChannel(ctx, m.ChannelID)
	if err != nil {
		return err
	}
	if ch.Archived {
		return fmt.Errorf("#%s is archived: unarchive it first", ch.Name)
	}
	handle := m.Author
	key := ch.ID + "/" + m.ThreadRootID

	s.mu.Lock()
	if _, ok := s.agents[handle]; !ok {
		s.mu.Unlock()
		return fmt.Errorf("@%s doesn't exist any more", handle)
	}
	if s.stopping {
		s.mu.Unlock()
		return errors.New("Gotong is restarting: try again in a minute")
	}
	lock := s.takeTurnLock(key)
	s.working++
	s.mu.Unlock()

	s.notice(ch, m.ThreadRootID, fmt.Sprintf("Trying again: @%s answers with %s, this time only.", handle, model))
	go func() {
		defer keepGoing("a reply tried again")
		defer func() {
			s.mu.Lock()
			s.working--
			s.mu.Unlock()
		}()
		defer s.dropTurnLock(key, lock)
		lock.Lock() // after any turn already running here
		defer lock.Unlock()
		s.runAgentWith(ch, m.ThreadRootID, handle, 0, runOpts{model: model, before: m.CreatedAt})
	}()
	return nil
}
