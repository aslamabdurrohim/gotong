package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

func TestApproval_AlwaysDenyIsRemembered(t *testing.T) {
	host := tools.NewFuncHost(tools.FuncTool{
		Tool: tools.Tool{Name: "x__act"},
		Fn:   func(context.Context, json.RawMessage) (string, error) { return "did it", nil },
	})
	step := 0
	l := &funcLLM{fn: func(req llm.Request) *llm.Result {
		step++
		if step == 1 {
			return &llm.Result{ToolCalls: []llm.ToolCall{{ID: "c1", Type: "function",
				Function: llm.FunctionCall{Name: "x__act", Arguments: "{}"}}}}
		}
		return &llm.Result{Content: "ok"}
	}}
	ev := newEvents()
	svc, err := New(&agent.Runner{LLM: l, Tools: host}, store.NewMem(),
		[]agent.Agent{{Handle: "doer", Model: "M", UseTools: true}}, "doer", ev)
	if err != nil {
		t.Fatal(err)
	}
	ev.on = func(name string, data any) {
		if req, ok := data.(ApprovalRequest); ok {
			if req.Tool != "x__act" || req.Agent != "doer" {
				t.Errorf("request = %+v", req)
			}
			go svc.ResolveApproval(req.ID, false, true) // "always deny"
		}
	}
	svc.Send(MainChannelID, "", "do the thing")
	ev.waitIdle(t)

	if ev.count(EvApproval) != 1 || ev.count(EvApprovalDone) != 1 {
		t.Fatalf("approval events = %d/%d", ev.count(EvApproval), ev.count(EvApprovalDone))
	}
	toolMsg := l.reqs[1].Messages[len(l.reqs[1].Messages)-1]
	if !strings.Contains(toolMsg.Content, "denied") {
		t.Errorf("tool result = %q", toolMsg.Content)
	}
	if p := svc.Agents()[0].PolicyFor("x__act"); p != agent.PolicyDeny {
		t.Errorf("policy = %q, want deny", p)
	}
	// Denied tools are no longer offered to the model at all.
	step = 10
	svc.Send(MainChannelID, "", "again")
	ev.waitIdle(t)
	if n := len(l.reqs[len(l.reqs)-1].Tools); n != 0 {
		t.Errorf("tools offered after deny = %d", n)
	}
}

func TestApproval_BuiltinsRunWithoutAsking(t *testing.T) {
	a := agent.Agent{}
	if a.PolicyFor("builtin__current_time") != agent.PolicyAuto || a.PolicyFor("gmail__send") != agent.PolicyAsk {
		t.Error("default policies wrong")
	}
}

// "Always allow" on the first card counts for the rest of the same run
// (seen when @dev wrote several files in one reply).
func TestApproval_AlwaysAllowCountsInSameRun(t *testing.T) {
	ran := 0
	host := tools.NewFuncHost(tools.FuncTool{
		Tool: tools.Tool{Name: "x__write"},
		Fn:   func(context.Context, json.RawMessage) (string, error) { ran++; return "written", nil },
	})
	step := 0
	l := &funcLLM{fn: func(req llm.Request) *llm.Result {
		step++
		if step <= 3 {
			return &llm.Result{ToolCalls: []llm.ToolCall{{ID: fmt.Sprintf("c%d", step), Type: "function",
				Function: llm.FunctionCall{Name: "x__write", Arguments: "{}"}}}}
		}
		return &llm.Result{Content: "done"}
	}}
	ev := newEvents()
	svc, err := New(&agent.Runner{LLM: l, Tools: host}, store.NewMem(),
		[]agent.Agent{{Handle: "dev", Model: "M", UseTools: true}}, "dev", ev)
	if err != nil {
		t.Fatal(err)
	}
	ev.on = func(name string, data any) {
		if req, ok := data.(ApprovalRequest); ok {
			go svc.ResolveApproval(req.ID, true, true) // "always allow"
		}
	}
	svc.Send(MainChannelID, "", "write three files")
	ev.waitIdle(t)
	if n := ev.count(EvApproval); n != 1 {
		t.Errorf("approval cards = %d, want 1", n)
	}
	if ran != 3 {
		t.Errorf("tool ran %d times, want 3", ran)
	}
}
