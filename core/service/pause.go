package service

import (
	"context"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// A limit that stops work leaves a Pause with its numbers, so the app can
// say "Paused by: Step limit · 8 of 8 steps" in the reader's language and
// offer the next step (Continue, Change limit).

// replyPause is the Pause of a reply that stopped at one of the agent's
// own limits, or nil.
func replyPause(a agent.Agent, out agent.Outcome, took time.Duration) *store.Pause {
	if !out.HitLimit || out.Limit == "" {
		return nil
	}
	p := &store.Pause{By: out.Limit, Agent: a.Handle, Cost: out.Usage.Cost}
	switch out.Limit {
	case agent.LimitSteps:
		p.Spent, p.Cap = float64(out.Steps), float64(stepsOf(a))
	case agent.LimitCost:
		p.Spent, p.Cap, p.Cost = out.Usage.Cost, a.MaxCostUSD, 0
	case agent.LimitTime:
		p.Spent, p.Cap = took.Minutes(), a.MaxMinutes
	case agent.LimitRepeat:
		n := a.RepeatLimit
		if n == 0 {
			n = agent.DefaultRepeatLimit
		}
		p.Cap = float64(n + 2) // it stops two calls after the note (see repeatStopAfter)
	}
	return p
}

func stepsOf(a agent.Agent) int {
	if a.MaxSteps <= 0 {
		return agent.DefaultMaxSteps
	}
	return a.MaxSteps
}

// noticePause posts Gotong's notice that a limit kept the work from going
// on. text is the plain words (for Telegram and older apps); pause is what
// the app shows.
func (s *Service) noticePause(ch Channel, threadRootID, text string, pause store.Pause) {
	m := Message{
		ID: s.newID("msg"), ChannelID: ch.ID, ThreadRootID: threadRootID,
		AuthorType: "system", Author: "gotong", Text: text, Status: "done", CreatedAt: time.Now(),
		Pause: &pause,
	}
	if err := s.st.AddMessage(context.Background(), m); err != nil {
		m.Text += " (not saved: " + err.Error() + ")"
	}
	s.emit.Emit(EvNotice, m)
}
