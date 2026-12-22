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
	handle string
	hop    int
}

// runChain runs the agents you mentioned, then any agents *they* mention
// in their replies ("@writer please polish this"), one after another.
// Like a relay race with a referee: the baton may be passed at most
// MaxHops times, and the race stops once it has cost CostCapUSD.
func (s *Service) runChain(ch Channel, threadRootID string, first []string) {
	s.mu.Lock()
	lim := s.limits
	s.mu.Unlock()

	queue := make([]chainJob, 0, len(first))
	queued := map[string]bool{}
	for _, h := range first {
		queue = append(queue, chainJob{handle: h})
		queued[h] = true
	}
	var spent float64
	for len(queue) > 0 {
		j := queue[0]
		queue = queue[1:]
		delete(queued, j.handle)

		if lim.MonthlyCapUSD > 0 {
			if month, err := s.MonthSpent(); err == nil && month >= lim.MonthlyCapUSD {
				s.notice(ch, threadRootID, fmt.Sprintf(
					"Stopped before @%s answered: this month's agent replies already cost $%.2f (monthly limit $%.2f, set in Settings → Agent teams).",
					j.handle, month, lim.MonthlyCapUSD))
				return
			}
		}
		s.mu.Lock()
		halted := s.halted
		s.mu.Unlock()
		if halted {
			s.notice(ch, threadRootID, fmt.Sprintf("Stopped before @%s answered: the server was stopped.", j.handle))
			return
		}
		if lim.CostCapUSD > 0 && spent >= lim.CostCapUSD {
			s.notice(ch, threadRootID, fmt.Sprintf(
				"Stopped before @%s answered: replies to this message already cost $%.4f (limit $%.2f, set in Settings → Agent teams).",
				j.handle, spent, lim.CostCapUSD))
			return
		}
		end := s.runAgent(ch, threadRootID, j.handle, j.hop)
		spent += end.Usage.Cost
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

		for _, h := range s.mentionedAgents(end.Message.Text) {
			if h == j.handle || queued[h] {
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
				s.notice(ch, threadRootID, fmt.Sprintf(
					"@%s asked @%s, but agents can only pass work to each other %d time(s) per message. Mention @%s yourself to continue (or raise the limit in Settings → Agent teams).",
					j.handle, h, lim.MaxHops, h))
				break
			}
			queue = append(queue, chainJob{handle: h, hop: j.hop + 1})
			queued[h] = true
		}
	}
}

// mentionedAgents returns known agent handles mentioned in text, in order.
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

// MonthSpent is what agent runs cost this calendar month (local time).
func (s *Service) MonthSpent() (float64, error) {
	now := s.clock()
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	rows, err := s.st.UsageSince(context.Background(), start)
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
