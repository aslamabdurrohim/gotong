package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
)

func TestReviewDue(t *testing.T) {
	loc := time.FixedZone("WIB", 7*3600)
	at := func(d, h int) time.Time { return time.Date(2026, 12, d, h, 0, 0, 0, loc) } // 21 Dec 2026 is a Monday
	cases := []struct {
		now, last time.Time
		on, due   bool
	}{
		{at(21, 9), time.Time{}, true, true},  // Monday 09:00, never ran
		{at(21, 8), at(14, 9), true, false},   // Monday before 09:00: last week's is done
		{at(21, 8), at(13, 9), true, true},    // last week's was missed (Sunday doesn't count)
		{at(23, 15), at(14, 9), true, true},   // closed on Monday: catch up on Wednesday
		{at(23, 15), at(21, 9), true, false},  // already done this week
		{at(27, 23), at(21, 10), true, false}, // Sunday night, still this week
		{at(28, 9), at(21, 10), true, true},   // next Monday
		{at(21, 9), time.Time{}, false, false},
	}
	for i, c := range cases {
		if got := reviewDue(c.on, c.last, c.now); got != c.due {
			t.Errorf("%d: now %s last %s: due = %v", i, c.now.Format("Mon 2 15:04"), c.last.Format("Mon 2 15:04"), got)
		}
	}
}

func TestNextReview(t *testing.T) {
	loc := time.FixedZone("WIB", 7*3600)
	at := func(d, h int) time.Time { return time.Date(2026, 12, d, h, 0, 0, 0, loc) }
	if got := NextReview(at(23, 15), at(23, 15)); !got.Equal(at(28, 9)) { // done this week (turned on now)
		t.Errorf("next = %v", got)
	}
	if got := NextReview(at(14, 9), at(23, 15)); !got.Equal(at(21, 9)) { // missed: due now
		t.Errorf("missed = %v", got)
	}
}

func TestWeeklyReview(t *testing.T) {
	st := store.NewMem()
	ev := newEvents()
	svc, err := New(&agent.Runner{}, st, []agent.Agent{
		{Handle: "writer", Name: "Writer", Model: "W", SystemPrompt: "You write blog posts."},
		{Handle: "idle", Name: "Idle", Model: "I"},
	}, "writer", ev)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	ctx := context.Background()

	if _, err := svc.WeeklyReview(ctx, now); err == nil {
		t.Error("ran with no reviewer")
	}
	var mu sync.Mutex
	var seen []string
	svc.SetReviewer(func(_ context.Context, handle, facts string) (string, string, llm.Usage, error) {
		mu.Lock()
		seen = append(seen, facts)
		mu.Unlock()
		return "- Give it more steps.", "cheap/model", llm.Usage{Cost: 0.001}, nil
	})
	if _, err := svc.WeeklyReview(ctx, now); !errors.Is(err, ErrNoWork) {
		t.Errorf("no work: %v", err)
	}

	// A week of @writer: a good reply with a failed tool, one in a DM, a
	// failure, a limit, and an old run that is out of the week.
	dm := Channel{ID: dmID("writer")} // made with the agent
	add := func(id, ch, status, limit, errText string, at time.Time, text string, tools []store.ToolStep) {
		msgID := ""
		if text != "" {
			msgID = "msg_" + id
			st.AddMessage(ctx, store.Message{ID: msgID, ChannelID: ch, AuthorType: "agent", Author: "writer", Text: text, Status: status, CreatedAt: at, Tools: tools})
		}
		st.AddRun(ctx, store.Run{ID: id, Agent: "writer", ChannelID: ch, Model: "W", Status: status, Limit: limit, Error: errText,
			Steps: 3, CostUSD: 0.01, StartedAt: at, FinishedAt: at, MessageID: msgID})
	}
	add("r1", MainChannelID, "done", "", "", now.Add(-time.Hour), "Here is the post about cats.",
		[]store.ToolStep{{Tool: "builtin__read_page", Failed: true, Result: "page not found"}})
	add("r2", dm.ID, "done", "", "", now.Add(-2*time.Hour), "SECRET DM reply", nil)
	add("r3", MainChannelID, "failed", "", "model timed out", now.Add(-3*time.Hour), "", nil)
	add("r4", MainChannelID, "done", "steps", "", now.Add(-4*time.Hour), "(stopped)", nil)
	add("r0", MainChannelID, "done", "", "", now.AddDate(0, 0, -9), "OLD reply", nil)

	facts, runs, err := svc.AgentWeek("writer", now)
	if err != nil || runs != 4 {
		t.Fatalf("runs = %d %v", runs, err)
	}
	for _, want := range []string{"Model: W", "You write blog posts.", "4 replies started, 2 done, 1 failed, 1 stopped",
		"model timed out", "stopped at its steps limit", "builtin__read_page failed 1 time(s); last error: page not found",
		"Here is the post about cats."} {
		if !strings.Contains(facts, want) {
			t.Errorf("facts lack %q:\n%s", want, facts)
		}
	}
	for _, not := range []string{"SECRET", "OLD reply"} {
		if strings.Contains(facts, not) {
			t.Errorf("facts have %q", not)
		}
	}

	msg, err := svc.WeeklyReview(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if msg.ChannelID != MainChannelID || msg.AuthorType != "routine" || msg.Author != ReviewName ||
		!strings.Contains(msg.Text, "### @writer\n- Give it more steps.") || strings.Contains(msg.Text, "@idle") {
		t.Errorf("message = %+v", msg)
	}
	if len(seen) != 1 {
		t.Errorf("reviewed %d agents; idle ones are skipped", len(seen))
	}
	// The review's cost is in Usage (as gotong).
	rs, _ := st.ListRuns(ctx, "gotong", now.Add(-time.Minute), 10)
	if len(rs) != 1 || rs[0].Status != "weekly-review" || rs[0].CostUSD != 0.001 {
		t.Errorf("review runs = %+v", rs)
	}

	// The Monday review: Tick posts it once and saves when.
	var saved []time.Time
	svc.SetWeeklyReview(true, now.AddDate(0, 0, -8), func(at time.Time) { saved = append(saved, at) })
	before := ev.count(EvMessage)
	svc.Tick(now)
	svc.WaitBackground()
	svc.Tick(now)
	svc.WaitBackground()
	if len(saved) != 1 || ev.count(EvMessage) != before+1 {
		t.Errorf("saved = %v, messages %d → %d", saved, before, ev.count(EvMessage))
	}
	// Off: nothing.
	svc.SetWeeklyReview(false, time.Time{}, nil)
	svc.Tick(now)
	svc.WaitBackground()
	if ev.count(EvMessage) != before+1 {
		t.Error("posted while off")
	}
}
