package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/store"
)

// Events for archived and deleted channels.
const (
	EvChannelUpdate = "chat:channel-update" // a channel was archived or unarchived (data: the Channel)
	EvChannelDelete = "chat:channel-delete" // a channel was deleted (data: ChannelDeleted)
)

// ChannelDeleted is the data of EvChannelDelete.
type ChannelDeleted struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// changeableChannel returns a channel that may be archived or deleted:
// not #main (the webhook's default, made again at start) and not a DM.
func (s *Service) changeableChannel(id string) (Channel, error) {
	ch, err := s.st.GetChannel(context.Background(), id)
	if err != nil {
		return Channel{}, fmt.Errorf("channel %q: %w", id, err)
	}
	if ch.ID == MainChannelID {
		return Channel{}, errors.New("#main can't be archived or deleted")
	}
	if ch.Kind != store.KindChannel {
		return Channel{}, errors.New("only channels can be archived or deleted; a direct message goes away with its agent")
	}
	return ch, nil
}

// noRoutinesIn refuses when routines post in the channel: they would fail.
func (s *Service) noRoutinesIn(ch Channel) error {
	rs, err := s.st.ListRoutines(context.Background())
	if err != nil {
		return err
	}
	var names []string
	for _, r := range rs {
		if r.ChannelID == ch.ID {
			names = append(names, `"`+r.Name+`"`)
		}
	}
	if len(names) == 0 {
		return nil
	}
	return fmt.Errorf("scheduled tasks post in #%s: %s. Move them to another channel or delete them first",
		ch.Name, strings.Join(names, ", "))
}

// ArchiveChannel hides a channel and makes it read-only. Its messages stay
// (and can still be found with search); UnarchiveChannel brings it back.
func (s *Service) ArchiveChannel(id string) (Channel, error) {
	ch, err := s.changeableChannel(id)
	if err != nil {
		return Channel{}, err
	}
	if ch.Archived {
		return ch, nil
	}
	if err := s.noRoutinesIn(ch); err != nil {
		return Channel{}, err
	}
	if err := s.st.SetChannelArchived(context.Background(), ch.ID, true); err != nil {
		return Channel{}, err
	}
	ch.Archived = true
	s.emit.Emit(EvChannelUpdate, ch)
	return ch, nil
}

// UnarchiveChannel makes an archived channel normal again.
func (s *Service) UnarchiveChannel(id string) (Channel, error) {
	ch, err := s.changeableChannel(id)
	if err != nil {
		return Channel{}, err
	}
	if !ch.Archived {
		return ch, nil
	}
	if err := s.st.SetChannelArchived(context.Background(), ch.ID, false); err != nil {
		return Channel{}, err
	}
	ch.Archived = false
	s.emit.Emit(EvChannelUpdate, ch)
	return ch, nil
}

// DeleteChannel removes a channel for good: its messages, threads and
// files are deleted too (backups made before keep them). Usage history
// stays. It waits for agents working there to finish.
func (s *Service) DeleteChannel(id string) error {
	ch, err := s.changeableChannel(id)
	if err != nil {
		return err
	}
	if len(s.ActiveRuns(ch.ID)) > 0 {
		return fmt.Errorf("an agent is still working in #%s. Wait for it to finish (or stop it), then delete", ch.Name)
	}
	if err := s.noRoutinesIn(ch); err != nil {
		return err
	}
	if ts, err := s.st.ListTasks(context.Background()); err == nil {
		for _, t := range ts {
			if t.ChannelID == ch.ID && t.Status == store.TaskOpen {
				return fmt.Errorf("#%s has an open coding task (%q): merge, push or close it first", ch.Name, t.Title)
			}
		}
	}
	if err := s.st.DeleteChannel(context.Background(), ch.ID); err != nil {
		return err
	}
	s.emit.Emit(EvChannelDelete, ChannelDeleted{ID: ch.ID, Name: ch.Name})
	return nil
}
