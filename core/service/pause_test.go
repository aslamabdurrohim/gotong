package service

import (
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
)

func TestReplyPause(t *testing.T) {
	cost := llm.Usage{Cost: 0.04}
	cases := []struct {
		name string
		a    agent.Agent
		out  agent.Outcome
		want *store.Pause
	}{
		{"no limit", agent.Agent{Handle: "a"}, agent.Outcome{Steps: 3, Usage: cost}, nil},
		{"steps (default 8)", agent.Agent{Handle: "a"}, agent.Outcome{HitLimit: true, Limit: agent.LimitSteps, Steps: 8, Usage: cost},
			&store.Pause{By: store.PauseSteps, Spent: 8, Cap: 8, Cost: 0.04, Agent: "a"}},
		{"cost", agent.Agent{Handle: "a", MaxCostUSD: 0.03}, agent.Outcome{HitLimit: true, Limit: agent.LimitCost, Usage: cost},
			&store.Pause{By: store.PauseCost, Spent: 0.04, Cap: 0.03, Agent: "a"}},
		{"repeat", agent.Agent{Handle: "a"}, agent.Outcome{HitLimit: true, Limit: agent.LimitRepeat, Usage: cost},
			&store.Pause{By: store.PauseRepeat, Cap: 5, Cost: 0.04, Agent: "a"}},
	}
	for _, c := range cases {
		got := replyPause(c.a, c.out, time.Minute)
		if (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
			t.Errorf("%s: pause = %+v, want %+v", c.name, got, c.want)
		}
	}
	if p := replyPause(agent.Agent{MaxMinutes: 2}, agent.Outcome{HitLimit: true, Limit: agent.LimitTime}, 2*time.Minute); p.Spent != 2 || p.Cap != 2 {
		t.Errorf("time pause = %+v", p)
	}
}

// lastPause is the Pause of the newest message in #main.
func lastPause(t *testing.T, svc *Service) (Message, *store.Pause) {
	t.Helper()
	h, _ := svc.History(MainChannelID)
	last := h[len(h)-1]
	if last.Pause == nil {
		t.Fatalf("no pause on %+v", last)
	}
	return last, last.Pause
}

func TestChainPauses(t *testing.T) {
	svc, ev := newPingPong(t, pingPong(0), Limits{MaxHops: 2, CostCapUSD: 10})
	svc.Send(MainChannelID, "", "@ping start")
	ev.waitIdle(t)
	m, p := lastPause(t, svc)
	if m.AuthorType != "system" || m.Limit != "" || *p != (store.Pause{By: store.PauseHops, Spent: 3, Cap: 2, Agent: "pong"}) {
		t.Errorf("hops: %+v %+v", m, p)
	}

	svc, ev = newPingPong(t, pingPong(0.2), Limits{MaxHops: 10, CostCapUSD: 0.25})
	svc.Send(MainChannelID, "", "@ping start")
	ev.waitIdle(t)
	if _, p := lastPause(t, svc); p.By != store.PauseChainCost || p.Cap != 0.25 || p.Spent < 0.39 || p.Agent != "ping" {
		t.Errorf("message cost: %+v", p)
	}

	svc, ev = newPingPong(t, pingPong(0.2), Limits{MaxHops: 10, CostCapUSD: 10, MonthlyCapUSD: 0.5})
	svc.Send(MainChannelID, "", "@ping start")
	ev.waitIdle(t)
	if _, p := lastPause(t, svc); p.By != store.PauseMonthly || p.Cap != 0.5 || p.Spent < 0.59 || p.Agent != "pong" {
		t.Errorf("monthly: %+v", p)
	}
}

func TestReplyKeepsItsCost(t *testing.T) {
	svc, ev := newPingPong(t, pingPong(0.012), Limits{MaxHops: 0, CostCapUSD: 10})
	svc.Send(MainChannelID, "", "@ping start")
	ev.waitIdle(t)
	h, _ := svc.History(MainChannelID)
	r := h[len(h)-2] // the last one is the hand-off notice
	if r.AuthorType != "agent" || r.CostUSD != 0.012 || r.Model != "P" || r.Steps != 1 || r.Pause != nil {
		t.Errorf("reply = %+v", r)
	}
	if !ev.sent(EvRunCost) {
		t.Error("no run:cost event while it worked")
	}
}

func TestProviderMonthlyLimit(t *testing.T) {
	svc, ev := newPingPong(t, pingPong(0.2), Limits{MaxHops: 10, CostCapUSD: 10})
	// pong's provider is over its own limit; ping's has none.
	svc.SetProviderLimit(func(handle string) (string, float64, float64) {
		if handle == "pong" {
			return "OpenRouter Work", 3, 2.5
		}
		return "OpenRouter Private", 9, 0
	})
	svc.Send(MainChannelID, "", "@ping start")
	ev.waitIdle(t)
	m, p := lastPause(t, svc)
	if *p != (store.Pause{By: store.PauseProviderMonthly, Spent: 3, Cap: 2.5, Agent: "pong", Provider: "OpenRouter Work"}) ||
		!strings.Contains(m.Text, "OpenRouter Work already spent $3.00 this month") {
		t.Errorf("pause %+v text %q", p, m.Text)
	}
}
