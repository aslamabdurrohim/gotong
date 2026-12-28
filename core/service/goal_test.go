package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// goalSvc has @dev (#main's default agent) and @other. The agent answers
// "part N" for its Nth reply (or reply(n) if set); the helper (checker)
// answers check(round) and records what it read.
type goalFixture struct {
	svc    *Service
	ev     *events
	l      *funcLLM
	mu     sync.Mutex
	checks []string
	reply  func(n int) llm.Result
	check  func(n int) (string, error)
	cost   float64 // cost of each agent reply
}

func goalSvc(t *testing.T) *goalFixture {
	t.Helper()
	f := &goalFixture{}
	n := 0
	f.l = &funcLLM{fn: func(req llm.Request) *llm.Result {
		f.mu.Lock()
		n++
		k, reply, cost := n, f.reply, f.cost
		f.mu.Unlock()
		r := llm.Result{Content: "part " + string(rune('0'+k))}
		if reply != nil {
			r = reply(k)
		}
		r.Usage.Cost = cost
		return &r
	}}
	f.ev = newEvents()
	svc, err := New(&agent.Runner{LLM: f.l}, store.NewMem(), []agent.Agent{
		{Handle: "dev", Model: "M"}, {Handle: "other", Model: "M"},
	}, "dev", f.ev)
	if err != nil {
		t.Fatal(err)
	}
	svc.SetHelper(func(_ context.Context, system, user string) (string, string, llm.Usage, error) {
		f.mu.Lock()
		f.checks = append(f.checks, user)
		k, check := len(f.checks), f.check
		f.mu.Unlock()
		if !strings.Contains(system, "progress toward a goal") {
			return "", "", llm.Usage{}, errors.New("not the goal check")
		}
		text, err := `{"status":"continue","reason":"more to do","next":"write the next part"}`, error(nil)
		if check != nil {
			text, err = check(k)
		}
		return text, "cheap/m", llm.Usage{Cost: 0.001}, err
	})
	f.svc = svc
	return f
}

func TestGoal_ChecksBeforeSending(t *testing.T) {
	svc, err := New(&agent.Runner{}, store.NewMem(), []agent.Agent{{Handle: "dev", Model: "M"}}, "dev", newEvents())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Goal(MainChannelID, "", "write a guide", 0, 0); err == nil || !strings.Contains(err.Error(), "helper model") {
		t.Fatalf("no helper: err = %v", err)
	}
	svc.SetHelper(func(context.Context, string, string) (string, string, llm.Usage, error) {
		return "", "", llm.Usage{}, nil
	})
	for _, c := range []struct {
		text   string
		rounds int
		budget float64
		want   string
	}{
		{"", 0, 0, "write the goal"},
		{strings.Repeat("x", MaxGoalText+1), 0, 0, "too long"},
		{"write a guide", 1, 0, "rounds: pick 2 to 20"},
		{"write a guide", 21, 0, "rounds"},
		{"write a guide", 5, 0.01, "budget: pick $0.05 to $20"},
		{"write a guide", 5, 50, "budget"},
	} {
		if _, err := svc.Goal(MainChannelID, "", c.text, c.rounds, c.budget); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%.20q %d %v: err = %v, want %q", c.text, c.rounds, c.budget, err, c.want)
		}
	}
	ch, err := svc.CreateChannel("quiet", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Goal(ch.ID, "", "write a guide", 0, 0); err == nil || !strings.Contains(err.Error(), "@mention the agent") {
		t.Errorf("quiet channel: err = %v", err)
	}
	if h, _ := svc.History(MainChannelID); len(h) != 0 {
		t.Errorf("a refused goal was sent: %+v", h)
	}
}

func TestGoal_RoundsUntilDone(t *testing.T) {
	f := goalSvc(t)
	f.check = func(n int) (string, error) {
		if n < 3 {
			return "```json\n{\"status\":\"continue\",\"reason\":\"more\",\"next\":\"write part " + string(rune('0'+n+1)) + "\"}\n```", nil
		}
		return `{"status":"done","reason":"All three parts are written.","next":""}`, nil
	}
	var mu sync.Mutex
	var starts []RunStart
	f.ev.on = func(_ string, data any) {
		if s, ok := data.(RunStart); ok {
			mu.Lock()
			starts = append(starts, s)
			mu.Unlock()
		}
	}
	if _, err := f.svc.Goal(MainChannelID, "", "write a guide in three parts", 5, 1); err != nil {
		t.Fatal(err)
	}
	f.ev.waitIdle(t)
	// Like any message in #main, the replies come in #main.
	h, _ := f.svc.History(MainChannelID)
	var agentN int
	var notes []string
	for _, m := range h {
		switch m.AuthorType {
		case "agent":
			agentN++
		case "system":
			notes = append(notes, m.Text)
		}
	}
	if agentN != 3 {
		t.Fatalf("%d replies, want 3; history %+v", agentN, h)
	}
	if len(notes) != 3 || !strings.Contains(notes[0], "round 2 of 5") || !strings.Contains(notes[0], "write part 2") ||
		!strings.Contains(notes[1], "round 3 of 5") || !strings.Contains(notes[2], "Goal done in 3 round(s)") ||
		!strings.Contains(notes[2], "All three parts are written.") {
		t.Errorf("notes = %q", notes)
	}
	mu.Lock()
	if len(starts) != 3 || starts[0].GoalRound != 1 || starts[2].GoalRound != 3 || starts[2].GoalRounds != 5 {
		t.Errorf("starts = %+v", starts)
	}
	mu.Unlock()
	// Each round's instructions say the goal, the round and what is next.
	f.l.mu.Lock()
	sys2 := f.l.reqs[1].Messages[0].Content
	f.l.mu.Unlock()
	for _, want := range []string{"## Goal mode", "round 2 of at most 5", "write a guide in three parts", "still to do: write part 2"} {
		if !strings.Contains(sys2, want) {
			t.Errorf("round 2 instructions lack %q:\n%s", want, sys2)
		}
	}
	// The checker read the goal and the latest reply.
	f.mu.Lock()
	if len(f.checks) != 3 || !strings.Contains(f.checks[1], "write a guide in three parts") || !strings.Contains(f.checks[1], "part 2") {
		t.Errorf("checks = %q", f.checks)
	}
	f.mu.Unlock()

	// The next normal message is a normal reply: no goal, no check.
	if _, err := f.svc.Send(MainChannelID, "", "thanks"); err != nil {
		t.Fatal(err)
	}
	f.ev.waitIdle(t)
	f.l.mu.Lock()
	last := f.l.reqs[len(f.l.reqs)-1].Messages[0].Content
	f.l.mu.Unlock()
	if strings.Contains(last, "## Goal mode") {
		t.Error("a normal reply got the goal instructions")
	}
	f.mu.Lock()
	if len(f.checks) != 3 {
		t.Errorf("a normal reply was checked: %d checks", len(f.checks))
	}
	f.mu.Unlock()
}

func TestGoal_Stops(t *testing.T) {
	for _, c := range []struct {
		name    string
		rounds  int
		budget  float64
		cost    float64
		reply   func(n int) llm.Result
		check   func(n int) (string, error)
		replies int
		want    string
	}{
		{name: "rounds used", rounds: 2, budget: 1, replies: 2, want: "all 2 rounds are used"},
		{name: "budget used", rounds: 5, budget: 0.05, cost: 0.03, replies: 2, want: "its budget is used ($0.06 of $0.05)"},
		{name: "blocked", rounds: 5, budget: 1, replies: 1,
			check: func(int) (string, error) {
				return `{"status":"blocked","reason":"It needs the API key from the user","next":""}`, nil
			},
			want: "Goal paused after round 1: It needs the API key from the user."},
		{name: "asks you", rounds: 5, budget: 1, replies: 1,
			reply: func(int) llm.Result { return llm.Result{Content: "@you which title should I use?"} },
			want:  "asked you something"},
		{name: "check fails", rounds: 5, budget: 1, replies: 1,
			check: func(int) (string, error) { return "", errors.New("timeout") },
			want:  "the progress check failed (timeout)"},
		{name: "check unreadable", rounds: 5, budget: 1, replies: 1,
			check: func(int) (string, error) { return `{"status":"maybe"}`, nil },
			want:  `the check answered "maybe"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := goalSvc(t)
			f.reply, f.check, f.cost = c.reply, c.check, c.cost
			if _, err := f.svc.Goal(MainChannelID, "", "write a guide", c.rounds, c.budget); err != nil {
				t.Fatal(err)
			}
			f.ev.waitIdle(t)
			h, _ := f.svc.History(MainChannelID)
			var replies int
			var notes []string
			for _, m := range h {
				switch {
				case m.AuthorType == "agent" && m.Status == "done":
					replies++
				case m.AuthorType == "system":
					notes = append(notes, m.Text)
				}
			}
			if replies != c.replies {
				t.Errorf("%d replies, want %d", replies, c.replies)
			}
			if len(notes) == 0 || !strings.Contains(notes[len(notes)-1], c.want) {
				t.Errorf("notes = %q, want last to have %q", notes, c.want)
			}
		})
	}
}

func TestGoal_OnlyItsAgentWorks(t *testing.T) {
	f := goalSvc(t)
	f.reply = func(n int) llm.Result { return llm.Result{Content: "done here, @other please review"} }
	f.check = func(int) (string, error) { return `{"status":"done","reason":"Done.","next":""}`, nil }
	if _, err := f.svc.Goal(MainChannelID, "", "write a guide", 3, 1); err != nil {
		t.Fatal(err)
	}
	ends := f.ev.waitIdle(t)
	if len(ends) != 1 {
		t.Errorf("%d runs; a mention during a goal started another agent", len(ends))
	}
}

func TestParseVerdict(t *testing.T) {
	v, err := parseVerdict("Sure:\n{\"status\": \" Continue \", \"reason\": \"x\", \"next\": \" add tests \"}")
	if err != nil || v.Status != "continue" || v.Next != "add tests" {
		t.Errorf("v = %+v, %v", v, err)
	}
	for _, bad := range []string{"", "no json", "{not json}", `{"status":"finished"}`} {
		if _, err := parseVerdict(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}

// errLLM always fails.
type errLLM struct{}

func (errLLM) StreamChat(context.Context, llm.Request, func(llm.Delta)) (*llm.Result, error) {
	return nil, errors.New("the model is down")
}

func TestGoal_FailedReplyStops(t *testing.T) {
	ev := newEvents()
	svc, err := New(&agent.Runner{LLM: errLLM{}}, store.NewMem(), []agent.Agent{{Handle: "dev", Model: "M"}}, "dev", ev)
	if err != nil {
		t.Fatal(err)
	}
	checked := false
	svc.SetHelper(func(context.Context, string, string) (string, string, llm.Usage, error) {
		checked = true
		return `{"status":"continue"}`, "cheap/m", llm.Usage{}, nil
	})
	if _, err := svc.Goal(MainChannelID, "", "write a guide", 3, 1); err != nil {
		t.Fatal(err)
	}
	ev.waitIdle(t)
	if !ev.has(EvNotice, "reply in round 1 failed") || checked {
		t.Errorf("checked = %v; notices: %+v", checked, ev.msgs)
	}
}
