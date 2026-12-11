package service

import (
	"errors"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/llm"
)

func TestRoutine_SkipsWhilePreviousRunIsBusy(t *testing.T) {
	now := time.Date(2026, 12, 7, 9, 0, 0, 0, time.Local)
	svc, ev, l := newClockSvc(t, &now)
	release := make(chan struct{})
	called := make(chan struct{}, 8)
	l.fn = func(req llm.Request) *llm.Result {
		called <- struct{}{}
		<-release
		return &llm.Result{Content: "standup"}
	}
	r, err := svc.SaveRoutine(Routine{Name: "Standup", Agent: "writer", Prompt: "Post the standup", Schedule: "every 30m", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	now = r.NextRun
	if n := svc.Tick(now); n != 1 {
		t.Fatalf("first tick ran %d", n)
	}
	<-called // the agent is working (slow model)

	// The next scheduled time comes while it is still working: skipped, with a notice.
	now = now.Add(31 * time.Minute)
	svc.Tick(now)
	if !ev.has(EvNotice, `Skipped a run of the scheduled task "Standup"`) {
		t.Error("no skip notice")
	}
	if err := svc.RunRoutine(r.ID); !errors.Is(err, ErrRoutineBusy) {
		t.Errorf("run now while busy: %v", err)
	}
	token, _ := svc.NewRoutineLink(r.ID)
	if _, err := svc.RunRoutineLink(token, "x"); !errors.Is(err, ErrRoutineBusy) {
		t.Errorf("link while busy: %v", err)
	}
	if rs, _ := svc.Routines(); rs[0].NextRun.Before(now) {
		t.Error("a skipped run must still move the schedule on")
	}

	close(release)
	if ends := ev.waitIdle(t); len(ends) != 1 {
		t.Fatalf("runs = %d, want 1 (the skipped ones never started)", len(ends))
	}
	// Finished: it runs again.
	if err := svc.RunRoutine(r.ID); err != nil {
		t.Fatalf("run after it finished: %v", err)
	}
	<-called
	if ends := ev.waitIdle(t); len(ends) != 1 {
		t.Errorf("runs after finishing = %d", len(ends))
	}
	// Another routine is not blocked by this one.
	r2, _ := svc.SaveRoutine(Routine{Name: "Other", Agent: "assistant", Prompt: "p", Schedule: "daily 08:00"})
	release2 := make(chan struct{})
	l.fn = func(req llm.Request) *llm.Result { <-release2; return &llm.Result{Content: "ok"} }
	if err := svc.RunRoutine(r.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.RunRoutine(r2.ID); err != nil {
		t.Errorf("a different routine was blocked: %v", err)
	}
	close(release2)
	ev.waitIdle(t)
}
