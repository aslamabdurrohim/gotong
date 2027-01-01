package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// scripted returns pre-made results in order and records the requests.
type scripted struct {
	results []*llm.Result
	reqs    []llm.Request
}

func (s *scripted) StreamChat(_ context.Context, req llm.Request, onDelta func(llm.Delta)) (*llm.Result, error) {
	s.reqs = append(s.reqs, req)
	r := s.results[len(s.reqs)-1]
	if onDelta != nil && r.Content != "" {
		onDelta(llm.Delta{Content: r.Content})
	}
	return r, nil
}

func call(id, name, args string) llm.ToolCall {
	return llm.ToolCall{ID: id, Type: "function", Function: llm.FunctionCall{Name: name, Arguments: args}}
}

func echoHost() *tools.FuncHost {
	return tools.NewFuncHost(tools.FuncTool{
		Tool: tools.Tool{Name: "echo"},
		Fn: func(_ context.Context, args json.RawMessage) (string, error) {
			var in struct{ Text string }
			_ = json.Unmarshal(args, &in)
			return "echo:" + in.Text, nil
		},
	})
}

func TestRun_ToolLoop(t *testing.T) {
	llmFake := &scripted{results: []*llm.Result{
		{ToolCalls: []llm.ToolCall{call("c1", "echo", `{"text":"hi"}`), call("c2", "echo", `not json`)}, Usage: llm.Usage{TotalTokens: 10, Cost: 0.01}},
		{Content: "done", Usage: llm.Usage{TotalTokens: 5, Cost: 0.02}},
	}}
	r := &Runner{LLM: llmFake, Tools: echoHost()}

	var seen []string
	out, err := r.Run(context.Background(), Agent{Model: "m", UseTools: true},
		[]llm.Message{{Role: llm.RoleUser, Content: "go"}},
		Hooks{OnToolResult: func(c llm.ToolCall, res tools.Result) { seen = append(seen, c.ID+"="+res.Text) }})
	if err != nil {
		t.Fatal(err)
	}
	if out.Final != "done" || out.Steps != 2 {
		t.Fatalf("final=%q steps=%d", out.Final, out.Steps)
	}
	if out.Usage.TotalTokens != 15 {
		t.Errorf("usage = %+v", out.Usage)
	}
	if len(seen) != 2 || seen[0] != "c1=echo:hi" || !strings.HasPrefix(seen[1], "c2=Invalid arguments") {
		t.Errorf("tool results = %v", seen)
	}
	// Tools must be sent on every request.
	for i, req := range llmFake.reqs {
		if len(req.Tools) != 1 {
			t.Errorf("request %d has %d tools", i, len(req.Tools))
		}
	}
	// Second request: user, assistant(tool_calls), tool, tool.
	second := llmFake.reqs[1].Messages
	if len(second) != 4 || second[2].ToolCallID != "c1" || second[3].ToolCallID != "c2" {
		t.Errorf("second request messages = %+v", second)
	}
}

func TestRun_StepLimit(t *testing.T) {
	loop := &llm.Result{ToolCalls: []llm.ToolCall{call("c", "echo", `{}`)}}
	wrap := &llm.Result{Content: "Echoed twice. Not done: the summary. @reviewer next."}
	fake := &scripted{results: []*llm.Result{loop, loop, wrap}}
	r := &Runner{LLM: fake, Tools: echoHost()}
	out, err := r.Run(context.Background(), Agent{Model: "m", UseTools: true, MaxSteps: 2}, nil, Hooks{})
	if err != nil {
		t.Fatal(err)
	}
	if !out.HitLimit || out.Steps != 2 {
		t.Errorf("hitLimit=%v steps=%d", out.HitLimit, out.Steps)
	}
	// After the limit: one more call that may not use tools, and its text
	// becomes the answer.
	if len(fake.reqs) != 3 || fake.reqs[2].ToolChoice != "none" {
		t.Fatalf("wrap-up request missing: %d requests", len(fake.reqs))
	}
	if last := fake.reqs[2].Messages[len(fake.reqs[2].Messages)-1]; last.Role != llm.RoleUser || !strings.Contains(last.Content, "cannot call tools") {
		t.Errorf("wrap-up prompt = %+v", last)
	}
	if !strings.HasPrefix(out.Final, "Echoed twice.") || !strings.Contains(out.Final, "step limit of 2") {
		t.Errorf("final = %q", out.Final)
	}
}

func TestRun_DeniedTool(t *testing.T) {
	llmFake := &scripted{results: []*llm.Result{
		{ToolCalls: []llm.ToolCall{call("c1", "echo", `{}`)}},
		{Content: "ok"},
	}}
	r := &Runner{LLM: llmFake, Tools: echoHost()}
	_, err := r.Run(context.Background(), Agent{Model: "m", UseTools: true}, nil, Hooks{
		Approve: func(context.Context, llm.ToolCall) (bool, error) { return false, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := llmFake.reqs[1].Messages[1].Content; !strings.Contains(got, "denied") {
		t.Errorf("tool message = %q", got)
	}
}

func TestRun_FallbacksAndAgentInContext(t *testing.T) {
	var seen string
	host := tools.NewFuncHost(tools.FuncTool{
		Tool: tools.Tool{Name: "who"},
		Fn: func(ctx context.Context, _ json.RawMessage) (string, error) {
			seen = AgentFrom(ctx)
			return "ok", nil
		},
	})
	l := &scripted{results: []*llm.Result{
		{ToolCalls: []llm.ToolCall{call("c", "who", `{}`)}},
		{Content: "done", Model: "backup/model"},
	}}
	out, err := (&Runner{LLM: l, Tools: host}).Run(context.Background(),
		Agent{Handle: "me", Model: "main/model", Fallbacks: []string{" backup/model ", "main/model", ""}, UseTools: true}, nil, Hooks{})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(l.reqs[0].Models, ","); got != "main/model,backup/model" {
		t.Errorf("models = %q", got)
	}
	if seen != "me" {
		t.Errorf("agent in tool context = %q", seen)
	}
	if out.Model != "backup/model" {
		t.Errorf("outcome model = %q", out.Model)
	}
	if (Agent{Model: "x"}).models() != nil {
		t.Error("no fallbacks should send no models list")
	}
}

func TestRun_ToolNotOfferedIsRefused(t *testing.T) {
	ran := 0
	host := tools.NewFuncHost(tools.FuncTool{
		Tool: tools.Tool{Name: "echo"},
		Fn:   func(context.Context, json.RawMessage) (string, error) { ran++; return "ran", nil },
	})
	for name, a := range map[string]Agent{
		"tools off": {Model: "m", UseTools: false},
		"never":     {Model: "m", UseTools: true, ToolPolicy: map[string]string{"echo": PolicyDeny}},
		"made up":   {Model: "m", UseTools: true},
	} {
		tool := "echo"
		if name == "made up" {
			tool = "secret_tool"
		}
		llmFake := &scripted{results: []*llm.Result{
			{ToolCalls: []llm.ToolCall{call("c1", tool, `{}`)}},
			{Content: "ok"},
		}}
		approveCalled := false
		var got tools.Result
		_, err := (&Runner{LLM: llmFake, Tools: host}).Run(context.Background(), a,
			[]llm.Message{{Role: llm.RoleUser, Content: "go"}},
			Hooks{
				Approve:      func(context.Context, llm.ToolCall) (bool, error) { approveCalled = true; return true, nil },
				OnToolResult: func(_ llm.ToolCall, r tools.Result) { got = r },
			})
		if err != nil {
			t.Fatal(name, err)
		}
		if ran != 0 || approveCalled || !got.IsError || !strings.Contains(got.Text, "not available") {
			t.Fatalf("%s: ran=%d approve=%v result=%+v", name, ran, approveCalled, got)
		}
	}
}

// A tool that makes its own model call (like read_page) reports the cost
// through the turn, and counts its uses per turn.
func TestRun_ToolUsageAndCounts(t *testing.T) {
	var uses []int
	host := tools.NewFuncHost(tools.FuncTool{
		Tool: tools.Tool{Name: "reader"},
		Fn: func(ctx context.Context, _ json.RawMessage) (string, error) {
			turn := TurnFrom(ctx)
			if turn == nil {
				return "", nil
			}
			uses = append(uses, turn.Use("reader"))
			turn.AddUsage(llm.Usage{TotalTokens: 100, Cost: 0.5})
			return "read", nil
		},
	})
	llmFake := &scripted{results: []*llm.Result{
		{ToolCalls: []llm.ToolCall{call("c1", "reader", `{}`), call("c2", "reader", `{}`)}, Usage: llm.Usage{TotalTokens: 10, Cost: 0.01}},
		{Content: "done", Usage: llm.Usage{TotalTokens: 5, Cost: 0.02}},
	}}
	r := &Runner{LLM: llmFake, Tools: host}
	out, err := r.Run(context.Background(), Agent{Model: "m", UseTools: true}, []llm.Message{{Role: llm.RoleUser, Content: "go"}}, Hooks{})
	if err != nil {
		t.Fatal(err)
	}
	if len(uses) != 2 || uses[0] != 1 || uses[1] != 2 {
		t.Errorf("uses = %v", uses)
	}
	if out.Usage.TotalTokens != 215 || out.Usage.Cost < 1.029 || out.Usage.Cost > 1.031 {
		t.Errorf("usage = %+v", out.Usage)
	}
	// A new turn starts counting again.
	llmFake2 := &scripted{results: []*llm.Result{{ToolCalls: []llm.ToolCall{call("c3", "reader", `{}`)}}, {Content: "ok"}}}
	r.LLM = llmFake2
	uses = nil
	if _, err := r.Run(context.Background(), Agent{Model: "m", UseTools: true}, nil, Hooks{}); err != nil {
		t.Fatal(err)
	}
	if len(uses) != 1 || uses[0] != 1 {
		t.Errorf("second turn uses = %v", uses)
	}
}

func TestCompactOld(t *testing.T) {
	big := strings.Repeat("é", 3000)                             // 6000 bytes, 2-byte characters
	history := []llm.Message{{Role: llm.RoleTool, Content: big}} // from earlier: never touched
	msgs := append([]llm.Message(nil), history...)
	for i := 0; i < 8; i++ {
		msgs = append(msgs,
			llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{call(fmt.Sprint(i), "write", `{"content":"`+big+`"}`)}},
			llm.Message{Role: llm.RoleTool, ToolCallID: fmt.Sprint(i), Content: big})
	}
	out := compactOld(msgs, len(history), 6, 2000)

	if out[0].Content != big {
		t.Error("history was changed")
	}
	// Run messages: pairs 0 and 1 are old, pairs 2–7 keep their results.
	for i := 0; i < 8; i++ {
		as, tool := out[1+2*i], out[2+2*i]
		old := i < 2
		if got := len(tool.Content) < len(big); got != old {
			t.Errorf("pair %d: result cut=%v, want %v", i, got, old)
		}
		if old {
			if !utf8.ValidString(tool.Content) || !strings.Contains(tool.Content, "left out to save space") {
				t.Errorf("pair %d: cut result = %q", i, tool.Content[len(tool.Content)-80:])
			}
			if !json.Valid([]byte(as.ToolCalls[0].Function.Arguments)) || len(as.ToolCalls[0].Function.Arguments) > 100 {
				t.Errorf("pair %d: arguments = %q", i, as.ToolCalls[0].Function.Arguments)
			}
		}
	}
	// msgs itself is not changed.
	if msgs[2].Content != big || len(msgs[1].ToolCalls[0].Function.Arguments) < 6000 {
		t.Error("input slice was modified")
	}
	// Fewer results than keep: nothing to cut.
	if short := compactOld(msgs[:5], 1, 6, 2000); short[2].Content != big {
		t.Error("cut although under the keep count")
	}
}

func TestServerWildcardPolicy(t *testing.T) {
	a := Agent{ToolPolicy: map[string]string{"tasks__*": PolicyAuto, "tasks__delete_task": PolicyAsk, "files__*": PolicyDeny}}
	cases := map[string]string{
		"tasks__add_task":    PolicyAuto, // from the server's setting
		"tasks__new_tool":    PolicyAuto, // a tool added later
		"tasks__delete_task": PolicyAsk,  // its own setting wins
		"files__write_file":  PolicyDeny,
		"mail__send":         PolicyAsk, // no setting: default
		"builtin__remember":  PolicyAsk, // saves to memory: asks by default
		"builtin__read_page": PolicyAuto,
	}
	for tool, want := range cases {
		if got := a.PolicyFor(tool); got != want {
			t.Errorf("%s: %s, want %s", tool, got, want)
		}
	}
	if ServerWildcard("builtin__x") != "" || ServerWildcard("tasks__*") != "" || ServerWildcard("tasks__add") != "tasks__*" {
		t.Error("ServerWildcard")
	}
}

// A tool may declare a longer time limit than the runner's (builds, Claude
// Code); other tools keep the runner's.
func TestRun_ToolOwnTimeout(t *testing.T) {
	wait := func(ctx context.Context, _ json.RawMessage) (string, error) {
		select {
		case <-time.After(150 * time.Millisecond):
			return "finished", nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	h := tools.NewFuncHost(
		tools.FuncTool{Tool: tools.Tool{Name: "long", Timeout: time.Second}, Fn: wait},
		tools.FuncTool{Tool: tools.Tool{Name: "short"}, Fn: wait},
	)
	llmFake := &scripted{results: []*llm.Result{
		{ToolCalls: []llm.ToolCall{call("c1", "long", `{}`), call("c2", "short", `{}`)}},
		{Content: "done"},
	}}
	r := &Runner{LLM: llmFake, Tools: h, ToolTimeout: 50 * time.Millisecond}
	got := map[string]string{}
	_, err := r.Run(context.Background(), Agent{Model: "m", UseTools: true},
		[]llm.Message{{Role: llm.RoleUser, Content: "go"}},
		Hooks{OnToolResult: func(c llm.ToolCall, res tools.Result) { got[c.ID] = res.Text }})
	if err != nil {
		t.Fatal(err)
	}
	if got["c1"] != "finished" {
		t.Errorf("long tool: %q", got["c1"])
	}
	if !strings.Contains(got["c2"], "deadline exceeded") && !strings.Contains(got["c2"], "timed out") {
		t.Errorf("short tool: %q", got["c2"])
	}
}

func TestMeasurePrompt(t *testing.T) {
	msgs := []llm.Message{
		{Role: llm.RoleSystem, Content: strings.Repeat("s", 2000)},
		{Role: llm.RoleUser, Content: strings.Repeat("u", 500)},
	}
	ts := []llm.Tool{{Type: "function", Function: llm.ToolFunction{Name: "a", Description: strings.Repeat("d", 3000), Parameters: json.RawMessage(`{}`)}}}
	p := MeasurePrompt(msgs, ts)
	if p.System < 2000 || p.System > 2100 || p.Chat < 500 || p.Chat > 600 || p.Tools < 3000 || p.NumTools != 1 {
		t.Errorf("sizes = %+v", p)
	}
	if p := MeasurePrompt(msgs[1:], nil); p.System != 0 || p.Tools != 0 || p.Chat == 0 {
		t.Errorf("no system, no tools: %+v", p)
	}
}

func TestRun_ToolGroupsLoadOnDemand(t *testing.T) {
	long := strings.Repeat("a long description ", 60)
	fn := func(name string) func(context.Context, json.RawMessage) (string, error) {
		return func(context.Context, json.RawMessage) (string, error) { return "ran " + name, nil }
	}
	host := tools.NewFuncHost(
		tools.FuncTool{Tool: tools.Tool{Name: "echo"}, Fn: fn("echo")},
		tools.FuncTool{Tool: tools.Tool{Name: "files__read", Description: long, Source: "files"}, Fn: fn("read")},
		tools.FuncTool{Tool: tools.Tool{Name: "files__write", Description: long, Source: "files"}, Fn: fn("write")},
		tools.FuncTool{Tool: tools.Tool{Name: "tiny__ping", Source: "tiny"}, Fn: fn("ping")},
	)
	names := func(req llm.Request) string {
		var out []string
		for _, t := range req.Tools {
			out = append(out, t.Function.Name)
		}
		return strings.Join(out, ",")
	}
	fake := &scripted{results: []*llm.Result{
		{ToolCalls: []llm.ToolCall{call("c1", ToolLoadTools, `{"group":"nope"}`), call("c2", ToolLoadTools, `{"group":"files"}`)}},
		{ToolCalls: []llm.ToolCall{call("c3", "files__read", `{}`), call("c4", ToolLoadTools, `{"group":"files"}`)}},
		{Content: "done"},
	}}
	var seen []string
	out, err := (&Runner{LLM: fake, Tools: host}).Run(context.Background(), Agent{Model: "m", UseTools: true},
		[]llm.Message{{Role: llm.RoleUser, Content: "go"}},
		Hooks{OnToolResult: func(c llm.ToolCall, res tools.Result) { seen = append(seen, c.ID+"="+res.Text) }})
	if err != nil || out.Final != "done" {
		t.Fatalf("final %q, %v", out.Final, err)
	}
	// The big group waits; the small one is sent right away.
	if got := names(fake.reqs[0]); got != "echo,tiny__ping,"+ToolLoadTools {
		t.Errorf("first step tools = %s", got)
	}
	if d := fake.reqs[0].Tools[2].Function.Description; !strings.Contains(d, "- files: read, write") {
		t.Errorf("load_tools description = %q", d)
	}
	if got := names(fake.reqs[1]); got != "echo,tiny__ping,"+ToolLoadTools+",files__read,files__write" {
		t.Errorf("after loading = %s", got)
	}
	if len(seen) != 4 || !strings.Contains(seen[0], `No group named "nope"`) || !strings.Contains(seen[1], "Loaded 2 files tools") ||
		seen[2] != "c3=ran read" || !strings.Contains(seen[3], "already loaded") {
		t.Errorf("results = %v", seen)
	}

	// AllTools sends everything, and there is no load_tools.
	fake = &scripted{results: []*llm.Result{{Content: "ok"}}}
	if _, err := (&Runner{LLM: fake, Tools: host}).Run(context.Background(), Agent{Model: "m", UseTools: true, AllTools: true},
		[]llm.Message{{Role: llm.RoleUser, Content: "go"}}, Hooks{}); err != nil {
		t.Fatal(err)
	}
	if got := names(fake.reqs[0]); got != "echo,files__read,files__write,tiny__ping" {
		t.Errorf("all tools = %s", got)
	}
}

// Built-in tools that can run code, change files or save memory ask first
// by default; the others run on their own. An agent's own setting wins.
func TestDefaultPolicyBuiltins(t *testing.T) {
	for _, tool := range []string{"builtin__run_go", "builtin__claude_code", "builtin__write_file",
		"builtin__edit_file", "builtin__delete_file", "builtin__remember"} {
		if got := DefaultPolicy(tool); got != PolicyAsk {
			t.Errorf("DefaultPolicy(%s) = %s, want ask", tool, got)
		}
	}
	for _, tool := range []string{"builtin__read_lines", "builtin__list_files", "builtin__search_code",
		"builtin__task_diff", "builtin__read_page", "builtin__forget_note"} {
		if got := DefaultPolicy(tool); got != PolicyAuto {
			t.Errorf("DefaultPolicy(%s) = %s, want auto", tool, got)
		}
	}
	a := Agent{ToolPolicy: map[string]string{"builtin__run_go": PolicyAuto}}
	if a.PolicyFor("builtin__run_go") != PolicyAuto || a.PolicyFor("builtin__write_file") != PolicyAsk {
		t.Error("the agent's own policy should win over the default")
	}
}

// update_about_me always asks, and only agents that read About me get it.
func TestPolicyFor_UpdateAboutMe(t *testing.T) {
	a := Agent{Handle: "pa"}
	if p := a.PolicyFor(ToolUpdateAboutMe); p != PolicyAsk || !AlwaysAsk(ToolUpdateAboutMe) {
		t.Errorf("default: %s", p)
	}
	a.ToolPolicy = map[string]string{ToolUpdateAboutMe: PolicyAuto} // "Always allow" can't be saved for it
	if p := a.PolicyFor(ToolUpdateAboutMe); p != PolicyAsk {
		t.Errorf("auto in the policy: %s", p)
	}
	a.ToolPolicy[ToolUpdateAboutMe] = PolicyDeny
	if p := a.PolicyFor(ToolUpdateAboutMe); p != PolicyDeny {
		t.Errorf("denied: %s", p)
	}
	if p := (Agent{SkipAboutMe: true}).PolicyFor(ToolUpdateAboutMe); p != PolicyDeny {
		t.Errorf("switch off: %s", p)
	}
}

// Thinking: the agent's level goes in each request, and a step's thinking
// blocks go back with its tool calls.
func TestRun_ThinkingGoesBackWithToolCalls(t *testing.T) {
	details := json.RawMessage(`[{"type":"reasoning.text","text":"hmm","signature":"s"}]`)
	llmFake := &scripted{results: []*llm.Result{
		{ToolCalls: []llm.ToolCall{call("c1", "echo", `{"text":"hi"}`)}, ReasoningDetails: details},
		{Content: "done", ReasoningDetails: details},
	}}
	r := &Runner{LLM: llmFake, Tools: echoHost()}
	if _, err := r.Run(context.Background(), Agent{Model: "m", UseTools: true, Thinking: "medium"},
		[]llm.Message{{Role: llm.RoleUser, Content: "go"}}, Hooks{}); err != nil {
		t.Fatal(err)
	}
	for i, req := range llmFake.reqs {
		if req.Reasoning == nil || req.Reasoning.Effort != "medium" {
			t.Errorf("request %d reasoning = %+v", i, req.Reasoning)
		}
	}
	second := llmFake.reqs[1].Messages
	if string(second[1].ReasoningDetails) != string(details) {
		t.Errorf("thinking not sent back: %+v", second[1])
	}
	// Off: no reasoning parameter.
	llmFake = &scripted{results: []*llm.Result{{Content: "ok"}}}
	r = &Runner{LLM: llmFake, Tools: echoHost()}
	if _, err := r.Run(context.Background(), Agent{Model: "m"}, []llm.Message{{Role: llm.RoleUser, Content: "go"}}, Hooks{}); err != nil {
		t.Fatal(err)
	}
	if llmFake.reqs[0].Reasoning != nil {
		t.Error("thinking off sent a reasoning parameter")
	}
}

func TestCompactOld_LeavesOutOldToolPictures(t *testing.T) {
	pic := func(n string) llm.Message {
		return llm.Message{Role: llm.RoleUser, Content: ToolPicturesPrefix + "shot:",
			Parts: []llm.ContentPart{{Type: "image_url", ImageURL: &llm.ImageURL{URL: "data:image/png;base64," + n}}}}
	}
	upload := llm.Message{Role: llm.RoleUser, Content: "[@gotong]: the file you opened with read_file:",
		Parts: []llm.ContentPart{{Type: "image_url", ImageURL: &llm.ImageURL{URL: "data:image/png;base64,up"}}}}
	var msgs []llm.Message
	for i := 0; i < 8; i++ {
		msgs = append(msgs,
			llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{call(fmt.Sprint(i), "shot", `{}`)}},
			llm.Message{Role: llm.RoleTool, ToolCallID: fmt.Sprint(i), Content: "ok"},
			pic(fmt.Sprint(i)))
	}
	msgs = append(msgs[:3], append([]llm.Message{upload}, msgs[3:]...)...)
	out := compactOld(msgs, 0, 6, 2000)
	kept := 0
	for _, m := range out {
		if strings.HasPrefix(m.Content, ToolPicturesPrefix) {
			if len(m.Parts) > 0 {
				kept++
			} else if !strings.Contains(m.Content, "left out") {
				t.Errorf("dropped without a note: %q", m.Content)
			}
		}
	}
	if kept != 6 {
		t.Errorf("pictures kept = %d, want the newest 6", kept)
	}
	if len(out[3].Parts) != 1 {
		t.Error("a file opened with read_file was left out")
	}
	if len(msgs[0].Parts) != 0 || len(msgs[2].Parts) != 1 {
		t.Error("msgs itself was changed")
	}
}

// The permission level decides whether a tool asks; a tool that is off
// stays off, and tools that always ask keep asking at Full access.
func TestPolicyFor_AccessLevels(t *testing.T) {
	policy := map[string]string{
		"builtin__web_search": PolicyDeny, // off
		"builtin__run_go":     PolicyAuto, // the user allowed it
		"files__read":         PolicyAuto,
	}
	cases := []struct {
		access, tool, want string
	}{
		{AccessStandard, "builtin__read_page", PolicyAuto}, // default: built-in look-ups run
		{AccessStandard, "builtin__write_file", PolicyAsk}, // default: changes ask
		{AccessStandard, "builtin__run_go", PolicyAuto},    // own setting
		{AccessStandard, "notion__search", PolicyAsk},      // MCP tools ask
		{AccessAsk, "builtin__read_page", PolicyAsk},
		{AccessAsk, "builtin__run_go", PolicyAsk},
		{AccessAsk, "files__read", PolicyAsk},
		{AccessAsk, "builtin__web_search", PolicyDeny},
		{AccessFull, "builtin__write_file", PolicyAuto},
		{AccessFull, "notion__search", PolicyAuto},
		{AccessFull, "builtin__web_search", PolicyDeny},
		{AccessFull, ToolFixIssue, PolicyAsk},
		{AccessFull, ToolCreateRoutine, PolicyAsk},
	}
	for _, c := range cases {
		a := Agent{Access: c.access, ToolPolicy: policy, CanBuildAgents: true}
		if got := a.PolicyFor(c.tool); got != c.want {
			t.Errorf("level %q, %s: got %s, want %s", c.access, c.tool, got, c.want)
		}
	}
	// update_about_me always asks, at every level.
	if got := (Agent{Access: AccessFull}).PolicyFor(ToolUpdateAboutMe); got != PolicyAsk {
		t.Errorf("about me at full access: %s", got)
	}
	// OwnPolicy ignores the level.
	if got := (Agent{Access: AccessFull}).OwnPolicy("notion__search"); got != PolicyAsk {
		t.Errorf("OwnPolicy = %s", got)
	}
	for _, s := range []string{"", "ask", "full"} {
		if !ValidAccess(s) {
			t.Errorf("ValidAccess(%q) = false", s)
		}
	}
	if ValidAccess("auto") {
		t.Error(`ValidAccess("auto") = true`)
	}
}

// A tool that panics (a bug) becomes a tool error the model can read; the
// turn goes on and the server keeps running.
func TestRun_ToolPanicIsAToolError(t *testing.T) {
	host := tools.NewFuncHost(tools.FuncTool{
		Tool: tools.Tool{Name: "broken"},
		Fn: func(context.Context, json.RawMessage) (string, error) {
			var m map[string]int
			m["x"] = 1 // nil map: panics
			return "", nil
		},
	})
	llmFake := &scripted{results: []*llm.Result{
		{ToolCalls: []llm.ToolCall{call("c1", "broken", `{}`)}},
		{Content: "sorry, that tool is broken"},
	}}
	var got tools.Result
	out, err := (&Runner{LLM: llmFake, Tools: host}).Run(context.Background(), Agent{Model: "m", UseTools: true},
		[]llm.Message{{Role: llm.RoleUser, Content: "go"}},
		Hooks{OnToolResult: func(_ llm.ToolCall, r tools.Result) { got = r }})
	if err != nil {
		t.Fatal(err)
	}
	if !got.IsError || !strings.Contains(got.Text, "crashed") || out.Final != "sorry, that tool is broken" {
		t.Fatalf("result=%+v final=%q", got, out.Final)
	}
}
