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
