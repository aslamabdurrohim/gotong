package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/llm"
)

// fakeTool answers a watcher's check with whatever the test sets.
type fakeTool struct {
	mu    sync.Mutex
	ans   string
	err   error
	calls []string
}

func (f *fakeTool) check(_ context.Context, w Watch) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, w.Tool+" "+string(w.Args))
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

func TestWatcher_SmartFilter(t *testing.T) {
	now := time.Date(2026, 12, 25, 9, 0, 0, 0, time.Local)
	svc, ev, _ := newClockSvc(t, &now)
	ft := &fakeTool{ans: "issue 1: old"}
	svc.SetWatchChecker(ft.check)
	var asked []string
	answer, fail := false, error(nil)
	svc.SetWatchAsker(func(_ context.Context, q, items string) (bool, string, llm.Usage, error) {
		asked = append(asked, q+" | "+items)
		return answer, "cheap/model", llm.Usage{Cost: 0.0002}, fail
	})
	r, err := svc.SaveRoutine(Routine{Name: "Bugs", Agent: "writer", Prompt: "Look at it.", Schedule: "every 5m", Enabled: true,
		Watch: &Watch{Tool: "gh__issues", Ask: "  Is any of these a real bug report?  "}})
	if err != nil || r.Watch.Ask != "Is any of these a real bug report?" {
		t.Fatalf("save: %+v %v", r.Watch, err)
	}
	if _, err := svc.SaveRoutine(Routine{Name: "x", Agent: "writer", Prompt: "p", Schedule: "every 5m",
		Watch: &Watch{Tool: "gh__issues", Ask: strings.Repeat("q", WatchMaxAsk+1)}}); err == nil {
		t.Error("a long question passed")
	}
	step := func() {
		now = now.Add(5 * time.Minute)
		svc.Tick(now)
		ev.waitIdle(t)
	}
	step() // remembers; nothing new, so the model is not asked
	if len(asked) != 0 {
		t.Fatal("asked the model with nothing new")
	}
	// New item, the model says no: the agent sleeps, the answer shows.
	ft.set("issue 1: old\nissue 2: thanks for the app!", nil)
	step()
	if len(asked) != 1 || !strings.Contains(asked[0], "real bug report? | - issue 2: thanks") {
		t.Fatalf("asked = %v", asked)
	}
	if h, _ := svc.History(MainChannelID); len(h) != 0 {
		t.Fatal("woke although the model said no")
	}
	rs, _ := svc.Routines()
	if rs[0].Watch.LastAsk != "no" || rs[0].Watch.LastNew != 1 {
		t.Errorf("after no: %+v", rs[0].Watch)
	}
	// The cost is recorded as a run.
	if month, _ := svc.MonthSpent(); month < 0.0002 {
		t.Errorf("month spent = %v", month)
	}
	// Yes: the agent wakes.
	answer = true
	ft.set("issue 1: old\nissue 2: thanks for the app!\nissue 3: crash on login", nil)
	step()
	if h, _ := svc.History(MainChannelID); len(h) != 2 || !strings.Contains(h[0].Text, "crash on login") {
		t.Fatalf("after yes: %+v", h)
	}
	// The model fails: the agent wakes anyway (nothing is dropped).
	answer, fail = false, errors.New("model is down")
	ft.set("issue 1: old\nissue 2: thanks for the app!\nissue 3: crash on login\nissue 4: data lost", nil)
	step()
	if h, _ := svc.History(MainChannelID); len(h) != 4 {
		t.Fatal("a failed filter dropped the new item")
	}
	rs, _ = svc.Routines()
	if !strings.Contains(rs[0].Watch.LastAsk, "model is down") {
		t.Errorf("lastAsk = %q", rs[0].Watch.LastAsk)
	}
	// Changing only the question keeps what was seen.
	rs[0].Watch.Ask = "Anything urgent?"
	saved, _ := svc.SaveRoutine(rs[0])
	if !saved.Watch.Primed {
		t.Error("a new question forgot what was seen")
	}
}

func TestWatcher_JustTellMe(t *testing.T) {
	now := time.Date(2026, 12, 25, 9, 0, 0, 0, time.Local)
	svc, ev, l := newClockSvc(t, &now)
	ft := &fakeTool{ans: "release v1.0"}
	svc.SetWatchChecker(ft.check)
	// No agent and no prompt are needed when it only tells.
	if _, err := svc.SaveRoutine(Routine{Name: "Releases", Agent: "writer", Prompt: "p", Schedule: "every 5m", Enabled: true,
		Watch: &Watch{Tool: "gh__releases", Then: "shout"}}); err == nil || !strings.Contains(err.Error(), `"then"`) {
		t.Errorf("bad then: %v", err)
	}
	if _, err := svc.SaveRoutine(Routine{Name: "Releases", Schedule: "every 5m", Enabled: true,
		Watch: &Watch{Tool: "gh__releases", Then: WatchTell}}); err != nil {
		t.Fatal(err)
	}
	step := func() {
		now = now.Add(5 * time.Minute)
		svc.Tick(now)
		ev.waitIdle(t)
	}
	step()
	ft.set("release v1.0\nrelease v1.1 @writer look", nil)
	calls := len(l.reqs)
	step()
	h, _ := svc.History(MainChannelID)
	if len(h) != 1 || h[0].AuthorType != "routine" || h[0].Author != "Releases" ||
		!strings.Contains(h[0].Text, "New from gh__releases (1 item(s)):") || !strings.Contains(h[0].Text, "release v1.1") {
		t.Fatalf("history = %+v", h)
	}
	if len(l.reqs) != calls {
		t.Error("an agent was woken (or a model called)")
	}
	if n := ev.count(EvWatchTell); n != 1 {
		t.Errorf("watch:tell events = %d", n)
	}
}

func TestWatcher_Sources(t *testing.T) {
	now := time.Date(2026, 12, 25, 9, 0, 0, 0, time.Local)
	svc, ev, _ := newClockSvc(t, &now)
	var got []Watch
	svc.SetWatchChecker(func(_ context.Context, w Watch) (string, error) {
		got = append(got, w)
		return "a\nb", nil
	})
	for _, bad := range []Watch{
		{Source: "command"}, {Source: "command", Command: "x", CommandArgs: make([]string, 21)},
		{Source: "feed", URL: "ftp://x"}, {Source: "feed"}, {Source: "email"},
	} {
		bad := bad
		if _, err := svc.SaveRoutine(Routine{Name: "w", Agent: "writer", Prompt: "p", Schedule: "every 5m", Watch: &bad}); err == nil {
			t.Errorf("%+v passed", bad)
		}
	}
	r, err := svc.SaveRoutine(Routine{Name: "Prices", Agent: "writer", Prompt: "p", Schedule: "every 5m", Enabled: true,
		Watch: &Watch{Source: "command", Command: " /usr/local/bin/prices ", CommandArgs: []string{"BBCA"}, Tool: "left__over", URL: "https://x"}})
	if err != nil {
		t.Fatal(err)
	}
	if w := r.Watch; w.Command != "/usr/local/bin/prices" || w.Tool != "" || w.URL != "" {
		t.Errorf("command watch = %+v", w)
	}
	now = now.Add(5 * time.Minute)
	svc.Tick(now)
	ev.waitIdle(t)
	if len(got) != 1 || got[0].Source != "command" || got[0].CommandArgs[0] != "BBCA" {
		t.Errorf("checked = %+v", got)
	}
	if n := WatchName(r.Watch); n != "command /usr/local/bin/prices BBCA" {
		t.Errorf("name = %q", n)
	}
	// Another argument is another check: start again.
	rs, _ := svc.Routines()
	rs[0].Watch.CommandArgs = []string{"TLKM"}
	if s, _ := svc.SaveRoutine(rs[0]); s.Watch.Primed {
		t.Error("a changed command kept the memory")
	}
	f, err := svc.SaveRoutine(Routine{Name: "Releases", Agent: "writer", Prompt: "p", Schedule: "every 1h",
		Watch: &Watch{Source: "feed", URL: "https://github.com/o/r/releases.atom"}})
	if err != nil || WatchName(f.Watch) != "feed https://github.com/o/r/releases.atom" {
		t.Errorf("feed: %+v %v", f.Watch, err)
	}
}

func TestWatcher_EmailSource(t *testing.T) {
	now := time.Date(2026, 12, 25, 9, 0, 0, 0, time.Local)
	svc, _, _ := newClockSvc(t, &now)
	for _, bad := range []*Mailbox{nil, {Host: "bad host", User: "x"}, {Host: "imap.test"}, {Host: "imap.test", User: "x", Port: 70000}, {Host: "imap.test", User: "x", Folder: "a\nb"}} {
		if _, err := svc.SaveRoutine(Routine{Name: "Mail", Agent: "writer", Prompt: "p", Schedule: "every 15m", Watch: &Watch{Source: "email", Mail: bad}}); err == nil {
			t.Errorf("%+v passed", bad)
		}
	}
	r, err := svc.SaveRoutine(Routine{Name: "Mail", Agent: "writer", Prompt: "p", Schedule: "every 15m",
		Watch: &Watch{Source: "email", Mail: &Mailbox{Host: " imap.gmail.com ", User: " sam@example.com "}, Tool: "x__y"}})
	if err != nil {
		t.Fatal(err)
	}
	if m := r.Watch.Mail; m.Port != 993 || m.Folder != "INBOX" || m.Host != "imap.gmail.com" || r.Watch.Tool != "" {
		t.Errorf("mail = %+v %+v", m, r.Watch)
	}
	if WatchName(r.Watch) != "email sam@example.com (INBOX)" || WatchMailSecret("Sam@Example.com ", " imap.gmail.com") != "watch-mail-sam@example.com@imap.gmail.com" {
		t.Errorf("name %q", WatchName(r.Watch))
	}
	// Another folder is another check.
	rs, _ := svc.Routines()
	if !rs[0].Watch.SameCheck(r.Watch) {
		t.Error("same mailbox is not the same check")
	}
	other := *r.Watch
	m := *other.Mail
	m.Folder = "Work"
	other.Mail = &m
	if r.Watch.SameCheck(&other) {
		t.Error("another folder counted as the same check")
	}
}
