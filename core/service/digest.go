package service

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/store"
)

// Digest describes what happened in the last hours, for the
// recent_activity tool (and the morning digest built on it): the replies
// agents finished, what failed or stopped, what waits for the user, and
// the cost. It is plain text for a model to summarize. viewer is the agent
// that reads it: other agents' DMs show only that something happened there,
// not what was said.
func (s *Service) Digest(now time.Time, hours int, viewer string) (string, error) {
	if hours <= 0 {
		hours = 24
	}
	hours = min(hours, 7*24)
	ctx := context.Background()
	since := now.Add(-time.Duration(hours) * time.Hour)

	names := map[string]string{}
	private := map[string]bool{}
	if chs, err := s.st.ListChannels(ctx); err == nil {
		for _, c := range chs {
			names[c.ID] = "#" + c.Name
			if c.Kind == store.KindDM {
				names[c.ID] = "DM with @" + c.DMAgent
				private[c.ID] = CanAgentSee(c, viewer) != nil
			}
		}
	}
	where := func(id string) string {
		if n := names[id]; n != "" {
			return n
		}
		return "a deleted channel"
	}
	first := func(id string) string {
		m, err := s.st.GetMessage(ctx, id)
		if err != nil {
			return ""
		}
		line := strings.TrimSpace(strings.SplitN(strings.TrimSpace(m.Text), "\n", 2)[0])
		return short(line, 140)
	}

	var runs []store.Run
	for _, a := range s.Agents() {
		rs, err := s.st.ListRuns(ctx, a.Handle, since, 200)
		if err != nil {
			return "", err
		}
		runs = append(runs, rs...)
	}
	sort.Slice(runs, func(i, j int) bool { return runs[i].StartedAt.Before(runs[j].StartedAt) })

	var b strings.Builder
	fmt.Fprintf(&b, "Activity from %s to %s (%d hours).\n", since.Format("Mon 2 Jan 15:04"), now.Format("Mon 2 Jan 15:04"), hours)

	var cost float64
	var done, failed, stopped []string
	for _, r := range runs {
		cost += r.CostUSD
		at := r.StartedAt.Format("Mon 15:04")
		switch {
		case r.Status == "failed":
			failed = append(failed, fmt.Sprintf("@%s in %s at %s: %s", r.Agent, where(r.ChannelID), at, short(r.Error, 200)))
		case r.Limit != "":
			stopped = append(stopped, fmt.Sprintf("@%s in %s at %s stopped at its %s limit", r.Agent, where(r.ChannelID), at, r.Limit))
		case r.Status == "done":
			line := fmt.Sprintf("@%s in %s at %s", r.Agent, where(r.ChannelID), at)
			if t := first(r.MessageID); t != "" && !private[r.ChannelID] {
				line += ": " + t
			}
			done = append(done, line)
		}
	}
	section := func(title string, lines []string, max int) {
		fmt.Fprintf(&b, "\n%s: %d\n", title, len(lines))
		if len(lines) > max {
			lines = lines[len(lines)-max:]
			fmt.Fprintf(&b, "(the newest %d)\n", max)
		}
		for _, l := range lines {
			b.WriteString("- " + l + "\n")
		}
	}
	section("Replies the agents finished", done, 25)
	section("Failed replies", failed, 10)
	section("Replies that stopped at a limit", stopped, 10)

	if asks, err := s.st.ListAsks(ctx); err == nil {
		var lines []string
		for _, a := range asks {
			line := fmt.Sprintf("@%s in %s since %s", a.Agent, where(a.ChannelID), a.CreatedAt.Format("Mon 15:04"))
			if !private[a.ChannelID] {
				line += ": " + short(a.Text, 140)
			}
			lines = append(lines, line)
		}
		section("Questions waiting for the user (Needs you)", lines, 10)
	}
	if tasks, err := s.st.ListTasks(ctx); err == nil {
		var lines []string
		for _, t := range tasks {
			if t.Status == store.TaskOpen {
				lines = append(lines, fmt.Sprintf("%s (project %s, branch %s)", t.Title, t.Project, t.Branch))
			}
		}
		section("Open coding tasks", lines, 10)
	}
	fmt.Fprintf(&b, "\nCost of agent replies: $%.4f in %d replies.\n", cost, len(runs))
	return b.String(), nil
}

// short cuts s to n bytes at a character boundary, with "…".
func short(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= n {
		return s
	}
	for n > 0 && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n] + "…"
}
