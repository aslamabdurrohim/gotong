package service

import (
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/store"
)

func TestTimers(t *testing.T) {
	ev := newEvents()
	st := store.NewMem()
	svc, err := New(&agent.Runner{LLM: echoLLM{}}, st, []agent.Agent{{Handle: "assistant", Model: "A"}}, "assistant", ev)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	svc.now = func() time.Time { return now }
	ch, _ := svc.CreateChannel("notes", "")
	r, _ := svc.Send(ch.ID, "", "call the bank about the card") // no agent in #notes answers

	// Checks.
	for _, at := range []time.Time{{}, now, now.Add(10 * time.Second), now.AddDate(2, 0, 0)} {
		if _, err := svc.RemindMe(r.Message.ID, at); err == nil {
			t.Errorf("remind at %v passed", at)
		}
	}
	if _, err := svc.RemindMe("msg_nope", now.Add(time.Hour)); err == nil {
		t.Error("a missing message passed")
	}
	if _, err := svc.SendLater(ch.ID, "", "  ", now.Add(time.Hour)); err == nil {
		t.Error("an empty message passed")
	}
	if _, err := svc.SendLater("nope", "", "hi", now.Add(time.Hour)); err == nil {
		t.Error("a missing channel passed")
	}

	rem, err := svc.RemindMe(r.Message.ID, now.Add(time.Hour))
	if err != nil || rem.Kind != store.TimerRemind || rem.Text != "call the bank about the card" {
		t.Fatalf("remind = %+v %v", rem, err)
	}
	later, err := svc.SendLater(MainChannelID, "", "@assistant good morning, what's on today?", now.Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	gone, _ := svc.SendLater(ch.ID, "", "never", now.Add(3*time.Hour))
	if err := svc.CancelTimer(gone.ID); err != nil {
		t.Fatal(err)
	}
	if ts, _ := svc.Timers(); len(ts) != 2 || ts[0].ID != rem.ID || ts[1].ID != later.ID {
		t.Fatalf("timers = %+v", ts)
	}
	if ev.count(EvTimers) != 4 {
		t.Errorf("timer events = %d", ev.count(EvTimers))
	}

	// Not yet due: nothing.
	svc.Tick(now.Add(30 * time.Minute))
	if asks, _ := svc.NeedsYou(); len(asks) != 0 {
		t.Fatalf("asks too early = %+v", asks)
	}
	// The reminder fires once, as a Needs you item that opens the message.
	svc.Tick(now.Add(61 * time.Minute))
	svc.Tick(now.Add(62 * time.Minute))
	asks, _ := svc.NeedsYou()
	if len(asks) != 1 || asks[0].Agent != ReminderAgent || asks[0].ThreadRootID != r.Message.ID ||
		!strings.HasPrefix(asks[0].Text, "Reminder: call the bank") {
		t.Fatalf("asks = %+v", asks)
	}
	// The scheduled message is sent as yours, and the agent answers.
	svc.Tick(now.Add(3 * time.Hour))
	ends := ev.waitIdle(t)
	if len(ends) != 1 || ends[0].Message.Author != "assistant" {
		t.Fatalf("runs = %+v", ends)
	}
	hist, _ := svc.History(MainChannelID)
	found := false
	for _, m := range hist {
		if m.AuthorType == "user" && m.Text == "@assistant good morning, what's on today?" {
			found = true
		}
	}
	if !found {
		t.Error("the scheduled message was not sent")
	}
	if ts, _ := svc.Timers(); len(ts) != 0 {
		t.Errorf("timers left = %+v", ts)
	}
}
