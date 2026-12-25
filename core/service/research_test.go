package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// researchSvc has @dev (tools), @plain (no tools) and @nosearch (web
// search denied); #main's default agent is @dev. The probe tool records
// whether it ran in a deep-research reply.
func researchSvc(t *testing.T) (*Service, *events, *funcLLM, func() []bool) {
	t.Helper()
	var mu sync.Mutex
	var seen []bool
	host := tools.NewFuncHost(tools.FuncTool{
		Tool: tools.Tool{Name: "builtin__probe"},
		Fn: func(ctx context.Context, _ json.RawMessage) (string, error) {
			mu.Lock()
			seen = append(seen, agent.IsResearch(ctx))
			mu.Unlock()
			return "ok", nil
		},
	})
	l := &funcLLM{fn: func(req llm.Request) *llm.Result {
		if req.Messages[len(req.Messages)-1].Role == llm.RoleTool {
			return &llm.Result{Content: "## Report\n\nDone [1].\n\n## Sources\n1. https://example.com"}
		}
		return &llm.Result{ToolCalls: []llm.ToolCall{{ID: "c1", Type: "function",
			Function: llm.FunctionCall{Name: "builtin__probe", Arguments: `{}`}}}}
	}}
	ev := newEvents()
	svc, err := New(&agent.Runner{LLM: l, Tools: host}, store.NewMem(), []agent.Agent{
		{Handle: "dev", Model: "M", UseTools: true},
		{Handle: "plain", Model: "M"},
		{Handle: "nosearch", Model: "M", UseTools: true, ToolPolicy: map[string]string{webSearchTool: agent.PolicyDeny}},
	}, "dev", ev)
	if err != nil {
		t.Fatal(err)
	}
	return svc, ev, l, func() []bool { mu.Lock(); defer mu.Unlock(); return append([]bool(nil), seen...) }
}

func TestResearch_ChecksBeforeSending(t *testing.T) {
	svc, _, _, _ := researchSvc(t)
	if _, err := svc.Research(MainChannelID, "", "what is new in Go?"); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Fatalf("no web check: err = %v", err)
	}
	svc.SetWebReady(func() error { return errors.New("deep research needs web search") })
	if _, err := svc.Research(MainChannelID, "", "what is new in Go?"); err == nil || !strings.Contains(err.Error(), "needs web search") {
		t.Fatalf("no key: err = %v", err)
	}
	svc.SetWebReady(func() error { return nil })
	for _, c := range []struct{ text, want string }{
		{"", "write the question"},
		{strings.Repeat("x", MaxResearchQuestion+1), "too long"},
		{"@plain what is new in Go?", "can't use tools"},
		{"@nosearch what is new in Go?", "not allowed to search"},
	} {
		if _, err := svc.Research(MainChannelID, "", c.text); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%.30q: err = %v, want %q", c.text, err, c.want)
		}
	}
	// A channel where no agent answers by itself.
	ch, err := svc.CreateChannel("quiet", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Research(ch.ID, "", "what is new in Go?"); err == nil || !strings.Contains(err.Error(), "@mention the agent") {
		t.Errorf("quiet channel: err = %v", err)
	}
	if h, _ := svc.History(MainChannelID); len(h) != 0 {
		t.Errorf("a refused question was sent: %+v", h)
	}
}

func TestResearch_RunsInResearchMode(t *testing.T) {
	svc, ev, l, seen := researchSvc(t)
	svc.SetWebReady(func() error { return nil })
	var mu sync.Mutex
	var starts []RunStart
	ev.on = func(name string, data any) {
		if s, ok := data.(RunStart); ok {
			mu.Lock()
			starts = append(starts, s)
			mu.Unlock()
		}
	}
	res, err := svc.Research(MainChannelID, "", "what is new in Go?")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Agents) != 1 || res.Agents[0] != "dev" {
		t.Fatalf("agents = %v", res.Agents)
	}
	ends := ev.waitIdle(t)
	if len(ends) != 1 || ends[0].Message == nil || !strings.Contains(ends[0].Message.Text, "## Sources") {
		t.Fatalf("ends = %+v", ends)
	}
	if got := seen(); len(got) != 1 || !got[0] {
		t.Errorf("the tool ran with research = %v, want [true]", got)
	}
	mu.Lock()
	if len(starts) != 1 || !starts[0].Research {
		t.Errorf("run starts = %+v", starts)
	}
	mu.Unlock()
	l.mu.Lock()
	sys := l.reqs[0].Messages[0].Content
	l.mu.Unlock()
	if !strings.Contains(sys, "## Deep research") || !strings.Contains(sys, "## Sources") {
		t.Errorf("system prompt has no research instructions:\n%s", sys)
	}
	if !strings.Contains(sys, "up to 30 steps") {
		t.Errorf("research should allow %d steps:\n%s", ResearchSteps, sys)
	}

	// The next normal message is a normal reply.
	if _, err := svc.Send(MainChannelID, "", "thanks"); err != nil {
		t.Fatal(err)
	}
	ev.waitIdle(t)
	if got := seen(); len(got) != 2 || got[1] {
		t.Errorf("a normal reply ran in research mode: %v", got)
	}
	l.mu.Lock()
	last := l.reqs[len(l.reqs)-1].Messages[0].Content
	l.mu.Unlock()
	if strings.Contains(last, "## Deep research") {
		t.Error("a normal reply got the research instructions")
	}
}

// Only the first agent researches; another agent you @mention answers as usual.
func TestResearch_OnlyFirstAgent(t *testing.T) {
	svc, ev, _, seen := researchSvc(t)
	svc.SetWebReady(func() error { return nil })
	if _, err := svc.Research(MainChannelID, "", "@dev research this, then @nosearch check it"); err != nil {
		t.Fatal(err)
	}
	ev.waitIdle(t)
	if got := seen(); len(got) != 2 || !got[0] || got[1] {
		t.Errorf("research per run = %v, want [true false]", got)
	}
}
