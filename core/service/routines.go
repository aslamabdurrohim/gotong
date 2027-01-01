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

// Routines returns all routines (without their link hashes; HasLink says
// whether one exists).
func (s *Service) Routines() ([]Routine, error) {
	rs, err := s.st.ListRoutines(context.Background())
	for i := range rs {
		rs[i].HasLink = rs[i].HookHash != ""
		rs[i].HookHash = ""
		rs[i].Watch = publicWatch(rs[i].Watch)
	}
	return rs, err
}

// CheckRoutine checks a routine as SaveRoutine would, without saving it.
func (s *Service) CheckRoutine(r Routine) error {
	_, err := s.cleanRoutine(&r)
	return err
}

// cleanRoutine trims a routine and checks its name, prompt, schedule, agent
// and channel.
func (s *Service) cleanRoutine(r *Routine) (schedule.Schedule, error) {
	ctx := context.Background()
	r.Name = strings.TrimSpace(r.Name)
	r.Prompt = strings.TrimSpace(r.Prompt)
	r.Agent = normalizeHandle(r.Agent)
	sch, err := schedule.Parse(r.Schedule)
	tellOnly := r.Watch != nil && r.Watch.Then == WatchTell
	switch {
	case r.Name == "":
		return sch, errors.New("give the task a name")
	case r.Prompt == "" && !tellOnly:
		return sch, errors.New("the prompt is empty")
	case err != nil:
		return sch, fmt.Errorf("schedule: %w", err)
	case r.Enabled && sch.Once() && sch.Next(s.clock()).IsZero():
		return sch, errors.New("schedule: that time has already passed")
	}
	r.Schedule = sch.String()
	if r.Watch != nil {
		w := *r.Watch // the caller's copy stays as it was
		if err := cleanWatch(&w); err != nil {
			return sch, err
		}
		r.Watch = &w
	}
	s.mu.Lock()
	_, ok := s.agents[r.Agent]
	s.mu.Unlock()
	if !ok && !(tellOnly && r.Agent == "") {
		return sch, fmt.Errorf("unknown agent @%s", r.Agent)
	}
	if r.ChannelID == "" {
		r.ChannelID = MainChannelID
	}
	if ch, err := s.st.GetChannel(ctx, r.ChannelID); err != nil {
		return sch, fmt.Errorf("channel: %w", err)
	} else if ch.Archived {
		return sch, fmt.Errorf("#%s is archived: pick another channel", ch.Name)
	}
	return sch, nil
}

// SaveRoutine creates (empty ID) or updates a routine and plans its next run.
func (s *Service) SaveRoutine(r Routine) (Routine, error) {
	ctx := context.Background()
	sch, err := s.cleanRoutine(&r)
	if err != nil {
		return r, err
	}
	s.routineMu.Lock()
	defer s.routineMu.Unlock()
	r.HookHash, r.HasLink = "", false // only NewRoutineLink sets a link
	if r.ID == "" {
		r.ID = s.newID("routine")
		r.CreatedAt = s.clock()
		keepWatchState(&r, Routine{})
	} else if old, found, err := s.routineByID(r.ID); err != nil {
		return r, err
	} else if found {
		r.HookHash = old.HookHash // clients never see it, so keep the stored one
		keepWatchState(&r, old)
	} else {
		keepWatchState(&r, Routine{})
	}
	r.NextRun = sch.Next(s.clock())
	if err := s.st.SaveRoutine(ctx, r); err != nil {
		return r, err
	}
	s.emitRoutines()
	// A scheduled task's agent works in its channel, so it is a member.
	if r.Agent != "" && r.ChannelID != "" {
		_, _ = s.AddChannelMembers(r.ChannelID, r.Agent) // DMs and #main: nothing to add
	}
	return r, nil
}

// DeleteRoutine removes a routine.
func (s *Service) DeleteRoutine(id string) error {
	s.routineMu.Lock()
	defer s.routineMu.Unlock()
	if err := s.st.DeleteRoutine(context.Background(), id); err != nil {
		return err
	}
	s.emitRoutines()
	return nil
}

// RunRoutine runs a routine now, whatever its schedule.
func (s *Service) RunRoutine(id string) error {
	r, found, err := s.routineByID(id)
	if err != nil {
		return err
	}
	if !found {
		return store.ErrNotFound
	}
	return s.fire(r, s.clock())
}

// fire runs a routine: it plans the next run, then posts the prompt as a
// message from the routine, which makes its agent answer. It works on the
// stored routine, not the caller's copy, so an edit made meanwhile is kept
// and a routine deleted meanwhile is skipped (never saved back).
func (s *Service) fire(stale Routine, now time.Time) error {
	s.routineMu.Lock()
	r, found, err := s.routineByID(stale.ID)
	if err != nil || !found {
		s.routineMu.Unlock()
		return err // deleted meanwhile: nothing to do
	}
	r.LastRun = now
	if sch, perr := schedule.Parse(r.Schedule); perr == nil {
		r.NextRun = sch.Next(now) // planned even if the run fails, so it can't loop
		if sch.Once() && r.NextRun.IsZero() {
			r.Enabled = false // a one-time run is done (Run now before its time keeps it)
		}
	}
	err = s.st.SaveRoutine(context.Background(), r)
	s.routineMu.Unlock()
	s.emitRoutines()
	if err != nil {
		return err
	}

	s.mu.Lock()
	_, ok := s.agents[r.Agent]
	s.mu.Unlock()
	if !ok && !(r.Watch != nil && r.Watch.Then == WatchTell) {
		return fmt.Errorf("its agent @%s no longer exists; edit the task to pick another", r.Agent)
	}
	if r.Watch != nil {
		return s.fireWatch(r, now)
	}
	_, err = s.startRoutine(r, r.Prompt)
	return err
}

// ErrRoutineBusy: the routine's previous run has not finished, so this
// one is skipped (runs would otherwise pile up and cost money).
var ErrRoutineBusy = errors.New("its previous run is still going, so this run was skipped")

// startRoutine posts the routine's prompt (or text) and starts its agent,
// unless the routine's previous run is still going (ErrRoutineBusy). The
// routine counts as busy until its agents have finished.
func (s *Service) startRoutine(r Routine, text string) (SendResult, error) {
	s.mu.Lock()
	if s.busy == nil {
		s.busy = map[string]bool{}
	}
	if s.busy[r.ID] {
		s.mu.Unlock()
		return SendResult{}, ErrRoutineBusy
	}
	s.busy[r.ID] = true
	s.mu.Unlock()
	return s.sendAs(r.ChannelID, "", text, "routine", r.Name, r.Agent, func() {
		s.mu.Lock()
		delete(s.busy, r.ID)
		s.mu.Unlock()
	})
}

func (s *Service) routineByID(id string) (Routine, bool, error) {
	rs, err := s.st.ListRoutines(context.Background())
	if err != nil {
		return Routine{}, false, err
	}
	for _, r := range rs {
		if r.ID == id {
			return r, true, nil
		}
	}
	return Routine{}, false, nil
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
	s.mu.Lock()
	stopping := s.stopping
	s.mu.Unlock()
	if stopping {
		return 0 // they catch up when the server is back
	}
	s.fireTimers(now)
	s.checkSpend(now)
	rs, err := s.Routines()
	if err != nil {
		return 0
	}
	ran := 0
	for _, r := range rs {
		if r.Enabled && !r.NextRun.IsZero() && !r.NextRun.After(now) {
			if err := s.fire(r, now); errors.Is(err, ErrRoutineBusy) {
				if ch, cerr := s.st.GetChannel(context.Background(), r.ChannelID); cerr == nil {
					s.notice(ch, "", fmt.Sprintf("Skipped a run of the scheduled task %q: its previous run is still going.", r.Name))
				}
			} else if err != nil {
				s.emit.Emit(EvNotice, Message{AuthorType: "system", Author: "gotong",
					Text: fmt.Sprintf("Scheduled task %q could not run: %v", r.Name, err)})
			}
			ran++
		}
	}
	s.maybeReview(now)
	return ran
}

// StartScheduler checks routines every interval until ctx ends. Routines
// only run while Gotong is running (the menu-bar icon keeps it running
// when the window is closed).
func (s *Service) StartScheduler(ctx context.Context, interval time.Duration) {
	s.schedOnce.Do(func() {
		go func() {
			s.safeTick() // catch up right away
			t := time.NewTicker(interval)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					s.safeTick()
				}
			}
		}()
	})
}

// safeTick runs one scheduler check. A panic there is logged and the next
// check still comes: one broken routine must not stop every other one.
func (s *Service) safeTick() {
	defer keepGoing("the scheduler")
	s.Tick(s.clock())
}
