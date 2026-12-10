package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

func lastMsg(req llm.Request) llm.Message { return req.Messages[len(req.Messages)-1] }

func hasContent(msgs []llm.Message, sub string) bool {
	for _, m := range msgs {
		if strings.Contains(m.Content, sub) {
			return true
		}
	}
	return false
}

func TestLimits_ToldInSystemPrompt(t *testing.T) {
	fake := &scripted{results: []*llm.Result{{Content: "hi"}, {Content: "hi"}}}
	r := &Runner{LLM: fake, Tools: echoHost()}
	hist := []llm.Message{{Role: llm.RoleSystem, Content: "You are dev."}, {Role: llm.RoleUser, Content: "go"}}
	a := Agent{Model: "m", UseTools: true, MaxSteps: 12, MaxCostUSD: 0.1, MaxMinutes: 5}
	if _, err := r.Run(context.Background(), a, hist, Hooks{}); err != nil {
		t.Fatal(err)
	}
	sys := fake.reqs[0].Messages[0].Content
	want := "Limits for this reply: up to 12 steps (one step = one model call), $0.10 and 5 minutes."
	if !strings.HasPrefix(sys, "You are dev.") || !strings.Contains(sys, want) {
		t.Errorf("system prompt = %q", sys)
	}
	if hist[0].Content != "You are dev." {
		t.Errorf("caller's history changed: %q", hist[0].Content)
	}
	// Without tools (one step) the prompt is left alone.
	a.UseTools = false
	if _, err := r.Run(context.Background(), a, hist, Hooks{}); err != nil {
		t.Fatal(err)
	}
	if got := fake.reqs[1].Messages[0].Content; got != "You are dev." {
		t.Errorf("no-tools system prompt = %q", got)
	}
	// Defaults only: steps.
	if got := (Agent{}).LimitsText(); !strings.HasPrefix(got, "Limits for this reply: up to 8 steps (one step = one model call). Plan") {
		t.Errorf("default text = %q", got)
	}
}

func TestLimits_WarnNearStepLimit(t *testing.T) {
	loop := &llm.Result{ToolCalls: []llm.ToolCall{call("c", "echo", `{"text":"x"}`)}}
	fake := &scripted{results: []*llm.Result{loop, {Content: "done"}}}
	r := &Runner{LLM: fake, Tools: echoHost()}
	out, err := r.Run(context.Background(), Agent{Model: "m", UseTools: true, MaxSteps: 3}, nil, Hooks{})
	if err != nil || out.Final != "done" {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	if last := lastMsg(fake.reqs[1]); last.Role != llm.RoleUser || !strings.Contains(last.Content, "2 steps left") {
		t.Errorf("no warning before step 2: %+v", last)
	}
	// The note is for the model only, not part of the saved turn.
	if hasContent(out.Messages, "steps left") {
		t.Error("warning kept in out.Messages")
	}
	// Far from the limit: no note.
	fake = &scripted{results: []*llm.Result{loop, {Content: "done"}}}
	r = &Runner{LLM: fake, Tools: echoHost()}
	if _, err := r.Run(context.Background(), Agent{Model: "m", UseTools: true}, nil, Hooks{}); err != nil {
		t.Fatal(err)
	}
	if hasContent(fake.reqs[1].Messages, "[Gotong]") {
		t.Error("warning with 7 steps left")
	}
}

func TestLimits_Cost(t *testing.T) {
	runs := 0
	host := tools.NewFuncHost(tools.FuncTool{Tool: tools.Tool{Name: "work"},
		Fn: func(context.Context, json.RawMessage) (string, error) { runs++; return fmt.Sprint("ok ", runs), nil }})
	step := func(id string) *llm.Result {
		return &llm.Result{ToolCalls: []llm.ToolCall{call(id, "work", `{}`)}, Usage: llm.Usage{Cost: 0.045}}
	}
	fake := &scripted{results: []*llm.Result{step("a"), step("b"), step("c"), {Content: "Did two things. Left: the third."}}}
	r := &Runner{LLM: fake, Tools: host}
	out, err := r.Run(context.Background(), Agent{Model: "m", UseTools: true, MaxCostUSD: 0.1}, nil, Hooks{})
	if err != nil {
		t.Fatal(err)
	}
	// After step 2 ($0.09) the agent hears it is close; step 3 reaches
	// $0.135, so its tool is not run and the reply wraps up.
	if !hasContent(fake.reqs[2].Messages, "$0.09 of $0.10 used") {
		t.Error("no cost warning before step 3")
	}
	if runs != 2 || out.Steps != 3 || !out.HitLimit || out.Limit != LimitCost {
		t.Fatalf("runs=%d steps=%d limit=%q", runs, out.Steps, out.Limit)
	}
	if !hasContent(fake.reqs[3].Messages, "Not run: the limit") {
		t.Error("the third tool call has no result")
	}
	if !strings.HasPrefix(out.Final, "Did two things.") || !strings.HasSuffix(out.Final, "(Stopped at the cost limit of $0.10 for one reply.)") {
		t.Errorf("final = %q", out.Final)
	}
	if fake.reqs[3].ToolChoice != "none" {
		t.Error("wrap-up may use tools")
	}
}

func TestLimits_CostAnswerInTimeIsKept(t *testing.T) {
	// A final answer is never thrown away for being over the limit.
	fake := &scripted{results: []*llm.Result{{Content: "here", Usage: llm.Usage{Cost: 1}}}}
	out, err := (&Runner{LLM: fake}).Run(context.Background(), Agent{Model: "m", MaxCostUSD: 0.1}, nil, Hooks{})
	if err != nil || out.Final != "here" || out.HitLimit {
		t.Errorf("out=%+v err=%v", out, err)
	}
}

func TestLimits_TimeNotCountingApprovals(t *testing.T) {
	slow := tools.NewFuncHost(tools.FuncTool{Tool: tools.Tool{Name: "slow"},
		Fn: func(context.Context, json.RawMessage) (string, error) {
			time.Sleep(80 * time.Millisecond)
			return "ok", nil
		}})
	step := &llm.Result{ToolCalls: []llm.ToolCall{call("s", "slow", `{}`)}}
	a := Agent{Model: "m", UseTools: true, MaxMinutes: 0.001} // 60 ms

	fake := &scripted{results: []*llm.Result{step, step, {Content: "Slow tool ran once."}}}
	out, err := (&Runner{LLM: fake, Tools: slow}).Run(context.Background(), a, nil, Hooks{})
	if err != nil {
		t.Fatal(err)
	}
	if out.Steps != 1 || out.Limit != LimitTime || !strings.Contains(out.Final, "time limit of") {
		t.Fatalf("steps=%d limit=%q final=%q", out.Steps, out.Limit, out.Final)
	}

	// Waiting 150 ms for the user's approval does not use the agent's time.
	fast := echoHost()
	estep := &llm.Result{ToolCalls: []llm.ToolCall{call("e", "echo", `{}`)}}
	fake = &scripted{results: []*llm.Result{estep, {Content: "done"}}}
	out, err = (&Runner{LLM: fake, Tools: fast}).Run(context.Background(), a, nil, Hooks{
		Approve: func(context.Context, llm.ToolCall) (bool, error) {
			time.Sleep(150 * time.Millisecond)
			return true, nil
		},
	})
	if err != nil || out.HitLimit || out.Final != "done" {
		t.Errorf("approval wait counted: %+v %v", out, err)
	}
}

func TestLimits_RepeatGuard(t *testing.T) {
	same := &llm.Result{ToolCalls: []llm.ToolCall{call("r", "echo", `{"text":"a"}`)}}
	sameReordered := &llm.Result{ToolCalls: []llm.ToolCall{call("r", "echo", `{ "text": "a" }`)}}
	fake := &scripted{results: []*llm.Result{same, sameReordered, same, same, same, {Content: "Read it many times."}}}
	out, err := (&Runner{LLM: fake, Tools: echoHost()}).Run(context.Background(), Agent{Model: "m", UseTools: true, MaxSteps: 20}, nil, Hooks{})
	if err != nil {
		t.Fatal(err)
	}
	if out.Steps != 5 || out.Limit != LimitRepeat {
		t.Fatalf("steps=%d limit=%q", out.Steps, out.Limit)
	}
	// The third same call still ran, with a note.
	if tool := lastMsg(fake.reqs[3]); tool.Role != llm.RoleTool || !strings.HasPrefix(tool.Content, "echo:a") || !strings.Contains(tool.Content, "same input 3 times") {
		t.Errorf("third result = %+v", tool)
	}
	if !strings.HasSuffix(out.Final, "(Stopped because the same tool call kept giving the same result.)") {
		t.Errorf("final = %q", out.Final)
	}
}

func TestLimits_RepeatGuardNewResultsAndOff(t *testing.T) {
	n := 0
	counter := tools.NewFuncHost(tools.FuncTool{Tool: tools.Tool{Name: "count"},
		Fn: func(context.Context, json.RawMessage) (string, error) { n++; return fmt.Sprint(n), nil }})
	step := &llm.Result{ToolCalls: []llm.ToolCall{call("c", "count", `{}`)}}
	fake := &scripted{results: []*llm.Result{step, step, step, step, step, step, {Content: "ok"}}}
	out, err := (&Runner{LLM: fake, Tools: counter}).Run(context.Background(), Agent{Model: "m", UseTools: true, MaxSteps: 20}, nil, Hooks{})
	if err != nil || out.HitLimit || hasContent(fake.reqs[6].Messages, "same input") {
		t.Errorf("a changing result tripped the guard: %+v %v", out, err)
	}

	same := &llm.Result{ToolCalls: []llm.ToolCall{call("r", "echo", `{}`)}}
	fake = &scripted{results: []*llm.Result{same, same, same, same, same, same, {Content: "ok"}}}
	out, err = (&Runner{LLM: fake, Tools: echoHost()}).Run(context.Background(), Agent{Model: "m", UseTools: true, MaxSteps: 20, RepeatLimit: -1}, nil, Hooks{})
	if err != nil || out.HitLimit || out.Final != "ok" {
		t.Errorf("guard off: %+v %v", out, err)
	}
}

const dsml = "<｜DSML｜function_calls><｜DSML｜invoke name=\"read_file\">…"

func TestLimits_ToolCallWrittenAsText(t *testing.T) {
	fake := &scripted{results: []*llm.Result{{Content: dsml}, {Content: "The answer."}}}
	out, err := (&Runner{LLM: fake, Tools: echoHost()}).Run(context.Background(), Agent{Model: "m", UseTools: true}, nil, Hooks{})
	if err != nil || out.Final != "The answer." || out.Steps != 2 {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	if last := lastMsg(fake.reqs[1]); !strings.Contains(last.Content, "tool call written as text") {
		t.Errorf("note = %+v", last)
	}
	// Only once: a second text call is the answer.
	fake = &scripted{results: []*llm.Result{{Content: dsml}, {Content: dsml}}}
	out, _ = (&Runner{LLM: fake, Tools: echoHost()}).Run(context.Background(), Agent{Model: "m", UseTools: true}, nil, Hooks{})
	if out.Steps != 2 || len(fake.reqs) != 2 {
		t.Errorf("retried more than once: steps=%d", out.Steps)
	}
	// Without tools the text is just text.
	fake = &scripted{results: []*llm.Result{{Content: "We talked about <tool_call> tags."}}}
	out, _ = (&Runner{LLM: fake}).Run(context.Background(), Agent{Model: "m"}, nil, Hooks{})
	if out.Steps != 1 {
		t.Errorf("no-tools agent retried")
	}
}

func TestLimits_SummaryFallback(t *testing.T) {
	loop := &llm.Result{ToolCalls: []llm.ToolCall{call("c", "echo", `{"text":"1"}`)}}
	loop2 := &llm.Result{ToolCalls: []llm.ToolCall{call("d", "echo", `{"text":"2"}`)}}

	// The first summary is a tool call written as text; the second try works.
	fake := &scripted{results: []*llm.Result{loop, loop2, {Content: dsml}, {Content: "Did 1 and 2."}}}
	out, _ := (&Runner{LLM: fake, Tools: echoHost()}).Run(context.Background(), Agent{Model: "m", UseTools: true, MaxSteps: 2}, nil, Hooks{})
	if !strings.HasPrefix(out.Final, "Did 1 and 2.") || !strings.Contains(lastMsg(fake.reqs[3]).Content, "Tools are off now") {
		t.Errorf("retry: final=%q", out.Final)
	}

	// Both tries fail: Gotong writes the summary.
	fake = &scripted{results: []*llm.Result{loop, loop2, {Content: dsml}, {ToolCalls: []llm.ToolCall{call("x", "echo", `{}`)}}}}
	out, _ = (&Runner{LLM: fake, Tools: echoHost()}).Run(context.Background(), Agent{Model: "m", UseTools: true, MaxSteps: 2}, nil, Hooks{})
	want := "I stopped before I could finish, and I could not write a summary. Tools I used: echo ×2.\n\n(Stopped at the step limit of 2.)"
	if out.Final != want || out.Limit != LimitSteps {
		t.Errorf("fallback: %q", out.Final)
	}
}

func TestLimitHelpers(t *testing.T) {
	if canonicalJSON(`{"b":1,"a":[1, 2]}`) != canonicalJSON(`{ "a":[1,2], "b":1 }`) {
		t.Error("canonicalJSON order")
	}
	for in, want := range map[float64]string{0.1: "0.10", 0.25: "0.25", 1: "1", 0.005: "0.005", 2.5: "2.50"} {
		if got := money(in); got != want {
			t.Errorf("money(%v) = %q, want %q", in, got, want)
		}
	}
	if minutes(1) != "1 minute" || minutes(2.5) != "2.5 minutes" || minutes(10) != "10 minutes" {
		t.Error("minutes")
	}
	for _, s := range []string{dsml, "<tool_call>{}</tool_call>", "<function_calls><invoke name=x>"} {
		if !LooksLikeToolCallText(s) {
			t.Errorf("missed %q", s)
		}
	}
	if LooksLikeToolCallText("All tests pass. Next: @reviewer.") {
		t.Error("false positive")
	}
}

func TestLimits_AnswerInLastStepCountsAsLimit(t *testing.T) {
	loop := &llm.Result{ToolCalls: []llm.ToolCall{call("c", "echo", `{"text":"x"}`)}}
	fake := &scripted{results: []*llm.Result{loop, {Content: "Done A. Left: B."}}}
	out, err := (&Runner{LLM: fake, Tools: echoHost()}).Run(context.Background(), Agent{Model: "m", UseTools: true, MaxSteps: 2}, nil, Hooks{})
	if err != nil || !out.HitLimit || out.Limit != LimitSteps || out.Final != "Done A. Left: B.\n\n(Stopped at the step limit of 2.)" {
		t.Errorf("out=%+v err=%v", out, err)
	}
	if len(fake.reqs) != 2 {
		t.Errorf("extra wrap-up call: %d requests", len(fake.reqs))
	}
	// An answer before the last step is a normal answer.
	fake = &scripted{results: []*llm.Result{loop, {Content: "All done."}}}
	out, _ = (&Runner{LLM: fake, Tools: echoHost()}).Run(context.Background(), Agent{Model: "m", UseTools: true, MaxSteps: 3}, nil, Hooks{})
	if out.HitLimit || out.Final != "All done." {
		t.Errorf("early answer: %+v", out)
	}
}

func TestEmptyReplyGetsOneMoreTry(t *testing.T) {
	// Empty, then an answer: the model was asked once more.
	fake := &scripted{results: []*llm.Result{{Content: "  "}, {Content: "42"}}}
	out, err := (&Runner{LLM: fake, Tools: echoHost()}).Run(context.Background(), Agent{Model: "m", UseTools: true}, nil, Hooks{})
	if err != nil || out.Final != "42" || len(fake.reqs) != 2 || lastMsg(fake.reqs[1]).Content != emptyNote {
		t.Fatalf("out=%+v err=%v reqs=%d", out, err, len(fake.reqs))
	}
	// Empty twice: only one more try, the run ends with no text (the service shows a notice).
	fake = &scripted{results: []*llm.Result{{Content: ""}, {Content: ""}, {Content: "never asked"}}}
	out, err = (&Runner{LLM: fake}).Run(context.Background(), Agent{Model: "m"}, nil, Hooks{})
	if err != nil || out.Final != "" || len(fake.reqs) != 2 {
		t.Fatalf("twice empty: out=%+v err=%v reqs=%d", out, err, len(fake.reqs))
	}
	// With a step limit of 1 there is no step left for another try.
	fake = &scripted{results: []*llm.Result{{Content: ""}, {Content: "x"}}}
	out, _ = (&Runner{LLM: fake}).Run(context.Background(), Agent{Model: "m", MaxSteps: 1}, nil, Hooks{})
	if len(fake.reqs) != 1 {
		t.Errorf("step limit 1: %d requests", len(fake.reqs))
	}
}
