package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/store"
)

func TestDigest(t *testing.T) {
	st := store.NewMem()
	svc, err := New(&agent.Runner{}, st, []agent.Agent{{Handle: "dev", Model: "m"}, {Handle: "pm", Model: "m"}}, "dev", newEvents())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Date(2026, 12, 25, 7, 0, 0, 0, time.Local)
	st.AddMessage(ctx, store.Message{ID: "msg_r1", ChannelID: MainChannelID, AuthorType: "agent", Author: "dev",
		Text: "Fixed the login bug.\nDetails follow…", Status: "done", CreatedAt: now.Add(-3 * time.Hour)})
	for _, r := range []store.Run{
		{ID: "run_1", Agent: "dev", ChannelID: MainChannelID, Status: "done", CostUSD: 0.01, MessageID: "msg_r1", StartedAt: now.Add(-3 * time.Hour)},
		{ID: "run_2", Agent: "pm", ChannelID: MainChannelID, Status: "failed", Error: "no endpoints found", CostUSD: 0.002, StartedAt: now.Add(-2 * time.Hour)},
		{ID: "run_3", Agent: "dev", ChannelID: MainChannelID, Status: "done", Limit: "steps", StartedAt: now.Add(-1 * time.Hour)},
		{ID: "run_old", Agent: "dev", ChannelID: MainChannelID, Status: "done", CostUSD: 5, StartedAt: now.Add(-30 * time.Hour)},
	} {
		st.AddRun(ctx, r)
	}
	st.AddAsk(ctx, store.Ask{ID: "msg_ask", ChannelID: MainChannelID, Agent: "pm", Text: "@you blue or green?", CreatedAt: now.Add(-time.Hour)})

	// A reply in @pm's DM: @dev sees that it happened, not what it said.
	st.AddMessage(ctx, store.Message{ID: "msg_secret", ChannelID: dmID("pm"), AuthorType: "agent", Author: "pm",
		Text: "your secret plan", Status: "done", CreatedAt: now.Add(-time.Hour)})
	st.AddRun(ctx, store.Run{ID: "run_dm", Agent: "pm", ChannelID: dmID("pm"), Status: "done", MessageID: "msg_secret", StartedAt: now.Add(-time.Hour)})

	out, err := svc.Digest(now, 24, "dev")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Replies the agents finished: 2", "@dev in #main at Fri 04:00: Fixed the login bug.",
		"Failed replies: 1", "no endpoints found",
		"stopped at a limit: 1", "steps limit",
		"Needs you", "@you blue or green?",
		"$0.0120 in 4 replies", "@pm in DM with @pm at Fri 06:00",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("digest misses %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Details follow") {
		t.Error("more than the first line")
	}
	if strings.Contains(out, "secret plan") {
		t.Error("another agent's DM was shown")
	}
	if own, _ := svc.Digest(now, 24, "pm"); !strings.Contains(own, "your secret plan") {
		t.Error("an agent's own DM is hidden from it")
	}
}
