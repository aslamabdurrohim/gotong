package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
)

func TestCatchUp(t *testing.T) {
	st := store.NewMem()
	svc, err := New(&agent.Runner{}, st, []agent.Agent{{Handle: "writer", Model: "W"}}, "writer", newEvents())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := svc.CatchUp(ctx); err == nil {
		t.Error("ran with no helper")
	}
	var got string
	svc.SetHelper(func(_ context.Context, system, user string) (string, string, llm.Usage, error) {
		got = user
		return " - #main: the post is done. ", "cheap/m", llm.Usage{Cost: 0.0003}, nil
	})
	for _, c := range []string{MainChannelID, dmID("writer")} {
		st.MarkRead(ctx, c, time.Now())
	}
	if _, err := svc.CatchUp(ctx); !errors.Is(err, ErrNothingNew) {
		t.Errorf("all read: %v", err)
	}
	now := time.Now().Add(time.Second)
	st.AddMessage(ctx, store.Message{ID: "m1", ChannelID: MainChannelID, AuthorType: "agent", Author: "writer", Text: "The blog post is done.", Status: "done", CreatedAt: now})
	st.AddMessage(ctx, store.Message{ID: "m2", ChannelID: dmID("writer"), AuthorType: "agent", Author: "writer", ThreadRootID: "x", Text: "@you which title?", Status: "done", CreatedAt: now.Add(time.Second)})
	st.AddMessage(ctx, store.Message{ID: "u1", ChannelID: MainChannelID, AuthorType: "user", Author: "you", Text: "MINE", Status: "done", CreatedAt: now})

	c, err := svc.CatchUp(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if c.Summary != "- #main: the post is done." || c.Model != "cheap/m" || len(c.Channels) != 2 {
		t.Fatalf("catch-up = %+v", c)
	}
	for _, want := range []string{"## #main (1 unread)", "The blog post is done.", "## @writer (your DM) (1 unread)", "in a thread", "which title?"} {
		if !strings.Contains(got, want) {
			t.Errorf("prompt lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "MINE") {
		t.Error("the user's own message was in it")
	}
	names := c.Channels[0].Name + " " + c.Channels[1].Name
	if !strings.Contains(names, "#main") || !strings.Contains(names, "@writer") || strings.Contains(names, "your DM") {
		t.Errorf("channels = %+v", c.Channels)
	}
	// Nothing is marked read, and the cost is a run.
	if n, _ := st.UnreadCounts(ctx); n[MainChannelID] != 1 {
		t.Errorf("unread after = %v", n)
	}
	if rs, _ := st.ListRuns(ctx, "gotong", now.Add(-time.Hour), 5); len(rs) != 1 || rs[0].Status != "catch-up" {
		t.Errorf("runs = %+v", rs)
	}
}
