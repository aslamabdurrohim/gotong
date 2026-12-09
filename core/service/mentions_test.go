package service

import (
	"context"
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
)

func TestWithoutCode(t *testing.T) {
	for _, in := range []string{
		"ask `@pong` later",
		"x ```\n@pong\n``` y @ping",
		"open ```fence @pong",
		"two `a` and `@pong` then @ping",
	} {
		got := withoutCode(in)
		if strings.Contains(got, "@pong") || len(got) != len(in) {
			t.Errorf("%q: got %q", in, got)
		}
		if strings.Contains(in, "@ping") && !strings.HasSuffix(got, "@ping") {
			t.Errorf("%q: lost the real mention: %q", in, got)
		}
	}
	if withoutCode("no code @pong") != "no code @pong" {
		t.Error("text without code changed")
	}
}

// An agent that writes "`@pong`" as an example (in backticks) doesn't start
// @pong; a real mention outside code still does.
func TestChain_MentionsInCodeDontHandOff(t *testing.T) {
	l := &funcLLM{fn: func(req llm.Request) *llm.Result {
		if req.Model == "P" {
			return &llm.Result{Content: "Write handles like `@pong` in docs.\n```\n@pong please\n```\nDone."}
		}
		return &llm.Result{Content: "pong here"}
	}}
	svc, ev := newPingPong(t, l, Limits{MaxHops: 3, CostCapUSD: 10})
	svc.Send(MainChannelID, "", "@ping go")
	if ends := ev.waitIdle(t); len(ends) != 1 {
		t.Fatalf("runs = %d, want 1 (only @ping)", len(ends))
	}
	// Your own message: a mention in code is not a call either.
	res, _ := svc.Send(MainChannelID, "", "how do I write `@pong` in docs?")
	if len(res.Agents) != 1 || res.Agents[0] != "ping" {
		t.Errorf("routed to %v, want the default agent only", res.Agents)
	}
	ev.waitIdle(t)
	if mentionsYou("Write `@you` when you need the user.") {
		t.Error("@you in backticks counted as an ask")
	}
}

// Stopping one agent in a chain says which queued agents did not run.
func TestChain_StopSaysWhoWasSkipped(t *testing.T) {
	ev := newEvents()
	started := make(chan string, 4)
	l := &ctxLLM{started: started}
	svc, err := New(&agent.Runner{LLM: l}, store.NewMem(),
		[]agent.Agent{{Handle: "ping", Model: "P"}, {Handle: "pong", Model: "Q"}, {Handle: "qa", Model: "R"}}, "ping", ev)
	if err != nil {
		t.Fatal(err)
	}
	ev.on = func(name string, data any) {
		if r, ok := data.(RunStart); ok && r.Agent == "pong" {
			go svc.Cancel(r.RunID)
		}
	}
	svc.Send(MainChannelID, "", "@ping go")
	ev.waitIdle(t)
	if !ev.has(EvNotice, "@pong was stopped, so @qa did not run") {
		t.Errorf("no notice about @qa; events: %v", ev.all)
	}
}

// ctxLLM: ping hands to pong and qa; pong waits until it is cancelled.
type ctxLLM struct{ started chan string }

func (c *ctxLLM) StreamChat(ctx context.Context, req llm.Request, _ func(llm.Delta)) (*llm.Result, error) {
	switch req.Model {
	case "P":
		return &llm.Result{Content: "@pong then @qa"}, nil
	case "Q":
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return &llm.Result{Content: strings.ToUpper("qa ran")}, nil
}
