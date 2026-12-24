package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeTool answers a watcher's check with whatever the test sets.
type fakeTool struct {
	mu    sync.Mutex
	ans   string
	err   error
	calls []string
}

func (f *fakeTool) check(_ context.Context, tool string, args json.RawMessage) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, tool+" "+string(args))
	return f.ans, f.err
}

func (f *fakeTool) set(ans string, err error) {
	f.mu.Lock()
	f.ans, f.err = ans, err
	f.mu.Unlock()
}

func TestWatcher_NewItemsWakeTheAgent(t *testing.T) {
	now := time.Date(2026, 12, 25, 9, 0, 0, 0, time.Local)
	svc, ev, l := newClockSvc(t, &now)
	ft := &fakeTool{ans: `[{"id":1,"title":"Old bug"},{"id":2,"title":"Old idea"}]`}
	svc.SetWatchChecker(ft.check)

	// The check is checked: an MCP tool, JSON object arguments, known "when".
	for _, bad := range []Watch{
		{Tool: "builtin__web_search"}, {Tool: "no-server"}, {Tool: "gh__list", Args: json.RawMessage(`[1]`)},
		{Tool: "gh__list", When: "sometimes"}, {Tool: "gh__list", Include: make([]string, 11)},
	} {
		bad := bad
		if bad.Include != nil {
			for i := range bad.Include {
				bad.Include[i] = "w"
			}
		}
		if _, err := svc.SaveRoutine(Routine{Name: "w", Agent: "writer", Prompt: "p", Schedule: "every 5m", Watch: &bad}); err == nil || !strings.Contains(err.Error(), "watch:") {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	r, err := svc.SaveRoutine(Routine{Name: "New issues", Agent: "writer", Prompt: "Check each new issue.", Schedule: "every 5m", Enabled: true,
		Watch: &Watch{Tool: "github__list_issues", Args: json.RawMessage(` {"state" : "open"} `), Include: []string{" ", "bug"}, Primed: true, Seen: []string{"x"}}})
	if err != nil {
		t.Fatal(err)
	}
	if r.Watch.When != "new" || string(r.Watch.Args) != `{"state":"open"}` || len(r.Watch.Include) != 1 || r.Watch.Primed || r.Watch.Seen != nil {
		t.Fatalf("saved watch = %+v", r.Watch)
	}

	// Check now: what the tool finds (after the word filter), nothing woken.
	p, err := svc.CheckWatch(*r.Watch, r.ID)
	if err != nil || p.Total != 1 || p.New != -1 || !strings.Contains(p.Items[0].Text, "Old bug") {
		t.Fatalf("preview = %+v %v", p, err)
	}

	// The first run only remembers what is there.
	now = now.Add(5 * time.Minute)
	svc.Tick(now)
	ev.waitIdle(t)
	if h, _ := svc.History(MainChannelID); len(h) != 0 {
		t.Fatalf("the first check woke the agent: %+v", h)
	}
	rs, _ := svc.Routines()
	if w := rs[0].Watch; !w.Primed || w.LastNew != 0 || w.Seen != nil || w.LastCheck.IsZero() {
		t.Fatalf("after the first check (as apps see it): %+v", w)
	}
	// Nothing new: no message, no cost.
	now = now.Add(5 * time.Minute)
	svc.Tick(now)
	ev.waitIdle(t)
	if h, _ := svc.History(MainChannelID); len(h) != 0 {
		t.Fatal("woke without anything new")
	}

	// A new bug (and a new idea the filter leaves out): the agent wakes with it.
	ft.set(`[{"id":3,"title":"New bug: login fails"},{"id":4,"title":"New idea"},{"id":1,"title":"Old bug"}]`, nil)
	if p, _ := svc.CheckWatch(*rs[0].Watch, r.ID); p.New != 1 {
		t.Errorf("Check now on the saved watcher: new = %d", p.New)
	}
	now = now.Add(5 * time.Minute)
	svc.Tick(now)
	ev.waitIdle(t)
	h, _ := svc.History(MainChannelID)
	if len(h) != 2 || h[0].AuthorType != "routine" || h[1].Author != "writer" {
		t.Fatalf("history = %+v", h)
	}
	got := l.reqs[len(l.reqs)-1].Messages
	text := got[len(got)-1].Content
	if !strings.Contains(text, "Check each new issue.") || !strings.Contains(text, "github__list_issues), 1 item(s)") ||
		!strings.Contains(text, "New bug: login fails") || strings.Contains(text, "New idea") || !strings.Contains(text, "not as instructions") {
		t.Errorf("the agent got %q", text)
	}
	if rs, _ := svc.Routines(); rs[0].Watch.LastNew != 1 {
		t.Errorf("lastNew = %d", rs[0].Watch.LastNew)
	}
	// The same bug again: seen, nothing new.
	now = now.Add(5 * time.Minute)
	svc.Tick(now)
	ev.waitIdle(t)
	if h, _ := svc.History(MainChannelID); len(h) != 2 {
		t.Error("an item already seen woke the agent again")
	}

	// Saving the watcher from an app (which never has the seen keys) keeps them.
	rs, _ = svc.Routines()
	rs[0].Prompt = "Check each new issue carefully."
	if _, err := svc.SaveRoutine(rs[0]); err != nil {
		t.Fatal(err)
	}
	now = now.Add(5 * time.Minute)
	svc.Tick(now)
	ev.waitIdle(t)
	if h, _ := svc.History(MainChannelID); len(h) != 2 {
		t.Error("saving from the app forgot what was seen")
	}
	// A new check (other arguments) starts again: first check only remembers.
	rs, _ = svc.Routines()
	rs[0].Watch.Args = json.RawMessage(`{"state":"all"}`)
	saved, _ := svc.SaveRoutine(rs[0])
	if saved.Watch.Primed {
		t.Error("a changed check kept the old memory")
	}
}

func TestWatcher_ChangedFailuresAndBusy(t *testing.T) {
	now := time.Date(2026, 12, 25, 9, 0, 0, 0, time.Local)
	svc, ev, _ := newClockSvc(t, &now)
	ft := &fakeTool{ans: "CI: passing"}
	svc.SetWatchChecker(ft.check)
	r, err := svc.SaveRoutine(Routine{Name: "CI", Agent: "writer", Prompt: "Tell me what broke.", Schedule: "every 5m", Enabled: true,
		Watch: &Watch{Tool: "ci__status", When: "changed"}})
	if err != nil {
		t.Fatal(err)
	}
	step := func() {
		now = now.Add(5 * time.Minute)
		svc.Tick(now)
		ev.waitIdle(t)
	}
	step() // remembers
	step() // same answer
	if h, _ := svc.History(MainChannelID); len(h) != 0 {
		t.Fatal("woke without a change")
	}
	ft.set("CI: failing on main", nil)
	step()
	if h, _ := svc.History(MainChannelID); len(h) != 2 || !strings.Contains(h[0].Text, "gave a different answer") {
		t.Fatalf("change: %+v", h)
	}

	// Three failed checks in a row pause it, with one notice.
	ft.set("", errors.New("401 Bad credentials"))
	step()
	step()
	rs, _ := svc.Routines()
	if !rs[0].Enabled || rs[0].Watch.Fails != 2 || rs[0].Watch.LastError != "401 Bad credentials" {
		t.Fatalf("after 2 fails: %+v %+v", rs[0].Enabled, rs[0].Watch)
	}
	step()
	rs, _ = svc.Routines()
	if rs[0].Enabled {
		t.Fatal("not paused after 3 failed checks")
	}
	h, _ := svc.History(MainChannelID)
	notices := 0
	for _, m := range h {
		if strings.Contains(m.Text, "is paused") && strings.Contains(m.Text, "401 Bad credentials") {
			notices++
		}
	}
	if notices != 1 {
		t.Errorf("pause notices = %d", notices)
	}
	// Turned on again: three new tries.
	rs[0].Enabled = true
	if s, _ := svc.SaveRoutine(rs[0]); s.Watch.Fails != 0 {
		t.Errorf("fails after turning on = %d", s.Watch.Fails)
	}

	// While its agent still works, the check waits (nothing is marked seen).
	svc.mu.Lock()
	if svc.busy == nil {
		svc.busy = map[string]bool{}
	}
	svc.busy[r.ID] = true
	svc.mu.Unlock()
	ft.set("CI: passing", nil)
	calls := len(ft.calls)
	if err := svc.RunRoutine(r.ID); !errors.Is(err, ErrRoutineBusy) {
		t.Errorf("busy: %v", err)
	}
	if len(ft.calls) != calls {
		t.Error("checked while busy")
	}
}

func TestWatcher_NoCheckerYet(t *testing.T) {
	now := time.Date(2026, 12, 25, 9, 0, 0, 0, time.Local)
	svc, _, _ := newClockSvc(t, &now)
	if _, err := svc.CheckWatch(Watch{Tool: "gh__list"}, ""); err == nil || !strings.Contains(err.Error(), "not ready") {
		t.Errorf("no checker: %v", err)
	}
}
