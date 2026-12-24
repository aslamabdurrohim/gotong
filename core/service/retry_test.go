package service

import (
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
)

func TestRetry_AnotherModelOnce(t *testing.T) {
	l := &funcLLM{fn: func(req llm.Request) *llm.Result {
		// Say which model answered and whether it saw an earlier answer.
		saw := false
		for _, m := range req.Messages {
			if m.Role == llm.RoleAssistant && strings.Contains(m.Content, "answer from") {
				saw = true
			}
		}
		out := "answer from " + req.Model
		if saw {
			out += " (saw the old answer)"
		}
		if len(req.Models) > 0 {
			out += " with fallbacks"
		}
		return &llm.Result{Content: out}
	}}
	ev := newEvents()
	svc, err := New(&agent.Runner{LLM: l}, store.NewMem(), []agent.Agent{
		{Handle: "dev", Model: "cheap/model", Fallbacks: []string{"other/model"}},
	}, "dev", ev)
	if err != nil {
		t.Fatal(err)
	}
	svc.Send(MainChannelID, "", "@dev what is 2+2?")
	first := ev.waitIdle(t)[0].Message
	if first.Text != "answer from cheap/model with fallbacks" {
		t.Fatalf("first = %q", first.Text)
	}

	if err := svc.Retry(first.ID, "smart/model"); err != nil {
		t.Fatal(err)
	}
	second := ev.waitIdle(t)[0].Message
	if second.Text != "answer from smart/model" || second.Author != "dev" {
		t.Errorf("retry = %q by %s", second.Text, second.Author)
	}
	if !ev.has(EvNotice, "Trying again: @dev answers with smart/model") {
		t.Error("no note before the new answer")
	}
	// Only this time: the agent keeps its model.
	if a, _ := svc.Agent("dev"); a.Model != "cheap/model" || len(a.Fallbacks) != 1 {
		t.Errorf("agent changed: %+v", a)
	}

	// Errors: no model, not an agent's reply, unknown message.
	h, _ := svc.History(MainChannelID)
	var mine string
	for _, m := range h {
		if m.AuthorType == "user" {
			mine = m.ID
		}
	}
	for _, c := range []struct{ id, model, want string }{
		{first.ID, " ", "pick a model"},
		{mine, "smart/model", "only an agent's reply"},
		{"msg_none", "smart/model", "msg_none"},
	} {
		if err := svc.Retry(c.id, c.model); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v", c, err)
		}
	}
}
