package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/store"
)

func TestSpendAlerts(t *testing.T) {
	ev := newEvents()
	st := store.NewMem()
	svc, err := New(&agent.Runner{}, st, []agent.Agent{{Handle: "a", Model: "m"}}, "a", ev)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.Local)
	svc.now = func() time.Time { return now }
	var saved []int
	svc.SetSpendAlerts("", 0, func(month string, level int) { saved = append(saved, level) })
	spend := func(usd float64) {
		st.AddRun(context.Background(), store.Run{ID: svc.newID("run"), Agent: "a", Model: "m", Status: "done", CostUSD: usd, StartedAt: now, FinishedAt: now})
	}
	spend(6)
	svc.Tick(now) // no limit: nothing
	if ev.count(EvSpendAlert) != 0 {
		t.Fatal("alert with no limit")
	}
	svc.SetLimits(Limits{MonthlyCapUSD: 10})
	svc.Tick(now) // 60%: the 50% alert
	svc.Tick(now) // not again
	spend(3)
	svc.Tick(now) // 90%: the 80% alert
	spend(2)
	svc.Tick(now) // 110%: the 100% alert
	if ev.count(EvSpendAlert) != 3 || len(saved) != 3 || saved[2] != 100 {
		t.Fatalf("alerts = %d, saved %v", ev.count(EvSpendAlert), saved)
	}
	var last string
	for _, m := range ev.msgs {
		if m.AuthorType == "system" && strings.HasPrefix(m.Text, "Spending:") {
			last = m.Text
		}
	}
	if !strings.Contains(last, "100% of your $10.00 monthly limit") || !strings.Contains(last, "Agents stop replying") {
		t.Errorf("notice = %q", last)
	}
	// A restart remembers what was told; a new month starts over.
	svc.SetSpendAlerts("2026-12", 100, nil)
	svc.Tick(now)
	if ev.count(EvSpendAlert) != 3 {
		t.Error("told again after a restart")
	}
	now = time.Date(2027, 1, 2, 10, 0, 0, 0, time.Local)
	spend(5)
	svc.Tick(now)
	if ev.count(EvSpendAlert) != 4 {
		t.Errorf("new month: alerts = %d", ev.count(EvSpendAlert))
	}
}
