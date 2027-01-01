package service

import (
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/llm"
)

// Stopping: work already started finishes (also a reply queued behind it),
// new messages start no agent, scheduled tasks wait.
func TestStopping_FinishesWorkStartsNothingNew(t *testing.T) {
	now := time.Date(2026, 12, 7, 9, 0, 0, 0, time.Local)
	svc, ev, l := newClockSvc(t, &now)
	release := make(chan struct{})
	called := make(chan string, 8)
	l.fn = func(req llm.Request) *llm.Result {
		called <- req.Messages[len(req.Messages)-1].Content
		<-release
		return &llm.Result{Content: "done"}
	}
	r, err := svc.SaveRoutine(Routine{Name: "Brief", Agent: "writer", Prompt: "Brief", Schedule: "every 30m", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	ch, _ := svc.CreateChannelWith("work", "writer", []string{"assistant"})
	if _, err := svc.Send(ch.ID, "", "first job"); err != nil {
		t.Fatal(err)
	}
	<-called
	// Queued behind the first one, in the same conversation, before the stop.
	if _, err := svc.Send(ch.ID, "", "@assistant second job"); err != nil {
		t.Fatal(err)
	}
	if n := svc.Working(); n != 2 {
		t.Fatalf("working = %d, want 2", n)
	}

	svc.StopStarting()
	if !ev.sent(EvServerStopping) {
		t.Error("no server:stopping event")
	}
	res, err := svc.Send(ch.ID, "", "@assistant third job")
	if err != nil || len(res.Agents) != 0 || res.Message.ID == "" {
		t.Fatalf("new message while stopping: %+v %v", res, err)
	}
	if !ev.has(EvNotice, "Gotong is restarting") {
		t.Error("no notice for the message sent while stopping")
	}
	if n := svc.Tick(r.NextRun.Add(time.Minute)); n != 0 {
		t.Errorf("a scheduled task ran while stopping: %d", n)
	}
	if svc.WaitIdle(50*time.Millisecond, 10*time.Millisecond) {
		t.Fatal("idle while work is still running")
	}

	close(release) // the first job ends, then the queued one runs
	if !svc.WaitIdle(5*time.Second, 10*time.Millisecond) {
		t.Fatalf("not idle: working = %d", svc.Working())
	}
	if ends := ev.waitIdle(t); len(ends) != 2 {
		t.Errorf("runs = %d, want 2 (first and second, not third)", len(ends))
	}
}

// CancelAll stops every running reply, so a stop that can't wait ends cleanly.
func TestStopping_CancelAll(t *testing.T) {
	svc, ev, _ := newClockSvc(t, new(time.Time))
	stopped := 0
	svc.mu.Lock()
	svc.runs["r1"] = func() { stopped++ }
	svc.runs["r2"] = func() { stopped++ }
	svc.mu.Unlock()
	svc.CancelAll()
	if stopped != 2 {
		t.Errorf("stopped = %d", stopped)
	}
	// After CancelAll no agent turn starts, also one that was waiting.
	res, err := svc.Send(MainChannelID, "", "hello")
	if err != nil || len(res.Agents) != 0 {
		t.Errorf("a reply started after CancelAll: %+v %v", res, err)
	}
	svc.mu.Lock()
	svc.stopping = false // as if it had been queued before
	svc.mu.Unlock()
	if _, err := svc.Send(MainChannelID, "", "queued"); err != nil {
		t.Fatal(err)
	}
	if !svc.WaitIdle(5*time.Second, 10*time.Millisecond) {
		t.Fatal("not idle")
	}
	if !ev.has(EvNotice, "the server was stopped") {
		t.Error("no notice for the turn that did not start")
	}
}
