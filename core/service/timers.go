package service

// Timers: Gotong does something for you at a set time.
//   - "Remind me about this" on a message: at the time, a Needs you item
//     (and a push) brings you back to it.
//   - "Send later": a message you wrote is sent at the time, as if you
//     sent it then (agents it mentions answer then).
// The scheduler's Tick fires them; a timer due while Gotong was closed
// fires once when it is back.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/store"
)

// EvTimers sends the list of timers after a change.
const EvTimers = "chat:timers"

// ReminderAgent is the "agent" of a reminder's Needs you item.
const ReminderAgent = "reminder"

// Timer is store.Timer.
type Timer = store.Timer

// MaxTimers is how many reminders and scheduled messages can wait at once.
const MaxTimers = 200

// timerMax is how far ahead a timer can be set.
const timerMax = 366 * 24 * time.Hour

func (s *Service) checkDue(at time.Time) error {
	now := s.clock()
	switch {
	case at.IsZero():
		return errors.New("time: pick when")
	case !at.After(now.Add(30 * time.Second)):
		return errors.New("time: pick a time in the future")
	case at.After(now.Add(timerMax)):
		return errors.New("time: at most one year ahead")
	}
	ts, err := s.st.ListTimers(context.Background())
	if err != nil {
		return err
	}
	if len(ts) >= MaxTimers {
		return fmt.Errorf("you already have %d reminders and scheduled messages; cancel some first", MaxTimers)
	}
	return nil
}

// RemindMe sets a reminder about a message at the given time.
func (s *Service) RemindMe(messageID string, at time.Time) (Timer, error) {
	ctx := context.Background()
	m, err := s.st.GetMessage(ctx, messageID)
	if err != nil {
		return Timer{}, fmt.Errorf("message %q: %w", messageID, err)
	}
	if m.Status == store.StatusDeleted {
		return Timer{}, errors.New("this message was deleted")
	}
	if err := s.checkDue(at); err != nil {
		return Timer{}, err
	}
	text := short(m.Text, 200)
	if text == "" {
		text = "(a file)"
	}
	t := Timer{ID: s.newID("timer"), Kind: store.TimerRemind, ChannelID: m.ChannelID, ThreadRootID: m.ThreadRootID,
		MessageID: m.ID, Text: text, DueAt: at, CreatedAt: s.clock()}
	if err := s.st.AddTimer(ctx, t); err != nil {
		return Timer{}, err
	}
	s.emitTimers()
	return t, nil
}

// SendLater keeps your message and sends it at the given time.
func (s *Service) SendLater(channelID, threadRootID, text string, at time.Time) (Timer, error) {
	ctx := context.Background()
	text = strings.TrimSpace(text)
	if text == "" {
		return Timer{}, errors.New("write the message first")
	}
	if len(text) > MaxPostLength {
		return Timer{}, fmt.Errorf("the message is too long (at most %d characters)", MaxPostLength)
	}
	ch, err := s.st.GetChannel(ctx, channelID)
	if err != nil {
		return Timer{}, fmt.Errorf("channel %q: %w", channelID, err)
	}
	if ch.Archived {
		return Timer{}, fmt.Errorf("#%s is archived", ch.Name)
	}
	if threadRootID != "" {
		if root, err := s.st.GetMessage(ctx, threadRootID); err != nil || root.ChannelID != ch.ID {
			return Timer{}, fmt.Errorf("no message %q in that channel", threadRootID)
		}
	}
	if err := s.checkDue(at); err != nil {
		return Timer{}, err
	}
	t := Timer{ID: s.newID("timer"), Kind: store.TimerSend, ChannelID: ch.ID, ThreadRootID: threadRootID,
		Text: text, DueAt: at, CreatedAt: s.clock()}
	if err := s.st.AddTimer(ctx, t); err != nil {
		return Timer{}, err
	}
	s.emitTimers()
	return t, nil
}

// Timers lists your reminders and scheduled messages, soonest first.
func (s *Service) Timers() ([]Timer, error) {
	return s.st.ListTimers(context.Background())
}

// CancelTimer removes a reminder or a scheduled message before its time.
func (s *Service) CancelTimer(id string) error {
	if err := s.st.DeleteTimer(context.Background(), id); err != nil {
		return err
	}
	s.emitTimers()
	return nil
}

func (s *Service) emitTimers() {
	if ts, err := s.st.ListTimers(context.Background()); err == nil {
		s.emit.Emit(EvTimers, ts)
	}
}

// fireTimers does what the due timers say (from Tick).
func (s *Service) fireTimers(now time.Time) {
	ctx := context.Background()
	ts, err := s.st.ListTimers(ctx)
	if err != nil {
		return
	}
	fired := false
	for _, t := range ts {
		if t.DueAt.After(now) {
			break // soonest first
		}
		// Remove it first, so a slow send never fires twice.
		if s.st.DeleteTimer(ctx, t.ID) != nil {
			continue
		}
		fired = true
		switch t.Kind {
		case store.TimerRemind:
			root := t.ThreadRootID
			if root == "" {
				root = t.MessageID // opening the reminder shows the message
			}
			if err := s.st.AddAsk(ctx, Ask{ID: "rem_" + t.ID, ChannelID: t.ChannelID, ThreadRootID: root,
				Agent: ReminderAgent, Text: "Reminder: " + t.Text, CreatedAt: now}); err == nil {
				s.emitAsks()
			}
		case store.TimerSend:
			if _, err := s.Send(t.ChannelID, t.ThreadRootID, t.Text); err != nil {
				s.emit.Emit(EvNotice, Message{AuthorType: "system", Author: "gotong",
					Text: "A scheduled message could not be sent: " + err.Error() + "\n\n" + short(t.Text, 300)})
			}
		}
	}
	if fired {
		s.emitTimers()
	}
}
