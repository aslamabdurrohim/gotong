package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/schedule"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// EvRoutines is emitted with the routine list after any change or run.
const EvRoutines = "chat:routines"

// Routine is the store type, re-exported for callers.
type Routine = store.Routine

// Routines returns all routines.
func (s *Service) Routines() ([]Routine, error) {
	return s.st.ListRoutines(context.Background())
}

// SaveRoutine creates (empty ID) or updates a routine and plans its next run.
func (s *Service) SaveRoutine(r Routine) (Routine, error) {
	ctx := context.Background()
	r.Name = strings.TrimSpace(r.Name)
	r.Prompt = strings.TrimSpace(r.Prompt)
	r.Agent = normalizeHandle(r.Agent)
	sch, err := schedule.Parse(r.Schedule)
	switch {
	case r.Name == "":
		return r, errors.New("give the routine a name")
	case r.Prompt == "":
		return r, errors.New("the prompt is empty")
	case err != nil:
		return r, fmt.Errorf("schedule: %w", err)
	}
	r.Schedule = sch.String()
	s.mu.Lock()
	_, ok := s.agents[r.Agent]
	s.mu.Unlock()
	if !ok {
		return r, fmt.Errorf("unknown agent @%s", r.Agent)
	}
	if r.ChannelID == "" {
		r.ChannelID = MainChannelID
	}
	if _, err := s.st.GetChannel(ctx, r.ChannelID); err != nil {
		return r, fmt.Errorf("channel: %w", err)
	}
	if r.ID == "" {
		r.ID = s.newID("routine")
		r.CreatedAt = s.clock()
	}
	r.NextRun = sch.Next(s.clock())
	if err := s.st.SaveRoutine(ctx, r); err != nil {
		return r, err
	}
	s.emitRoutines()
	return r, nil
}

// DeleteRoutine removes a routine.
func (s *Service) DeleteRoutine(id string) error {
	if err := s.st.DeleteRoutine(context.Background(), id); err != nil {
		return err
	}
	s.emitRoutines()
	return nil
}

// RunRoutine runs a routine now, whatever its schedule.
func (s *Service) RunRoutine(id string) error {
	rs, err := s.Routines()
	if err != nil {
		return err
	}
	for _, r := range rs {
		if r.ID == id {
			return s.fire(r, s.clock())
		}
	}
	return store.ErrNotFound
}

// fire posts the routine's prompt as a message from the routine, which
// makes its agent answer, then records the run.
func (s *Service) fire(r Routine, now time.Time) error {
	_, err := s.SendAs(r.ChannelID, "", r.Prompt, "routine", r.Name, r.Agent)
	r.LastRun = now
	if sch, perr := schedule.Parse(r.Schedule); perr == nil {
		r.NextRun = sch.Next(now)
	}
	if serr := s.st.SaveRoutine(context.Background(), r); err == nil {
		err = serr
	}
	s.emitRoutines()
	return err
}

func (s *Service) emitRoutines() {
	if rs, err := s.Routines(); err == nil {
		s.emit.Emit(EvRoutines, rs)
	}
}

func (s *Service) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// Tick runs every enabled routine that is due at now. A routine that was
// due several times while Gotong was closed runs once ("catch up once").
// It returns how many routines ran.
func (s *Service) Tick(now time.Time) int {
	rs, err := s.Routines()
	if err != nil {
		return 0
	}
	ran := 0
	for _, r := range rs {
		if r.Enabled && !r.NextRun.IsZero() && !r.NextRun.After(now) {
			if err := s.fire(r, now); err != nil {
				s.emit.Emit(EvNotice, Message{AuthorType: "system", Author: "gotong",
					Text: fmt.Sprintf("Routine %q could not run: %v", r.Name, err)})
			}
			ran++
		}
	}
	return ran
}

// StartScheduler checks routines every interval until ctx ends. Routines
// only run while Gotong is running (the menu-bar icon keeps it running
// when the window is closed).
func (s *Service) StartScheduler(ctx context.Context, interval time.Duration) {
	s.schedOnce.Do(func() {
		go func() {
			s.Tick(s.clock()) // catch up right away
			t := time.NewTicker(interval)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					s.Tick(s.clock())
				}
			}
		}()
	})
}
