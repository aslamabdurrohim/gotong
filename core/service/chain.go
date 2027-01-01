package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/store"
)

// EvNotice is emitted when Gotong itself adds a note to a chat (for
// example "stopped: hop limit reached"). Its payload is a Message with
// AuthorType "system"; it is also saved like any message.
const EvNotice = "chat:notice"

type chainJob struct {
	handle   string
	hop      int
	research bool
	goal     *goalState // a round of a goal: after it, goalAfter decides what is next
}

// runChain runs the agents you mentioned, then any agents *they* mention
// in their replies ("@writer please polish this"), one after another.
// Like a relay race with a referee: the baton may be passed at most
// MaxHops times, and the race stops once it has cost CostCapUSD.
func (s *Service) runChain(ch Channel, threadRootID string, first []string) {
	s.runChainWith(ch, threadRootID, first, sendOpts{})
}

// runChainWith is runChain; with research the first agent answers with
// deep research, with a goal it works on the goal in rounds (the others
// as usual).
func (s *Service) runChainWith(ch Channel, threadRootID string, first []string, opts sendOpts) {
	s.mu.Lock()
	lim := s.limits
	s.mu.Unlock()

	queue := make([]chainJob, 0, len(first))
	queued := map[string]bool{}
	for i, h := range first {
		j := chainJob{handle: h}
		if i == 0 {
			j.research, j.goal = opts.research, opts.goal
		}
		queue = append(queue, j)
		queued[h] = true
	}
	var spent float64
	for len(queue) > 0 {
		j := queue[0]
		queue = queue[1:]
		delete(queued, j.handle)

		if lim.MonthlyCapUSD > 0 {
			if month, err := s.MonthSpent(); err == nil && month >= lim.MonthlyCapUSD {
				s.noticePause(ch, threadRootID, fmt.Sprintf(
					"Stopped before @%s answered: this month's agent replies already cost $%.2f (monthly limit $%.2f, set in Settings → Usage).",
					j.handle, month, lim.MonthlyCapUSD),
					store.Pause{By: store.PauseMonthly, Spent: month, Cap: lim.MonthlyCapUSD, Agent: j.handle})
				return
			}
		}
		if p, over := s.providerOver(j.handle); over {
			s.noticePause(ch, threadRootID, fmt.Sprintf(
				"Stopped before @%s answered: %s already spent $%.2f this month (its own limit $%.2f, set in Settings → Models → Providers).",
				j.handle, p.Provider, p.Spent, p.Cap), p)
			return
		}
		s.mu.Lock()
		halted := s.halted
		s.mu.Unlock()
		if halted {
			s.notice(ch, threadRootID, fmt.Sprintf("Stopped before @%s answered: the server was stopped.", j.handle))
			return
		}
		// A goal has its own budget, which the user set for it.
		if j.goal == nil && lim.CostCapUSD > 0 && spent >= lim.CostCapUSD {
			s.noticePause(ch, threadRootID, fmt.Sprintf(
				"Stopped before @%s answered: replies to this message already cost $%.4f (limit $%.2f, set in Settings → Usage).",
				j.handle, spent, lim.CostCapUSD),
				store.Pause{By: store.PauseChainCost, Spent: spent, Cap: lim.CostCapUSD, Agent: j.handle})
			return
		}
		end := s.runAgentWith(ch, threadRootID, j.handle, j.hop, runOpts{research: j.research, goal: j.goal})
		spent += end.Usage.Cost
		if j.goal != nil {
			// While a goal runs, only its agent works: its next round
			// comes first, and mentions in its replies start no one.
			if next := s.goalAfter(ch, threadRootID, j, end); next != nil {
				queue = append([]chainJob{*next}, queue...)
			} else if end.unread && !queued[j.handle] {
				queue = append([]chainJob{{handle: j.handle, hop: j.hop}}, queue...)
				queued[j.handle] = true
			}
			continue
		}
		if end.unread {
			// You wrote to this agent while it worked, but it finished
			// before reading it: it answers next (even after a cancel,
			// since you wrote after that run started).
			if end.Status == "cancelled" {
				queue, queued = nil, map[string]bool{}
			}
			if !queued[j.handle] {
				queue = append([]chainJob{{handle: j.handle, hop: j.hop}}, queue...)
				queued[j.handle] = true
			}
			if end.Status == "cancelled" {
				continue
			}
		}
		if end.Status == "cancelled" {
			if len(queue) > 0 {
				var next []string
				for _, q := range queue {
					next = append(next, "@"+q.handle)
				}
				s.notice(ch, threadRootID, fmt.Sprintf(
					"@%s was stopped, so %s did not run. Mention them yourself to continue.",
					j.handle, strings.Join(next, ", ")))
			}
			return
		}
		if end.Status != "done" || end.Message == nil || ch.Kind == store.KindDM {
			continue // in a DM, mentions are links, not hand-offs
		}

		mentioned := s.mentionedAgents(end.Message.Text)
		if len(mentioned) == 0 {
			queue = s.handOff(ch, threadRootID, j, end, lim, queue, queued)
		}
		var outsiders []string
		for _, h := range mentioned {
			if h == j.handle || queued[h] {
				continue
			}
			if !s.memberNow(ch, h) {
				outsiders = append(outsiders, h) // you decide: Add to channel
				continue
			}
			if contains(end.built, h) {
				// "You can try @design now" must not start @design
				// without a task.
				s.notice(ch, threadRootID, fmt.Sprintf(
					"@%s was not started: @%s just created or changed it. Mention @%s yourself with a task to try it.",
					h, j.handle, h))
				continue
			}
			if j.hop+1 > lim.MaxHops {
				s.noticePause(ch, threadRootID, fmt.Sprintf(
					"@%s asked @%s, but agents can only pass work to each other %d time(s) per message. Mention @%s yourself to continue (or raise the limit in Settings → Usage).",
					j.handle, h, lim.MaxHops, h),
					store.Pause{By: store.PauseHops, Spent: float64(j.hop + 1), Cap: float64(lim.MaxHops), Agent: h})
				break
			}
			queue = append(queue, chainJob{handle: h, hop: j.hop + 1})
			queued[h] = true
		}
		if len(outsiders) > 0 {
			s.noticeNotMember(ch, threadRootID, j.handle, outsiders)
		}
	}
}

// mentionedAgents returns known agent handles mentioned in text, in order.
// handOff queues the agent's hand-off agent (agent.HandOff) after a
// finished reply that mentions no agent and doesn't ask @you.
func (s *Service) handOff(ch Channel, threadRootID string, j chainJob, end RunEnd, lim Limits, queue []chainJob, queued map[string]bool) []chainJob {
	s.mu.Lock()
	from, ok := s.agents[j.handle]
	next := ""
	if ok {
		next = from.HandOff
	}
	_, nextOK := s.agents[next]
	s.mu.Unlock()
	switch {
	case next == "" || next == j.handle || queued[next]:
		return queue
	case strings.Contains(end.Message.Text, "@you"):
		return queue // it asked you: wait for your answer
	case !nextOK:
		s.notice(ch, threadRootID, fmt.Sprintf("@%s hands off to @%s, but there is no such agent any more. Change it in @%s's settings.", j.handle, next, j.handle))
		return queue
	case !s.memberNow(ch, next):
		s.noticeNotMember(ch, threadRootID, j.handle, []string{next})
		return queue
	case j.hop+1 > lim.MaxHops:
		s.noticePause(ch, threadRootID, fmt.Sprintf(
			"@%s hands off to @%s, but agents can only pass work to each other %d time(s) per message. Mention @%s yourself to continue (or raise the limit in Settings → Usage).",
			j.handle, next, lim.MaxHops, next),
			store.Pause{By: store.PauseHops, Spent: float64(j.hop + 1), Cap: float64(lim.MaxHops), Agent: next})
		return queue
	}
	s.notice(ch, threadRootID, fmt.Sprintf("@%s hands off to @%s.", j.handle, next))
	queued[next] = true
	return append(queue, chainJob{handle: next, hop: j.hop + 1})
}

func (s *Service) mentionedAgents(text string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mentionedLocked(text)
}

// mentionedLocked is mentionedAgents for callers holding s.mu.
func (s *Service) mentionedLocked(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range mentionRE.FindAllStringSubmatch(withoutCode(text), -1) {
		h := strings.ToLower(m[1])
		if _, ok := s.agents[h]; ok && !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	return out
}

// notice saves and emits a message from Gotong itself.
func (s *Service) notice(ch Channel, threadRootID, text string) {
	m := Message{
		ID: s.newID("msg"), ChannelID: ch.ID, ThreadRootID: threadRootID,
		AuthorType: "system", Author: "gotong", Text: text, Status: "done", CreatedAt: time.Now(),
	}
	if err := s.st.AddMessage(context.Background(), m); err != nil {
		m.Text += " (not saved: " + err.Error() + ")"
	}
	s.emit.Emit(EvNotice, m)
}

// MonthUsage is this calendar month's runs (local time), per agent and
// model.
func (s *Service) MonthUsage() ([]store.UsageRow, error) {
	now := s.clock()
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	return s.st.UsageSince(context.Background(), start)
}

// MonthSpent is what agent runs cost this calendar month (local time).
func (s *Service) MonthSpent() (float64, error) {
	rows, err := s.MonthUsage()
	if err != nil {
		return 0, err
	}
	var sum float64
	for _, r := range rows {
		sum += r.CostUSD
	}
	return sum, nil
}

// friendlyError adds a hint to model errors people often meet.
func friendlyError(e string) string {
	switch {
	case strings.Contains(e, "HTTP 429"):
		return e + ". The model is busy or rate-limited (free \":free\" models often are). " +
			"Try again in a minute, pick a paid model, or add a backup model in the agent editor."
	case strings.Contains(e, "HTTP 402"):
		return e + ". Your OpenRouter credit is used up; add credit on openrouter.ai."
	}
	return e
}

// ProviderLimit says how much the provider an agent's model is on spent
// this month and its own monthly limit (cap 0 = none).
type ProviderLimit func(handle string) (provider string, spent, cap float64)

// SetProviderLimit sets how providers' own monthly limits are read.
func (s *Service) SetProviderLimit(f ProviderLimit) {
	s.mu.Lock()
	s.providerLimit = f
	s.mu.Unlock()
}

// providerOver reports whether an agent's provider reached its own limit.
func (s *Service) providerOver(handle string) (store.Pause, bool) {
	s.mu.Lock()
	f := s.providerLimit
	s.mu.Unlock()
	if f == nil {
		return store.Pause{}, false
	}
	name, spent, cap := f(handle)
	if cap <= 0 || spent < cap {
		return store.Pause{}, false
	}
	return store.Pause{By: store.PauseProviderMonthly, Spent: spent, Cap: cap, Agent: handle, Provider: name}, true
}
