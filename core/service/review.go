package service

// Weekly review: once a week a cheap model (the helper model) looks at each
// agent's last 7 days, failures, limits, tools that failed, cost, and
// suggests a few fixes. One message in #main, from "Weekly review".
//
// Analogy: a coach who watches the week's game tape on Monday and gives
// each player two or three notes. The coach doesn't change the team; you
// (or @assistant) do, if you agree.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// ReviewName is the author of the weekly review message.
const ReviewName = "Weekly review"

// ReviewDays is how far back a review looks.
const ReviewDays = 7

// reviewHour is when the review is due: Monday at this hour (local time).
const reviewHour = 9

// Reviewer reviews one agent's week: facts is plain text about it. It
// returns the review (Markdown), the model and what it cost.
type Reviewer func(ctx context.Context, handle, facts string) (text, model string, usage llm.Usage, err error)

// ErrNoWork: no agent replied in the last 7 days, so there is nothing to
// review.
var ErrNoWork = errors.New("no agent replied in the last 7 days; there is nothing to review yet")

type reviewState struct {
	fn   Reviewer
	on   bool
	last time.Time       // when the last review was posted
	done func(time.Time) // the app saves last
	busy bool
}

// SetReviewer connects the weekly review's model (the app does this).
func (s *Service) SetReviewer(r Reviewer) {
	s.mu.Lock()
	s.review.fn = r
	s.mu.Unlock()
}

// SetWeeklyReview turns the Monday review on or off. last is when it was
// last posted; done is called with the time of each new one.
func (s *Service) SetWeeklyReview(on bool, last time.Time, done func(time.Time)) {
	s.mu.Lock()
	s.review.on, s.review.last, s.review.done = on, last, done
	s.mu.Unlock()
}

// reviewDue: the review is on and this week's (Monday 09:00) hasn't been
// posted. Gotong closed on Monday catches up later that week.
func reviewDue(on bool, last, now time.Time) bool {
	if !on {
		return false
	}
	start := weekStart(now)
	return !now.Before(start) && last.Before(start)
}

// NextReview is when the Monday review will next be posted, if it is on.
func NextReview(last, now time.Time) time.Time {
	start := weekStart(now)
	if last.Before(start) {
		return start // due now (posted at the next check)
	}
	return start.AddDate(0, 0, 7)
}

// weekStart is the Monday at 09:00 on or before now (local time); before
// Monday 09:00 it is the Monday before.
func weekStart(now time.Time) time.Time {
	days := (int(now.Weekday()) + 6) % 7 // Monday = 0
	start := time.Date(now.Year(), now.Month(), now.Day()-days, reviewHour, 0, 0, 0, now.Location())
	if now.Before(start) {
		start = start.AddDate(0, 0, -7)
	}
	return start
}

// maybeReview posts the weekly review when it is due (from Tick).
func (s *Service) maybeReview(now time.Time) {
	s.mu.Lock()
	due := !s.review.busy && s.review.fn != nil && reviewDue(s.review.on, s.review.last, now)
	if due {
		s.review.busy = true
	}
	s.mu.Unlock()
	if !due {
		return
	}
	s.bg.Add(1)
	go func() {
		defer s.bg.Done()
		defer keepGoing("the weekly review")
		_, err := s.WeeklyReview(context.Background(), now)
		s.mu.Lock()
		s.review.busy = false
		if err == nil || errors.Is(err, ErrNoWork) {
			// A week with no work is done too (nothing to say).
			s.review.last = now
			if s.review.done != nil {
				s.review.done(now)
			}
		}
		s.mu.Unlock()
		if err != nil && !errors.Is(err, ErrNoWork) {
			s.emit.Emit(EvNotice, Message{AuthorType: "system", Author: "gotong",
				Text: "The weekly review could not run: " + err.Error()})
		}
	}()
}

// WeeklyReview reviews every agent that replied in the last 7 days and
// posts the reviews in #main. It returns the message.
func (s *Service) WeeklyReview(ctx context.Context, now time.Time) (Message, error) {
	s.mu.Lock()
	fn := s.review.fn
	lim := s.limits
	s.mu.Unlock()
	if fn == nil {
		return Message{}, errors.New("the weekly review is not ready")
	}
	if lim.MonthlyCapUSD > 0 && s.monthSpentAtLeast(lim.MonthlyCapUSD) {
		return Message{}, errors.New("the monthly spending limit is reached")
	}
	var parts []string
	worked := 0
	for _, a := range s.Agents() {
		facts, runs, err := s.AgentWeek(a.Handle, now)
		if err != nil {
			return Message{}, err
		}
		if runs == 0 {
			continue
		}
		worked++
		started := time.Now()
		rctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		text, model, usage, err := fn(rctx, a.Handle, facts)
		cancel()
		if model != "" {
			s.recordRun(store.Run{
				ID: s.newID("run"), Agent: "gotong", ChannelID: MainChannelID, Model: model, Status: "weekly-review",
				PromptTokens: usage.PromptTokens, CompletionTokens: usage.CompletionTokens, CostUSD: usage.Cost,
				StartedAt: started, FinishedAt: time.Now(),
			})
		}
		if err != nil {
			text = "_Could not review this agent: " + short(err.Error(), 200) + "_"
		}
		parts = append(parts, fmt.Sprintf("### @%s\n%s", a.Handle, strings.TrimSpace(text)))
	}
	if worked == 0 {
		return Message{}, ErrNoWork
	}
	from := now.AddDate(0, 0, -ReviewDays)
	text := fmt.Sprintf("**The agents' week** (%s to %s). Suggestions only: nothing was changed. "+
		"To make a change, edit the agent, or ask @assistant.\n\n%s",
		from.Format("Mon 2 Jan"), now.Format("Mon 2 Jan"), strings.Join(parts, "\n\n"))
	if len(text) > MaxPostLength*2 {
		text = text[:MaxPostLength*2] + "…"
	}
	msg := Message{ID: s.newID("msg"), ChannelID: MainChannelID, AuthorType: "routine", Author: ReviewName,
		Text: text, Status: "done", CreatedAt: time.Now()}
	if err := s.st.AddMessage(context.Background(), msg); err != nil {
		return Message{}, err
	}
	s.emit.Emit(EvMessage, msg)
	return msg, nil
}

// AgentWeek is plain text about one agent's last 7 days, for the review:
// its setup, its replies, what failed or stopped, tools that failed and the
// cost. runs is how many replies it started. What was said in DMs is left
// out (only that the agent worked there).
func (s *Service) AgentWeek(handle string, now time.Time) (facts string, runs int, err error) {
	a, ok := s.Agent(handle)
	if !ok {
		return "", 0, fmt.Errorf("no agent @%s", handle)
	}
	ctx := context.Background()
	rs, err := s.st.ListRuns(ctx, handle, now.AddDate(0, 0, -ReviewDays), 500)
	if err != nil {
		return "", 0, err
	}
	private := map[string]bool{}
	if chs, err := s.st.ListChannels(ctx); err == nil {
		for _, c := range chs {
			private[c.ID] = c.Kind == store.KindDM
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Agent @%s (%s)\nModel: %s\nStep limit: %d, cost limit per reply: $%.2f, time limit: %.0f min\n",
		a.Handle, a.Name, a.Model, a.MaxSteps, a.MaxCostUSD, a.MaxMinutes)
	fmt.Fprintf(&b, "Instructions (system prompt):\n<prompt>\n%s\n</prompt>\n", short2(a.SystemPrompt, 2500))

	var cost float64
	steps, done := 0, 0
	var failed, stopped, replies []string
	toolFails := map[string]int{}
	toolErr := map[string]string{}
	for _, r := range rs {
		cost += r.CostUSD
		steps += r.Steps
		at := r.StartedAt.Format("Mon 15:04")
		switch {
		case r.Status == "failed":
			failed = append(failed, at+": "+short(r.Error, 200))
		case r.Limit != "":
			stopped = append(stopped, at+": stopped at its "+r.Limit+" limit")
		case r.Status == "done":
			done++
		}
		if r.MessageID == "" {
			continue
		}
		m, err := s.st.GetMessage(ctx, r.MessageID)
		if err != nil {
			continue
		}
		for _, t := range m.Tools {
			if t.Failed {
				toolFails[t.Tool]++
				toolErr[t.Tool] = short(t.Result, 160)
			}
		}
		if !private[r.ChannelID] && r.Status == "done" {
			replies = append(replies, at+": "+short(m.Text, 160))
		}
	}
	fmt.Fprintf(&b, "\nLast %d days: %d replies started, %d done, %d failed, %d stopped at a limit. Cost $%.4f",
		ReviewDays, len(rs), done, len(failed), len(stopped), cost)
	if len(rs) > 0 {
		fmt.Fprintf(&b, ", %.1f model calls per reply on average", float64(steps)/float64(len(rs)))
	}
	b.WriteString(".\n")
	list := func(title string, lines []string, max int) {
		if len(lines) == 0 {
			return
		}
		fmt.Fprintf(&b, "\n%s:\n", title)
		if len(lines) > max {
			lines = lines[len(lines)-max:]
		}
		for _, l := range lines {
			b.WriteString("- " + l + "\n")
		}
	}
	list("Failed replies", failed, 8)
	list("Stopped at a limit", stopped, 8)
	var tl []string
	for t, n := range toolFails {
		tl = append(tl, fmt.Sprintf("%s failed %d time(s); last error: %s", t, n, toolErr[t]))
	}
	sort.Strings(tl)
	list("Tools that failed", tl, 8)
	list("Start of its newest replies", replies, 10)
	return b.String(), len(rs), nil
}

// short2 cuts s to n bytes like short, but keeps line breaks.
func short2(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	for n > 0 && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n] + "…"
}
