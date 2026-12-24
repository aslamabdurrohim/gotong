package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

func TestChannelTools(t *testing.T) {
	var posted []service.Message
	st := store.NewMem()
	svc, err := service.New(&agent.Runner{}, st, []agent.Agent{
		{Handle: "assistant", Model: "m"}, {Handle: "writer", Model: "m"},
	}, "assistant", service.EmitterFunc(func(ev string, data any) {
		if m, ok := data.(service.Message); ok && ev == service.EvMessage && m.AuthorType == "agent" {
			posted = append(posted, m)
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
	ideas, _ := svc.CreateChannel("ideas", "")
	// Straight into the store, so no agent starts.
	add := func(id, ch, text string) {
		st.AddMessage(context.Background(), store.Message{ID: id, ChannelID: ch, AuthorType: "user", Author: "you",
			Text: text, Status: "done", CreatedAt: time.Now()})
	}
	add("msg_logo", ideas.ID, "the blue logo is the winner")
	add("msg_lunch", service.MainChannelID, "lunch at noon")
	var dm service.Channel
	chs, _ := svc.Channels()
	for _, c := range chs {
		if c.Kind == store.KindDM && c.DMAgent == "writer" {
			dm = c
		}
	}
	if dm.ID == "" {
		t.Fatal("no DM for @writer")
	}
	add("msg_private", dm.ID, "my private plan with the blue paint")

	a := &App{}
	h := tools.NewFuncHost()
	a.addChannelTools(h, func() *service.Service { return svc })
	ctx := agent.WithAgent(context.Background(), "assistant")
	call := func(name string, args any) (string, bool) {
		t.Helper()
		b, _ := json.Marshal(args)
		r, err := h.Call(ctx, name, b)
		if err != nil {
			t.Fatal(err)
		}
		return r.Text, r.IsError
	}

	out, _ := call("list_channels", map[string]any{})
	if !strings.Contains(out, "#ideas") || !strings.Contains(out, "#main") || strings.Contains(out, dm.ID) {
		t.Errorf("list = %s", out)
	}
	out, bad := call("read_channel", map[string]any{"channel": "#ideas"})
	if bad || !strings.Contains(out, "the blue logo is the winner") {
		t.Errorf("read = %v %s", bad, out)
	}
	// Another agent's DM is private: not read, not found, not posted to.
	if out, bad := call("read_channel", map[string]any{"channel": dm.ID}); !bad || !strings.Contains(out, "private chat with @writer") {
		t.Errorf("read DM = %v %s", bad, out)
	}
	out, _ = call("search_messages", map[string]any{"query": "blue"})
	if !strings.Contains(out, "#ideas: ") || strings.Contains(out, "private plan") {
		t.Errorf("search = %s", out)
	}
	if out, bad := call("post_to_channel", map[string]any{"channel": dm.ID, "text": "hi"}); !bad || !strings.Contains(out, "private") {
		t.Errorf("post to DM = %v %s", bad, out)
	}

	// Post: as the agent, and an @mention starts nobody.
	out, bad = call("post_to_channel", map[string]any{"channel": "ideas", "text": "Summary: blue wins. @writer FYI"})
	if bad || !strings.Contains(out, "Posted in #ideas") {
		t.Fatalf("post = %v %s", bad, out)
	}
	if len(posted) != 1 || posted[0].Author != "assistant" || posted[0].ChannelID != ideas.ID {
		t.Fatalf("posted = %+v", posted)
	}
	if out, bad := call("post_to_channel", map[string]any{"channel": "nope", "text": "x"}); !bad || !strings.Contains(out, "list_channels") {
		t.Errorf("unknown channel = %v %s", bad, out)
	}

	if out, bad := call("recent_activity", map[string]any{"hours": 2}); bad || !strings.Contains(out, "(2 hours)") {
		t.Errorf("recent_activity = %v %s", bad, out)
	}

	// Outside an agent run they do nothing.
	if r, _ := h.Call(context.Background(), "list_channels", json.RawMessage(`{}`)); !r.IsError {
		t.Error("worked without an agent")
	}
	if agent.DefaultPolicy("builtin__post_to_channel") != agent.PolicyAsk || agent.DefaultPolicy("builtin__read_channel") != agent.PolicyAuto {
		t.Error("post asks first; reading doesn't")
	}
}
