package service

import (
	"context"
	"fmt"
	"time"

	"github.com/aslamabdurrohim/gotong/core/store"
)

// ActivityDays is how far back an agent's activity view looks.
const ActivityDays = 7

// MaxActivityRuns is how many runs the view lists.
const MaxActivityRuns = 50

// AgentActivity is what one agent did lately: totals for today and the
// last 7 days, and its runs (newest first) with why they failed or stopped.
type AgentActivity struct {
	Agent string        `json:"agent"`
	Today ActivityTotal `json:"today"`
	Week  ActivityTotal `json:"week"`
	Runs  []RunInfo     `json:"runs"`
}

// ActivityTotal sums runs in a period.
type ActivityTotal struct {
	Runs    int     `json:"runs"`
	Failed  int     `json:"failed"`
	Stopped int     `json:"stopped"` // stopped at one of its limits
	Tokens  int     `json:"tokens"`
	CostUSD float64 `json:"costUsd"`
}

// RunInfo is one run, with where it happened.
type RunInfo struct {
	store.Run
	Channel string  `json:"channel"` // "#main", "DM", or "" when the channel is gone
	Seconds float64 `json:"seconds"`
}

// Activity returns what an agent did in the last ActivityDays days. now is
// passed for tests; use time.Now().
func (s *Service) Activity(handle string, now time.Time) (AgentActivity, error) {
	handle = normalizeHandle(handle)
	if _, ok := s.Agent(handle); !ok {
		return AgentActivity{}, fmt.Errorf("unknown agent @%s", handle)
	}
	ctx := context.Background()
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	runs, err := s.st.ListRuns(ctx, handle, midnight.AddDate(0, 0, -(ActivityDays-1)), 1000)
	if err != nil {
		return AgentActivity{}, err
	}
	names := map[string]string{}
	if chs, err := s.st.ListChannels(ctx); err == nil {
		for _, c := range chs {
			if c.Kind == store.KindDM {
				names[c.ID] = "DM"
			} else {
				names[c.ID] = "#" + c.Name
			}
		}
	}
	out := AgentActivity{Agent: handle, Runs: []RunInfo{}}
	add := func(t *ActivityTotal, r store.Run) {
		t.Runs++
		t.Tokens += r.PromptTokens + r.CompletionTokens
		t.CostUSD += r.CostUSD
		if r.Status == "failed" {
			t.Failed++
		}
		if r.Limit != "" {
			t.Stopped++
		}
	}
	for _, r := range runs {
		add(&out.Week, r)
		if !r.StartedAt.Before(midnight) {
			add(&out.Today, r)
		}
		if len(out.Runs) < MaxActivityRuns {
			out.Runs = append(out.Runs, RunInfo{Run: r, Channel: names[r.ChannelID], Seconds: r.FinishedAt.Sub(r.StartedAt).Seconds()})
		}
	}
	return out, nil
}
