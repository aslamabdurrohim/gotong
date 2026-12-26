package service

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

func TestAccess_SaveChecksTheLevel(t *testing.T) {
	svc := builderSvc(t)
	w, _ := svc.Agent("writer")
	w.Access = "sometimes"
	if _, err := svc.SaveAgent(w, false); err == nil || !strings.Contains(err.Error(), "permission level") {
		t.Errorf("bad level: err = %v", err)
	}
	for _, level := range []string{agent.AccessAsk, agent.AccessFull, agent.AccessStandard} {
		w.Access = level
		got, err := svc.SaveAgent(w, false)
		if err != nil || got.Access != level {
			t.Errorf("level %q: saved %q, err %v", level, got.Access, err)
		}
	}
}

// An agent may make another agent ask first, never give it more freedom.
func TestAccess_BuilderCanOnlyTighten(t *testing.T) {
	svc := builderSvc(t)
	a, err := svc.SaveAgentBy("assistant", agent.Agent{Handle: "free", Model: "M", Access: agent.AccessFull}, true)
	if err != nil || a.Access != agent.AccessStandard {
		t.Fatalf("new agent asked for full access: %q, %v", a.Access, err)
	}
	a.Access = agent.AccessAsk
	if a, err = svc.SaveAgentBy("assistant", a, false); err != nil || a.Access != agent.AccessAsk {
		t.Fatalf("tighten to ask: %q, %v", a.Access, err)
	}
	a.Access = agent.AccessStandard
	if a, err = svc.SaveAgentBy("assistant", a, false); err != nil || a.Access != agent.AccessAsk {
		t.Fatalf("loosen to standard: %q, %v (should stay ask)", a.Access, err)
	}
	// The user gives full access; an agent's later update keeps it.
	a.Access = agent.AccessFull
	if _, err := svc.SaveAgent(a, false); err != nil {
		t.Fatal(err)
	}
	a.SystemPrompt = "new job"
	a.Access = agent.AccessStandard
	if a, err = svc.SaveAgentBy("assistant", a, false); err != nil || a.Access != agent.AccessFull {
		t.Fatalf("update by an agent: %q, %v (should keep the user's full)", a.Access, err)
	}
}

// A team file can't give full access to a new agent; Ask first comes through.
func TestAccess_TeamFile(t *testing.T) {
	src := builderSvc(t)
	w, _ := src.Agent("writer")
	w.Access = agent.AccessFull
	if _, err := src.SaveAgent(w, false); err != nil {
		t.Fatal(err)
	}
	if _, err := src.SaveAgent(agent.Agent{Handle: "careful", Model: "M", Access: agent.AccessAsk}, true); err != nil {
		t.Fatal(err)
	}
	file, err := src.ExportTeam("t")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(file, `"access": "full"`) || !strings.Contains(file, `"access": "ask"`) {
		t.Fatalf("export has no access levels:\n%s", file)
	}

	dst, err := New(&agent.Runner{LLM: echoLLM{}}, store.NewMem(), []agent.Agent{{Handle: "assistant", Model: "A"}}, "assistant", &recorder{ends: make(chan RunEnd, 8)})
	if err != nil {
		t.Fatal(err)
	}
	rep, err := dst.ImportTeam(file, true)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := dst.Agent("writer"); got.Access != agent.AccessStandard {
		t.Errorf("imported writer has %q", got.Access)
	}
	if got, _ := dst.Agent("careful"); got.Access != agent.AccessAsk {
		t.Errorf("imported careful has %q", got.Access)
	}
	b, _ := json.Marshal(rep)
	if !strings.Contains(string(b), "Full access") {
		t.Errorf("report doesn't mention full access: %s", b)
	}

	// Importing again onto the server where writer already has full access keeps it.
	if _, err := src.ImportTeam(file, true); err != nil {
		t.Fatal(err)
	}
	if got, _ := src.Agent("writer"); got.Access != agent.AccessFull {
		t.Errorf("re-import changed writer to %q", got.Access)
	}
}

// accessSvc has @doer with one MCP tool, x__act, which it calls once per message.
func accessSvc(t *testing.T, access string) (*Service, *events, *int) {
	t.Helper()
	var mu sync.Mutex
	ran := 0
	host := tools.NewFuncHost(tools.FuncTool{
		Tool: tools.Tool{Name: "x__act"},
		Fn: func(context.Context, json.RawMessage) (string, error) {
			mu.Lock()
			ran++
			mu.Unlock()
			return "did it", nil
		},
	})
	l := &funcLLM{fn: func(req llm.Request) *llm.Result {
		if req.Messages[len(req.Messages)-1].Role == llm.RoleTool {
			return &llm.Result{Content: "ok"}
		}
		return &llm.Result{ToolCalls: []llm.ToolCall{{ID: "c1", Type: "function",
			Function: llm.FunctionCall{Name: "x__act", Arguments: "{}"}}}}
	}}
	ev := newEvents()
	svc, err := New(&agent.Runner{LLM: l, Tools: host}, store.NewMem(),
		[]agent.Agent{{Handle: "doer", Model: "M", UseTools: true, Access: access}}, "doer", ev)
	if err != nil {
		t.Fatal(err)
	}
	return svc, ev, &ran
}

func TestAccess_FullRunsWithoutAsking(t *testing.T) {
	svc, ev, ran := accessSvc(t, agent.AccessFull)
	svc.Send(MainChannelID, "", "do it")
	ev.waitIdle(t)
	if ev.count(EvApproval) != 0 || *ran != 1 {
		t.Errorf("approvals %d, ran %d; want 0 and 1", ev.count(EvApproval), *ran)
	}
}

// At Ask first the card says so, and "Always allow" saves nothing: the
// next call asks again.
func TestAccess_AskFirstAlwaysAsks(t *testing.T) {
	svc, ev, ran := accessSvc(t, agent.AccessAsk)
	var mu sync.Mutex
	var cards []ApprovalRequest
	ev.on = func(name string, data any) {
		if req, ok := data.(ApprovalRequest); ok {
			mu.Lock()
			cards = append(cards, req)
			mu.Unlock()
			go svc.ResolveApproval(req.ID, true, true) // "Always allow"
		}
	}
	svc.Send(MainChannelID, "", "do it")
	ev.waitIdle(t)
	svc.Send(MainChannelID, "", "again")
	ev.waitIdle(t)
	mu.Lock()
	defer mu.Unlock()
	if len(cards) != 2 || !cards[0].AskFirst || *ran != 2 {
		t.Fatalf("cards %+v, ran %d; want 2 cards with askFirst and 2 runs", cards, *ran)
	}
	if a, _ := svc.Agent("doer"); a.ToolPolicy["x__act"] != "" {
		t.Errorf("Always allow was saved: %v", a.ToolPolicy)
	}
}

// "Always deny" still works at Ask first: the tool is turned off.
func TestAccess_AskFirstAlwaysDenyTurnsOff(t *testing.T) {
	svc, ev, ran := accessSvc(t, agent.AccessAsk)
	ev.on = func(name string, data any) {
		if req, ok := data.(ApprovalRequest); ok {
			go svc.ResolveApproval(req.ID, false, true)
		}
	}
	svc.Send(MainChannelID, "", "do it")
	ev.waitIdle(t)
	if a, _ := svc.Agent("doer"); a.PolicyFor("x__act") != agent.PolicyDeny || *ran != 0 {
		t.Errorf("policy %q, ran %d", a.PolicyFor("x__act"), *ran)
	}
}
