package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// gateTool is one tool, "wait", that blocks until release is closed.
type gateTool struct {
	started chan struct{}
	release chan struct{}
}

func (g *gateTool) List(context.Context) ([]tools.Tool, error) {
	return []tools.Tool{{Name: "wait", InputSchema: tools.EmptySchema, Source: "test"}}, nil
}

func (g *gateTool) Call(ctx context.Context, _ string, _ json.RawMessage) (tools.Result, error) {
	g.started <- struct{}{}
	select {
	case <-g.release:
	case <-ctx.Done():
	}
	return tools.Result{Text: "waited"}, nil
}

func lastUser(req llm.Request) string {
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i].Role == llm.RoleUser {
			return req.Messages[i].Content
		}
	}
	return ""
}

func TestSteer_RunningAgentReadsNewMessage(t *testing.T) {
	gate := &gateTool{started: make(chan struct{}, 1), release: make(chan struct{})}
	l := &funcLLM{fn: func(req llm.Request) *llm.Result {
		last := lastUser(req)
		switch {
		case strings.HasPrefix(last, agent.SteerPrefix):
			return &llm.Result{Content: "changed course: " + strings.TrimPrefix(last, agent.SteerPrefix)}
		case req.Messages[len(req.Messages)-1].Role == llm.RoleTool:
			return &llm.Result{Content: "done without the new message"}
		case req.Model == "D":
			return &llm.Result{ToolCalls: []llm.ToolCall{{ID: "c1", Type: "function", Function: llm.FunctionCall{Name: "wait", Arguments: "{}"}}}}
		}
		return &llm.Result{Content: "pong here"}
	}}
	ev := newEvents()
	svc, err := New(&agent.Runner{LLM: l, Tools: gate}, store.NewMem(), []agent.Agent{
		{Handle: "dev", Model: "D", UseTools: true, ToolPolicy: map[string]string{"wait": agent.PolicyAuto}},
		{Handle: "pong", Model: "P"},
	}, "dev", ev)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Send(MainChannelID, "", "@dev build it"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-gate.started:
	case <-time.After(5 * time.Second):
		t.Fatal("the tool did not start")
	}
	// No mention: goes to the running @dev.
	res, err := svc.Send(MainChannelID, "", "actually use sqlite")
	if err != nil || !res.Steered || len(res.Agents) != 1 || res.Agents[0] != "dev" {
		t.Fatalf("steer: %+v, %v", res, err)
	}
	res0 := res
	if !ev.hasEvent(EvSteer) {
		t.Error("no steer event")
	}
	// Another agent named: queued as before, not steered.
	res, _ = svc.Send(MainChannelID, "", "@pong hello")
	if res.Steered || res.Agents[0] != "pong" {
		t.Fatalf("mention of another agent: %+v", res)
	}
	close(gate.release)
	ends := ev.waitIdle(t)
	if len(ends) != 2 {
		t.Fatalf("runs = %d, want 2 (dev, then pong)", len(ends))
	}
	if ends[0].Message == nil || ends[0].Message.Text != "changed course: actually use sqlite" {
		t.Errorf("dev's reply = %+v", ends[0].Message)
	}
	if ends[1].Message == nil || ends[1].Message.Author != "pong" {
		t.Errorf("second run = %+v", ends[1].Message)
	}
	// The steered message is a normal message in the channel.
	h, _ := svc.History(MainChannelID)
	found := false
	for _, m := range h {
		found = found || m.Text == "actually use sqlite"
	}
	if !found {
		t.Error("steered message not saved")
	}
	// The reply keeps where @dev read it: after the tool, as a "steer"
	// step with the message's ID, so the app shows it at that point.
	steer := res0.Message.ID
	tl := ends[0].Message.Tools
	if len(tl) != 2 || tl[0].Tool != "wait" || tl[1].Kind != StepSteer || tl[1].MessageID != steer || tl[1].Result != "actually use sqlite" {
		t.Errorf("reply steps = %+v", tl)
	}
	if !ev.hasEvent(EvRunTool) {
		t.Error("no run:tool event for the steer step")
	}
}

func TestSteer_MessageNotReadInTimeGetsAnotherTurn(t *testing.T) {
	called := make(chan struct{}, 4)
	release := make(chan struct{})
	l := &funcLLM{fn: func(req llm.Request) *llm.Result {
		called <- struct{}{}
		if strings.HasSuffix(lastUser(req), "@dev start") {
			<-release // still thinking when the next message comes
			return &llm.Result{Content: "first answer"}
		}
		return &llm.Result{Content: "answer to: " + lastUser(req)}
	}}
	ev := newEvents()
	svc, err := New(&agent.Runner{LLM: l}, store.NewMem(), []agent.Agent{{Handle: "dev", Model: "D"}}, "dev", ev)
	if err != nil {
		t.Fatal(err)
	}
	svc.Send(MainChannelID, "", "@dev start")
	<-called
	res, _ := svc.Send(MainChannelID, "", "one more thing")
	if !res.Steered {
		t.Fatalf("not steered: %+v", res)
	}
	close(release)
	ends := ev.waitIdle(t)
	if len(ends) != 2 || ends[0].Message.Text != "first answer" || !strings.HasSuffix(ends[1].Message.Text, "one more thing") {
		t.Fatalf("runs = %+v", ends)
	}
	// Nothing is working now: a plain message starts a normal turn.
	res, _ = svc.Send(MainChannelID, "", "hello again")
	if res.Steered {
		t.Error("steered with no agent working")
	}
	ev.waitIdle(t)
}

func (e *events) hasEvent(name string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, x := range e.all {
		if x == name {
			return true
		}
	}
	return false
}
