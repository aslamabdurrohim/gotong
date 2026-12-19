package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

func builderSvc(t *testing.T) *Service {
	t.Helper()
	svc, err := New(&agent.Runner{LLM: echoLLM{}}, store.NewMem(), []agent.Agent{
		{Handle: "assistant", Model: "A", UseTools: true, CanBuildAgents: true},
		{Handle: "writer", Model: "W", ToolPolicy: map[string]string{"files__write": agent.PolicyAuto}},
	}, "assistant", &recorder{ends: make(chan RunEnd, 8)})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestBuilder_PolicyFor(t *testing.T) {
	plain := agent.Agent{Handle: "a"}
	builder := agent.Agent{Handle: "b", CanBuildAgents: true,
		ToolPolicy: map[string]string{agent.ToolCreateAgent: agent.PolicyAuto}}
	if p := plain.PolicyFor(agent.ToolListModels); p != agent.PolicyDeny {
		t.Errorf("plain agent list_models = %s, want deny (not offered)", p)
	}
	if p := builder.PolicyFor(agent.ToolListModels); p != agent.PolicyAuto {
		t.Errorf("builder list_models = %s, want auto", p)
	}
	if p := builder.PolicyFor(agent.ToolCreateAgent); p != agent.PolicyAsk {
		t.Errorf("builder create_agent = %s, want ask even when set to auto", p)
	}
	builder.ToolPolicy[agent.ToolUpdateAgent] = agent.PolicyDeny
	if p := builder.PolicyFor(agent.ToolUpdateAgent); p != agent.PolicyDeny {
		t.Errorf("user can still turn update_agent off: got %s", p)
	}
}

func TestBuilder_SaveAgentByRules(t *testing.T) {
	svc := builderSvc(t)

	// A new agent never gets "Can build agents", and builder tool settings
	// from the model are dropped.
	a, err := svc.SaveAgentBy("assistant", agent.Agent{Handle: "reviewer", Model: "M", UseTools: true,
		CanBuildAgents: true, ToolPolicy: map[string]string{agent.ToolCreateAgent: agent.PolicyAuto, "files__read": agent.PolicyAsk}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if a.CanBuildAgents || a.ToolPolicy[agent.ToolCreateAgent] != "" || a.ToolPolicy["files__read"] != agent.PolicyAsk {
		t.Errorf("saved = %+v", a)
	}

	cases := []struct {
		name, by string
		a        agent.Agent
		isNew    bool
		want     string
	}{
		{"not a builder", "writer", agent.Agent{Handle: "x", Model: "M"}, true, "not allowed"},
		{"itself", "assistant", agent.Agent{Handle: "assistant", Model: "M"}, false, "its own settings"},
		{"mcp auto", "assistant", agent.Agent{Handle: "y", Model: "M", ToolPolicy: map[string]string{"files__write": agent.PolicyAuto}}, true, "only the user"},
		{"exists", "assistant", agent.Agent{Handle: "writer", Model: "M"}, true, "already exists"},
		{"missing", "assistant", agent.Agent{Handle: "ghost", Model: "M"}, false, "does not exist"},
	}
	for _, c := range cases {
		if _, err := svc.SaveAgentBy(c.by, c.a, c.isNew); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}

	// An update keeps the user's own "run without asking" and the
	// agent's "Can build agents" setting.
	w, _ := svc.Agent("writer")
	w.SystemPrompt = "new job"
	w.CanBuildAgents = true // asked for by the model: ignored
	got, err := svc.SaveAgentBy("assistant", w, false)
	if err != nil {
		t.Fatal(err)
	}
	if got.CanBuildAgents || got.ToolPolicy["files__write"] != agent.PolicyAuto || got.SystemPrompt != "new job" {
		t.Errorf("updated = %+v", got)
	}

	// A builder that lost the right can't keep building.
	as, _ := svc.Agent("assistant")
	as.CanBuildAgents = false
	if _, err := svc.SaveAgent(as, false); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveAgentBy("assistant", agent.Agent{Handle: "z", Model: "M"}, true); err == nil {
		t.Error("builder without the right could still create agents")
	}
}

// create_agent asks every time: "Always allow" is treated as "Allow once"
// and nothing is saved.
func TestBuilder_CreateAlwaysAsks(t *testing.T) {
	ran := 0
	host := tools.NewFuncHost(tools.FuncTool{
		Tool: tools.Tool{Name: agent.ToolCreateAgent},
		Fn:   func(context.Context, json.RawMessage) (string, error) { ran++; return "created", nil },
	})
	step := 0
	l := &funcLLM{fn: func(req llm.Request) *llm.Result {
		step++
		if step <= 2 {
			return &llm.Result{ToolCalls: []llm.ToolCall{{ID: "c", Type: "function",
				Function: llm.FunctionCall{Name: agent.ToolCreateAgent, Arguments: `{"handle":"x"}`}}}}
		}
		return &llm.Result{Content: "done"}
	}}
	ev := newEvents()
	svc, err := New(&agent.Runner{LLM: l, Tools: host}, store.NewMem(),
		[]agent.Agent{{Handle: "assistant", Model: "M", UseTools: true, CanBuildAgents: true}}, "assistant", ev)
	if err != nil {
		t.Fatal(err)
	}
	ev.on = func(name string, data any) {
		if req, ok := data.(ApprovalRequest); ok {
			go svc.ResolveApproval(req.ID, true, true) // "always allow"
		}
	}
	svc.Send(MainChannelID, "", "make two agents")
	ev.waitIdle(t)
	if n := ev.count(EvApproval); n != 2 {
		t.Errorf("approval cards = %d, want 2 (one per create)", n)
	}
	if ran != 2 {
		t.Errorf("ran = %d, want 2", ran)
	}
	if a, _ := svc.Agent("assistant"); a.ToolPolicy[agent.ToolCreateAgent] != "" {
		t.Errorf("policy saved: %v", a.ToolPolicy)
	}
}

// Agents without "Can build agents" are not even offered the builder tools.
func TestBuilder_ToolsOfferedOnlyToBuilders(t *testing.T) {
	host := tools.NewFuncHost(
		tools.FuncTool{Tool: tools.Tool{Name: agent.ToolListModels}, Fn: func(context.Context, json.RawMessage) (string, error) { return "", nil }},
		tools.FuncTool{Tool: tools.Tool{Name: "builtin__current_time"}, Fn: func(context.Context, json.RawMessage) (string, error) { return "", nil }},
	)
	var offered []string
	l := &funcLLM{fn: func(req llm.Request) *llm.Result {
		offered = nil
		for _, tl := range req.Tools {
			offered = append(offered, tl.Function.Name)
		}
		return &llm.Result{Content: "ok"}
	}}
	ev := newEvents()
	svc, err := New(&agent.Runner{LLM: l, Tools: host}, store.NewMem(), []agent.Agent{
		{Handle: "assistant", Model: "M", UseTools: true, CanBuildAgents: true},
		{Handle: "dev", Model: "M", UseTools: true},
	}, "assistant", ev)
	if err != nil {
		t.Fatal(err)
	}
	svc.Send(MainChannelID, "", "@dev hi")
	ev.waitIdle(t)
	if strings.Contains(strings.Join(offered, ","), "list_models") {
		t.Errorf("@dev was offered %v", offered)
	}
	svc.Send(MainChannelID, "", "@assistant hi")
	ev.waitIdle(t)
	if !strings.Contains(strings.Join(offered, ","), "list_models") {
		t.Errorf("@assistant was offered %v", offered)
	}
}

// Team files never carry "Can build agents".
func TestBuilder_TeamFileDropsRight(t *testing.T) {
	src := builderSvc(t)
	md, err := src.ExportTeam("t")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(md, "canBuildAgents") {
		t.Error("export contains canBuildAgents")
	}
	// A hand-made file that asks for it.
	md = strings.Replace(md, `"handle": "writer"`, `"handle": "writer", "canBuildAgents": true`, 1)
	dst, err := New(&agent.Runner{LLM: echoLLM{}}, store.NewMem(), []agent.Agent{{Handle: "assistant", Model: "A"}}, "assistant", &recorder{ends: make(chan RunEnd, 8)})
	if err != nil {
		t.Fatal(err)
	}
	rep, err := dst.ImportTeam(md, true)
	if err != nil {
		t.Fatal(err)
	}
	if w, _ := dst.Agent("writer"); w.CanBuildAgents {
		t.Error("imported agent can build agents")
	}
	b, _ := json.Marshal(rep)
	if !strings.Contains(string(b), "Can build agents") {
		t.Errorf("report doesn't mention it: %s", b)
	}
}

func TestBuilderHint_DM(t *testing.T) {
	if builderHint(agent.Agent{UseTools: true}, true) != "" {
		t.Error("hint for a plain agent")
	}
	hint := builderHint(agent.Agent{UseTools: true, CanBuildAgents: true}, true)
	if !strings.Contains(hint, "agent_design_guide") {
		t.Error("no hint for a builder")
	}
	if strings.Contains(hint, "DM") || strings.Contains(hint, "direct message") {
		t.Error("DM hint mentions DM advice")
	}
}

func TestBuilderHint_Channel(t *testing.T) {
	hint := builderHint(agent.Agent{UseTools: true, CanBuildAgents: true}, false)
	if !strings.Contains(hint, "agent_design_guide") {
		t.Error("no hint for a builder")
	}
	if !strings.Contains(hint, "DM") && !strings.Contains(hint, "direct message") {
		t.Error("channel hint has no DM advice")
	}
}

func TestBuilderHint_NonBuilder(t *testing.T) {
	if builderHint(agent.Agent{UseTools: true}, true) != "" {
		t.Error("non-builder DM hint not empty")
	}
	if builderHint(agent.Agent{UseTools: true}, false) != "" {
		t.Error("non-builder channel hint not empty")
	}
}

// "@design is ready, try it" in the builder's reply must not start
// @design (it ran with no task and failed on a busy free model).
func TestBuilder_NoHandOffToJustBuilt(t *testing.T) {
	var svc *Service
	host := tools.NewFuncHost(tools.FuncTool{
		Tool: tools.Tool{Name: agent.ToolCreateAgent},
		Fn: func(ctx context.Context, _ json.RawMessage) (string, error) {
			_, err := svc.SaveAgentBy(agent.AgentFrom(ctx), agent.Agent{Handle: "design", Model: "M", SystemPrompt: "I AM DESIGN"}, true)
			return "created", err
		},
	})
	var designRan bool
	l := &funcLLM{fn: func(req llm.Request) *llm.Result {
		last := req.Messages[len(req.Messages)-1]
		switch {
		case strings.Contains(req.Messages[0].Content, "I AM DESIGN"):
			designRan = true
			return &llm.Result{Content: "design here"}
		case strings.Contains(req.Messages[0].Content, "You are @writer"):
			return &llm.Result{Content: "announced"}
		case last.Role == llm.RoleTool:
			return &llm.Result{Content: "Done! Try @design with a task, or ask @writer to announce it."}
		}
		return &llm.Result{ToolCalls: []llm.ToolCall{{ID: "c", Type: "function",
			Function: llm.FunctionCall{Name: agent.ToolCreateAgent, Arguments: `{}`}}}}
	}}
	ev := newEvents()
	var err error
	svc, err = New(&agent.Runner{LLM: l, Tools: host}, store.NewMem(), []agent.Agent{
		{Handle: "assistant", Model: "M", UseTools: true, CanBuildAgents: true},
		{Handle: "writer", Model: "M", SystemPrompt: "You are @writer."},
	}, "assistant", ev)
	if err != nil {
		t.Fatal(err)
	}
	ev.on = func(name string, data any) {
		if req, ok := data.(ApprovalRequest); ok {
			go svc.ResolveApproval(req.ID, true, false)
		}
	}
	svc.Send(MainChannelID, "", "make a design agent")
	ev.waitIdle(t)
	if _, ok := svc.Agent("design"); !ok {
		t.Fatal("design not created")
	}
	if designRan {
		t.Error("@design was started by the builder's reply")
	}
	if !ev.has(EvNotice, "@design was not started") {
		t.Error("no notice about @design")
	}
	// Other agents mentioned in the same reply still get the hand-off.
	if n := ev.count(EvRunStart); n != 2 {
		t.Errorf("runs = %d, want 2 (@assistant, then @writer)", n)
	}
}

func TestFriendlyError(t *testing.T) {
	if e := friendlyError("openrouter: HTTP 429: Provider returned error"); !strings.Contains(e, "rate-limited") {
		t.Errorf("429: %s", e)
	}
	if e := friendlyError("boom"); e != "boom" {
		t.Errorf("other: %s", e)
	}
}

// A DM is one-to-one: @mentions there (yours or the agent's) are links,
// not calls.
func TestDM_MentionsDontCallOthers(t *testing.T) {
	var ran []string
	l := &funcLLM{fn: func(req llm.Request) *llm.Result {
		who := "assistant"
		if strings.Contains(req.Messages[0].Content, "You are @writer") {
			who = "writer"
		}
		ran = append(ran, who)
		return &llm.Result{Content: "Ask @writer about that."}
	}}
	ev := newEvents()
	svc, err := New(&agent.Runner{LLM: l}, store.NewMem(), []agent.Agent{
		{Handle: "assistant", Model: "M"},
		{Handle: "writer", Model: "M", SystemPrompt: "You are @writer."},
	}, "assistant", ev)
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.Send("dm-assistant", "", "@writer what do you think?")
	if err != nil {
		t.Fatal(err)
	}
	ev.waitIdle(t)
	if strings.Join(res.Agents, ",") != "assistant" || strings.Join(ran, ",") != "assistant" {
		t.Errorf("agents = %v, ran = %v; want only @assistant", res.Agents, ran)
	}
	if n := ev.count(EvNotice); n != 0 {
		t.Errorf("notices = %d, want 0", n)
	}
}

// A create/update call that fails its check never reaches the user: the
// agent gets the reason and can fix the call.
func TestBuilder_PrecheckBeforeCard(t *testing.T) {
	ran := 0
	host := tools.NewFuncHost(tools.FuncTool{
		Tool: tools.Tool{Name: agent.ToolUpdateAgent},
		Fn:   func(context.Context, json.RawMessage) (string, error) { ran++; return "updated", nil },
	})
	var got string
	step := 0
	l := &funcLLM{fn: func(req llm.Request) *llm.Result {
		step++
		if step == 1 {
			return &llm.Result{ToolCalls: []llm.ToolCall{{ID: "c", Type: "function",
				Function: llm.FunctionCall{Name: agent.ToolUpdateAgent, Arguments: `{"handle":"design","model":"z.ai/glm-5.2"}`}}}}
		}
		got = req.Messages[len(req.Messages)-1].Content
		return &llm.Result{Content: "ok"}
	}}
	ev := newEvents()
	svc, err := New(&agent.Runner{LLM: l, Tools: host}, store.NewMem(),
		[]agent.Agent{{Handle: "assistant", Model: "M", UseTools: true, CanBuildAgents: true}}, "assistant", ev)
	if err != nil {
		t.Fatal(err)
	}
	svc.SetPrecheck(func(_ context.Context, by string, call llm.ToolCall) error {
		if by != "assistant" {
			t.Errorf("by = %s", by)
		}
		return errors.New(`model "z.ai/glm-5.2" is not in the list. Did you mean: z-ai/glm-5.2?`)
	})
	svc.Send(MainChannelID, "", "update design")
	ev.waitIdle(t)
	if n := ev.count(EvApproval); n != 0 {
		t.Errorf("approval cards = %d, want 0", n)
	}
	if ran != 0 {
		t.Error("the tool ran")
	}
	if !strings.Contains(got, "Did you mean: z-ai/glm-5.2") || !strings.Contains(got, "Nothing was shown to the user") {
		t.Errorf("tool result = %q", got)
	}
}

func TestCheckInstructions(t *testing.T) {
	if err := CheckInstructions("Review Go code for bugs and style."); err == nil || !strings.Contains(err.Error(), "too short") {
		t.Fatalf("short instructions: %v", err)
	}
	long := "You are @reviewer, a Go code reviewer for the user.\nJob: read the code the user pastes and list bugs first, then style issues.\nRules: only comment; never change files.\nAnswer format: a short list in English."
	if err := CheckInstructions(long); err != nil {
		t.Fatal(err)
	}
}

// fix_issue asks every time (never "always allow") and its card carries
// the server's description of the repair.
func TestFixIssueAsksWithDetail(t *testing.T) {
	ran := 0
	host := tools.NewFuncHost(tools.FuncTool{
		Tool: tools.Tool{Name: agent.ToolFixIssue},
		Fn:   func(context.Context, json.RawMessage) (string, error) { ran++; return "repaired", nil },
	})
	step := 0
	l := &funcLLM{fn: func(req llm.Request) *llm.Result {
		step++
		if step <= 2 {
			return &llm.Result{ToolCalls: []llm.ToolCall{{ID: "c", Type: "function",
				Function: llm.FunctionCall{Name: agent.ToolFixIssue, Arguments: `{"fix":"restore:settings.json"}`}}}}
		}
		return &llm.Result{Content: "done"}
	}}
	ev := newEvents()
	svc, err := New(&agent.Runner{LLM: l, Tools: host}, store.NewMem(),
		[]agent.Agent{{Handle: "assistant", Model: "M", UseTools: true, CanBuildAgents: true}}, "assistant", ev)
	if err != nil {
		t.Fatal(err)
	}
	svc.SetDescribe(func(call llm.ToolCall) string {
		if call.Function.Name == agent.ToolFixIssue {
			return "Put back the last settings.json that worked"
		}
		return ""
	})
	var details []string
	ev.on = func(name string, data any) {
		if req, ok := data.(ApprovalRequest); ok {
			ev.mu.Lock()
			details = append(details, req.Detail)
			ev.mu.Unlock()
			go svc.ResolveApproval(req.ID, true, true) // "always allow" is not kept
		}
	}
	svc.Send(MainChannelID, "", "fix it")
	ev.waitIdle(t)
	if len(details) != 2 || details[0] != "Put back the last settings.json that worked" {
		t.Errorf("cards = %q, want 2 with the detail", details)
	}
	if ran != 2 {
		t.Errorf("ran = %d, want 2", ran)
	}
}
