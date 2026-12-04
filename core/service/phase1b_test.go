package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// funcLLM answers with a function of the request (thread-safe).
type funcLLM struct {
	mu   sync.Mutex
	fn   func(req llm.Request) *llm.Result
	reqs []llm.Request
}

func (f *funcLLM) StreamChat(_ context.Context, req llm.Request, _ func(llm.Delta)) (*llm.Result, error) {
	f.mu.Lock()
	f.reqs = append(f.reqs, req)
	f.mu.Unlock()
	return f.fn(req), nil
}

// events collects everything the service emits.
type events struct {
	mu   sync.Mutex
	all  []string
	msgs []Message // payloads of notices and messages
	ends chan RunEnd
	on   func(ev string, data any)
}

func newEvents() *events { return &events{ends: make(chan RunEnd, 32)} }

func (e *events) Emit(ev string, data any) {
	e.mu.Lock()
	e.all = append(e.all, ev)
	if m, ok := data.(Message); ok {
		e.msgs = append(e.msgs, m)
	}
	on := e.on
	e.mu.Unlock()
	if on != nil {
		on(ev, data)
	}
	if r, ok := data.(RunEnd); ok {
		e.ends <- r
	}
}

// has reports whether a message-like event contained text.
func (e *events) has(ev, text string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, m := range e.msgs {
		if strings.Contains(m.Text, text) {
			return true
		}
	}
	return false
}

func (e *events) count(ev string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := 0
	for _, x := range e.all {
		if x == ev {
			n++
		}
	}
	return n
}

// waitIdle waits until no run:end arrived for a short while.
func (e *events) waitIdle(t *testing.T) []RunEnd {
	t.Helper()
	var out []RunEnd
	for {
		select {
		case r := <-e.ends:
			out = append(out, r)
		case <-time.After(300 * time.Millisecond):
			return out
		}
	}
}

func pingPong(cost float64) *funcLLM {
	return &funcLLM{fn: func(req llm.Request) *llm.Result {
		if req.Model == "P" {
			return &llm.Result{Content: "@pong your turn", Usage: llm.Usage{Cost: cost}}
		}
		return &llm.Result{Content: "@ping back to you", Usage: llm.Usage{Cost: cost}}
	}}
}

func newPingPong(t *testing.T, l *funcLLM, lim Limits) (*Service, *events) {
	t.Helper()
	ev := newEvents()
	svc, err := New(&agent.Runner{LLM: l}, store.NewMem(),
		[]agent.Agent{{Handle: "ping", Model: "P"}, {Handle: "pong", Model: "Q"}}, "ping", ev)
	if err != nil {
		t.Fatal(err)
	}
	svc.SetLimits(lim)
	return svc, ev
}

func TestChain_HopLimit(t *testing.T) {
	svc, ev := newPingPong(t, pingPong(0), Limits{MaxHops: 2, CostCapUSD: 10})
	svc.Send(MainChannelID, "", "@ping start")
	ends := ev.waitIdle(t)
	// ping(hop0) → pong(hop1) → ping(hop2) → pong would be hop 3: stopped.
	if len(ends) != 3 {
		t.Fatalf("runs = %d, want 3", len(ends))
	}
	if ev.count(EvNotice) != 1 {
		t.Errorf("notices = %d, want 1", ev.count(EvNotice))
	}
	h, _ := svc.History(MainChannelID)
	last := h[len(h)-1]
	if last.AuthorType != "system" || !strings.Contains(last.Text, "2 time(s)") {
		t.Errorf("last message = %+v", last)
	}
}

func TestChain_CostCap(t *testing.T) {
	svc, ev := newPingPong(t, pingPong(0.2), Limits{MaxHops: 10, CostCapUSD: 0.25})
	svc.Send(MainChannelID, "", "@ping start")
	ends := ev.waitIdle(t)
	// ping costs 0.2 (< cap, so pong may run), pong brings it to 0.4: stop.
	if len(ends) != 2 {
		t.Fatalf("runs = %d, want 2", len(ends))
	}
	h, _ := svc.History(MainChannelID)
	if last := h[len(h)-1]; last.AuthorType != "system" || !strings.Contains(last.Text, "limit $0.25") {
		t.Errorf("last message = %+v", last)
	}
}

func TestChain_SystemNotesNotSentToModel(t *testing.T) {
	l := pingPong(0)
	svc, ev := newPingPong(t, l, Limits{MaxHops: 0, CostCapUSD: 10})
	svc.Send(MainChannelID, "", "@ping one")
	ev.waitIdle(t)
	svc.Send(MainChannelID, "", "@ping two")
	ev.waitIdle(t)
	last := l.reqs[len(l.reqs)-1]
	for _, m := range last.Messages {
		if strings.Contains(m.Content, "pass work") {
			t.Fatalf("system note reached the model: %q", m.Content)
		}
	}
}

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

func TestAgents_CRUD(t *testing.T) {
	svc, _ := newSvc(t)
	if _, err := svc.SaveAgent(agent.Agent{Handle: "Bad Handle", Model: "m"}, true); err == nil {
		t.Error("bad handle should fail")
	}
	if _, err := svc.SaveAgent(agent.Agent{Handle: "writer", Model: "m"}, true); err == nil {
		t.Error("duplicate should fail")
	}
	a, err := svc.SaveAgent(agent.Agent{Handle: "@Researcher", Model: "m", SystemPrompt: " find facts "}, true)
	if err != nil || a.Handle != "researcher" || a.Name != "researcher" || a.SystemPrompt != "find facts" {
		t.Fatalf("saved = %+v, %v", a, err)
	}
	chs, _ := svc.Channels()
	if chs[len(chs)-1].ID != dmID("researcher") {
		t.Errorf("no DM for new agent: %+v", chs)
	}
	a.Model = "m2"
	if _, err := svc.SaveAgent(a, false); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteAgent("writer"); err != nil {
		t.Fatal(err)
	}
	var handles []string
	for _, x := range svc.Agents() {
		handles = append(handles, x.Handle+"="+x.Model)
	}
	if strings.Join(handles, ",") != "assistant=A,researcher=m2" {
		t.Errorf("agents = %v", handles)
	}
	svc.DeleteAgent("researcher")
	if err := svc.DeleteAgent("assistant"); err == nil {
		t.Error("deleting the last agent should fail")
	}
}

func TestNew_StoredAgentsWinOverSeed(t *testing.T) {
	st := store.NewMem()
	st.SaveAgent(context.Background(), agent.Agent{Handle: "mine", Model: "X"})
	svc, err := New(&agent.Runner{LLM: echoLLM{}}, st, []agent.Agent{{Handle: "seed", Model: "S"}}, "seed", nil)
	if err != nil {
		t.Fatal(err)
	}
	if as := svc.Agents(); len(as) != 1 || as[0].Handle != "mine" {
		t.Errorf("agents = %+v", as)
	}
}

func TestPhase2_UsageSearchNotesImport(t *testing.T) {
	l := &funcLLM{fn: func(req llm.Request) *llm.Result {
		return &llm.Result{Content: "budget is fine", Model: "real/model", Usage: llm.Usage{PromptTokens: 7, CompletionTokens: 3, Cost: 0.01}}
	}}
	ev := newEvents()
	svc, err := New(&agent.Runner{LLM: l}, store.NewMem(), []agent.Agent{{Handle: "a", Model: "M"}}, "a", ev)
	if err != nil {
		t.Fatal(err)
	}
	svc.Send(MainChannelID, "", "check the Budget please")
	ev.waitIdle(t)

	rep, err := svc.Usage(time.Now())
	if err != nil || rep.Today.Runs != 1 || rep.Month.Tokens != 10 || rep.ByModel[0].Model != "real/model" || rep.ByAgent[0].Agent != "a" {
		t.Fatalf("usage = %+v, %v", rep, err)
	}
	if hits, _ := svc.Search("budget"); len(hits) != 2 { // the question and the reply
		t.Errorf("search hits = %d", len(hits))
	}

	n, err := svc.AddNote("@A", "  likes short answers ")
	if err != nil || n.Text != "likes short answers" {
		t.Fatalf("note = %+v, %v", n, err)
	}
	if _, err := svc.AddNote("nobody", "x"); err == nil {
		t.Error("note for unknown agent should fail")
	}
	svc.Send(MainChannelID, "", "hi")
	ev.waitIdle(t)
	sys := l.reqs[len(l.reqs)-1].Messages[0].Content
	if !strings.Contains(sys, "["+n.ID+"] likes short answers") {
		t.Errorf("note not in instructions: %q", sys)
	}
	if err := svc.DeleteNote("a", n.ID); err != nil {
		t.Fatal(err)
	}

	js, _ := svc.ExportAgents()
	js = strings.Replace(js, `"handle": "a"`, `"handle": "b"`, 1)
	if c, err := svc.ImportAgents(js); err != nil || c != 1 {
		t.Fatalf("import = %d, %v", c, err)
	}
	if len(svc.Agents()) != 2 {
		t.Errorf("agents after import = %d", len(svc.Agents()))
	}
	if _, err := svc.ImportAgents("not json"); err == nil {
		t.Error("bad JSON should fail")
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

// The reply keeps a short log of the tool calls behind it.
func TestReplyKeepsToolLog(t *testing.T) {
	host := tools.NewFuncHost(tools.FuncTool{
		Tool: tools.Tool{Name: "builtin__look"},
		Fn:   func(context.Context, json.RawMessage) (string, error) { return strings.Repeat("x", 1000), nil },
	})
	step := 0
	l := &funcLLM{fn: func(req llm.Request) *llm.Result {
		step++
		if step == 1 {
			return &llm.Result{ToolCalls: []llm.ToolCall{{ID: "c1", Type: "function",
				Function: llm.FunctionCall{Name: "builtin__look", Arguments: `{"q":"a"}`}}}}
		}
		return &llm.Result{Content: "looked"}
	}}
	ev := newEvents()
	svc, err := New(&agent.Runner{LLM: l, Tools: host}, store.NewMem(),
		[]agent.Agent{{Handle: "dev", Model: "M", UseTools: true}}, "dev", ev)
	if err != nil {
		t.Fatal(err)
	}
	svc.Send(MainChannelID, "", "look")
	ends := ev.waitIdle(t)
	if len(ends) != 1 || ends[0].Message == nil {
		t.Fatalf("ends = %+v", ends)
	}
	tl := ends[0].Message.Tools
	if len(tl) != 1 || tl[0].Tool != "builtin__look" || tl[0].Args != `{"q":"a"}` || len(tl[0].Result) > 400 {
		t.Errorf("tool log = %+v", tl)
	}
	hist, _ := svc.History(MainChannelID)
	if last := hist[len(hist)-1]; len(last.Tools) != 1 {
		t.Errorf("stored reply tools = %+v", last.Tools)
	}
}

func TestChain_MonthlyCap(t *testing.T) {
	svc, ev := newPingPong(t, pingPong(0.2), Limits{MaxHops: 10, CostCapUSD: 10, MonthlyCapUSD: 0.5})
	svc.Send(MainChannelID, "", "@ping start")
	ends := ev.waitIdle(t)
	// 0.2, 0.4 (still under $0.50), 0.6: the fourth reply is stopped.
	if len(ends) != 3 {
		t.Fatalf("runs = %d, want 3", len(ends))
	}
	if !ev.has(EvNotice, "monthly limit $0.50") {
		t.Error("no monthly limit notice")
	}
	if spent, err := svc.MonthSpent(); err != nil || spent < 0.59 || spent > 0.61 {
		t.Errorf("month spent = %v, %v", spent, err)
	}
	// A new message this month gets no reply at all.
	svc.Send(MainChannelID, "", "@pong hello")
	if ends := ev.waitIdle(t); len(ends) != 0 {
		t.Errorf("runs after the limit = %d", len(ends))
	}
	// Raising the limit lets agents answer again.
	svc.SetLimits(Limits{MaxHops: 0, CostCapUSD: 10, MonthlyCapUSD: 5})
	svc.Send(MainChannelID, "", "@pong hello again")
	if ends := ev.waitIdle(t); len(ends) != 1 {
		t.Errorf("runs after raising the limit = %d", len(ends))
	}
}
