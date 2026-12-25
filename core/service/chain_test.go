package service

import (
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
)

func pingPong(cost float64) *funcLLM {
	return &funcLLM{fn: func(req llm.Request) *llm.Result {
		if req.Model == "P" {
			return &llm.Result{Content: "@pong your turn", Usage: llm.Usage{Cost: cost}}
		}
		return &llm.Result{Content: "@ping back to you", Usage: llm.Usage{Cost: cost}}
	}}
}

func newPingPong(t *testing.T, l *funcLLM, lim Limits) (*Service, *events) {
	t.Helper()
	ev := newEvents()
	svc, err := New(&agent.Runner{LLM: l}, store.NewMem(),
		[]agent.Agent{{Handle: "ping", Model: "P"}, {Handle: "pong", Model: "Q"}}, "ping", ev)
	if err != nil {
		t.Fatal(err)
	}
	svc.SetLimits(lim)
	return svc, ev
}

func TestChain_HopLimit(t *testing.T) {
	svc, ev := newPingPong(t, pingPong(0), Limits{MaxHops: 2, CostCapUSD: 10})
	svc.Send(MainChannelID, "", "@ping start")
	ends := ev.waitIdle(t)
	// ping(hop0) → pong(hop1) → ping(hop2) → pong would be hop 3: stopped.
	if len(ends) != 3 {
		t.Fatalf("runs = %d, want 3", len(ends))
	}
	if ev.count(EvNotice) != 1 {
		t.Errorf("notices = %d, want 1", ev.count(EvNotice))
	}
	h, _ := svc.History(MainChannelID)
	last := h[len(h)-1]
	if last.AuthorType != "system" || !strings.Contains(last.Text, "2 time(s)") {
		t.Errorf("last message = %+v", last)
	}
}

func TestChain_CostCap(t *testing.T) {
	svc, ev := newPingPong(t, pingPong(0.2), Limits{MaxHops: 10, CostCapUSD: 0.25})
	svc.Send(MainChannelID, "", "@ping start")
	ends := ev.waitIdle(t)
	// ping costs 0.2 (< cap, so pong may run), pong brings it to 0.4: stop.
	if len(ends) != 2 {
		t.Fatalf("runs = %d, want 2", len(ends))
	}
	h, _ := svc.History(MainChannelID)
	if last := h[len(h)-1]; last.AuthorType != "system" || !strings.Contains(last.Text, "limit $0.25") {
		t.Errorf("last message = %+v", last)
	}
}

func TestChain_SystemNotesNotSentToModel(t *testing.T) {
	l := pingPong(0)
	svc, ev := newPingPong(t, l, Limits{MaxHops: 0, CostCapUSD: 10})
	svc.Send(MainChannelID, "", "@ping one")
	ev.waitIdle(t)
	svc.Send(MainChannelID, "", "@ping two")
	ev.waitIdle(t)
	last := l.reqs[len(l.reqs)-1]
	for _, m := range last.Messages {
		if strings.Contains(m.Content, "pass work") {
			t.Fatalf("system note reached the model: %q", m.Content)
		}
	}
}

func TestChain_MonthlyCap(t *testing.T) {
	svc, ev := newPingPong(t, pingPong(0.2), Limits{MaxHops: 10, CostCapUSD: 10, MonthlyCapUSD: 0.5})
	svc.Send(MainChannelID, "", "@ping start")
	ends := ev.waitIdle(t)
	// 0.2, 0.4 (still under $0.50), 0.6: the fourth reply is stopped.
	if len(ends) != 3 {
		t.Fatalf("runs = %d, want 3", len(ends))
	}
	if !ev.has(EvNotice, "monthly limit $0.50") {
		t.Error("no monthly limit notice")
	}
	if spent, err := svc.MonthSpent(); err != nil || spent < 0.59 || spent > 0.61 {
		t.Errorf("month spent = %v, %v", spent, err)
	}
	// A new message this month gets no reply at all.
	svc.Send(MainChannelID, "", "@pong hello")
	if ends := ev.waitIdle(t); len(ends) != 0 {
		t.Errorf("runs after the limit = %d", len(ends))
	}
	// Raising the limit lets agents answer again.
	svc.SetLimits(Limits{MaxHops: 0, CostCapUSD: 10, MonthlyCapUSD: 5})
	svc.Send(MainChannelID, "", "@pong hello again")
	if ends := ev.waitIdle(t); len(ends) != 1 {
		t.Errorf("runs after raising the limit = %d", len(ends))
	}
}

// A hand-off: writer's finished reply goes on to reviewer in the same
// thread, with a notice; not when the reply asks @you or mentions an agent,
// and never past the hop limit.
func TestHandOff(t *testing.T) {
	l := &funcLLM{fn: func(req llm.Request) *llm.Result {
		var all []string
		for _, m := range req.Messages[1:] {
			all = append(all, m.Content)
		}
		last := strings.Join(all, "\n")
		switch {
		case req.Model == "R":
			return &llm.Result{Content: "Reviewed: looks good."}
		case strings.Contains(last, "let assistant"): // first: the history also has "ask me"
			return &llm.Result{Content: "@assistant please post it."}
		case strings.Contains(last, "ask me"):
			return &llm.Result{Content: "@you which tone do you want?"}
		}
		return &llm.Result{Content: "Draft: hello world."}
	}}
	ev := newEvents()
	svc, err := New(&agent.Runner{LLM: l}, store.NewMem(), []agent.Agent{
		{Handle: "assistant", Model: "A"},
		{Handle: "writer", Model: "W", HandOff: "reviewer"},
		{Handle: "reviewer", Model: "R", HandOff: "writer"}, // a loop: the hop limit ends it
	}, "assistant", ev)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveAgent(agent.Agent{Handle: "self", Model: "m", HandOff: "self"}, true); err == nil {
		t.Error("an agent handed off to itself")
	}
	svc.SetLimits(Limits{MaxHops: 2})
	res, err := svc.Send(MainChannelID, "", "@writer draft a greeting")
	if err != nil {
		t.Fatal(err)
	}
	ev.waitIdle(t)
	_ = res
	h, _ := svc.History(MainChannelID)
	var seq []string
	for _, m := range h {
		seq = append(seq, m.Author+": "+m.Text)
	}
	got := strings.Join(seq, "\n")
	for _, want := range []string{"@writer hands off to @reviewer.", "reviewer: Reviewed: looks good.", "@reviewer hands off to @writer.", "agents can only pass work to each other 2 time(s)"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	// Asking you, or mentioning another agent: no hand-off.
	for _, text := range []string{"@writer ask me first", "@writer let assistant post"} {
		before, _ := svc.History(MainChannelID)
		if _, err := svc.Send(MainChannelID, "", text); err != nil {
			t.Fatal(err)
		}
		ev.waitIdle(t)
		th, _ := svc.History(MainChannelID)
		for _, m := range th[len(before):] {
			if strings.Contains(m.Text, "hands off") || m.Author == "reviewer" {
				t.Errorf("%q handed off: %+v", text, m)
			}
		}
	}
}
