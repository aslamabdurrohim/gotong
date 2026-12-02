package service

import (
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
)

func newClockSvc(t *testing.T, now *time.Time) (*Service, *events, *funcLLM) {
	t.Helper()
	l := &funcLLM{fn: func(req llm.Request) *llm.Result { return &llm.Result{Content: "done"} }}
	ev := newEvents()
	svc, err := New(&agent.Runner{LLM: l}, store.NewMem(),
		[]agent.Agent{{Handle: "assistant", Model: "A"}, {Handle: "writer", Model: "W"}}, "assistant", ev)
	if err != nil {
		t.Fatal(err)
	}
	svc.now = func() time.Time { return *now }
	return svc, ev, l
}

func TestRoutines_ValidateScheduleAndRun(t *testing.T) {
	now := time.Date(2026, 12, 2, 7, 0, 0, 0, time.Local) // Wednesday
	svc, ev, l := newClockSvc(t, &now)

	if _, err := svc.SaveRoutine(Routine{Name: "x", Agent: "writer", Prompt: "p", Schedule: "sometimes"}); err == nil {
		t.Error("bad schedule should fail")
	}
	if _, err := svc.SaveRoutine(Routine{Name: "x", Agent: "nobody", Prompt: "p", Schedule: "daily 08:00"}); err == nil {
		t.Error("unknown agent should fail")
	}
	r, err := svc.SaveRoutine(Routine{Name: "Morning brief", Agent: "@Writer", Prompt: "Summarise my day",
		Schedule: "Weekdays  08:00", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if r.ChannelID != MainChannelID || r.Schedule != "weekdays 08:00" || r.NextRun.Hour() != 8 || r.NextRun.Day() != 2 {
		t.Fatalf("saved = %+v", r)
	}
	if n := svc.Tick(now); n != 0 {
		t.Fatalf("ran %d routines before 08:00", n)
	}

	// Gotong was closed for two days: the routine runs once, not twice.
	now = time.Date(2026, 12, 4, 9, 0, 0, 0, time.Local) // Friday 09:00
	if n := svc.Tick(now); n != 1 {
		t.Fatalf("catch-up ran %d", n)
	}
	ev.waitIdle(t)
	if n := svc.Tick(now); n != 0 {
		t.Fatalf("ran again: %d", n)
	}
	rs, _ := svc.Routines()
	if !rs[0].LastRun.Equal(now) || rs[0].NextRun.Weekday() != time.Monday {
		t.Errorf("after run: last=%v next=%v", rs[0].LastRun, rs[0].NextRun)
	}
	// The writer answered the routine's prompt, which came from the routine.
	h, _ := svc.History(MainChannelID)
	if len(h) != 2 || h[0].AuthorType != "routine" || h[0].Author != "Morning brief" || h[1].Author != "writer" {
		t.Fatalf("history = %+v", h)
	}
	last := l.reqs[len(l.reqs)-1].Messages
	if !strings.Contains(last[len(last)-1].Content, "[@routine Morning brief]: Summarise my day") {
		t.Errorf("model saw %q", last[len(last)-1].Content)
	}

	// Disabled routines don't run; "run now" still works.
	rs[0].Enabled = false
	svc.SaveRoutine(rs[0])
	now = now.AddDate(0, 0, 7)
	if n := svc.Tick(now); n != 0 {
		t.Errorf("disabled routine ran")
	}
	if err := svc.RunRoutine(rs[0].ID); err != nil {
		t.Fatal(err)
	}
	ev.waitIdle(t)
	if h, _ := svc.History(MainChannelID); len(h) != 4 {
		t.Errorf("history after run now = %d", len(h))
	}
}

func TestSendAs_ForcesAgentWithoutMention(t *testing.T) {
	now := time.Now()
	svc, ev, _ := newClockSvc(t, &now)
	ch, _ := svc.CreateChannel("quiet", "")
	res, err := svc.SendAs(ch.ID, "", "build failed on main", "webhook", "ci", "writer")
	if err != nil || len(res.Agents) != 1 || res.Agents[0] != "writer" || res.Message.AuthorType != "webhook" {
		t.Fatalf("res = %+v, %v", res, err)
	}
	ev.waitIdle(t)
}

func TestKnowledge(t *testing.T) {
	now := time.Now()
	svc, ev, l := newClockSvc(t, &now)
	if _, err := svc.AddDocument("writer", "empty.md", "  "); err == nil {
		t.Error("empty file should fail")
	}
	if _, err := svc.AddDocument("writer", "bad.bin", string([]byte{0xff, 0xfe})); err == nil {
		t.Error("binary file should fail")
	}
	d, err := svc.AddDocument("writer", "menu.md", "Coffee: 25000 rupiah\n\nTea: 15000 rupiah")
	if err != nil || d.Chunks != 1 {
		t.Fatalf("doc = %+v, %v", d, err)
	}
	hits, _ := svc.SearchDocuments("writer", "tea")
	if len(hits) != 1 || hits[0].Name != "menu.md" {
		t.Errorf("hits = %+v", hits)
	}
	if hits, _ := svc.SearchDocuments("assistant", "tea"); len(hits) != 0 {
		t.Errorf("another agent's files were searched: %+v", hits)
	}
	svc.Send(MainChannelID, "", "@writer price of tea?")
	ev.waitIdle(t)
	if sys := l.reqs[len(l.reqs)-1].Messages[0].Content; !strings.Contains(sys, "knowledge files: menu.md") {
		t.Errorf("no knowledge hint: %q", sys)
	}
}

func TestChunkText(t *testing.T) {
	long := strings.Repeat("word ", 700) // 3500 chars, one paragraph
	chunks := ChunkText("intro\n\n"+long+"\n\noutro", 1200)
	if len(chunks) < 3 {
		t.Fatalf("chunks = %d", len(chunks))
	}
	total := 0
	for _, c := range chunks {
		if len(c) > 1200 {
			t.Errorf("chunk too long: %d", len(c))
		}
		total += strings.Count(c, "word")
	}
	if total != 700 {
		t.Errorf("lost words: %d", total)
	}
	if got := ChunkText("a\n\nb", 1200); len(got) != 1 || got[0] != "a\n\nb" {
		t.Errorf("small text = %q", got)
	}
}
