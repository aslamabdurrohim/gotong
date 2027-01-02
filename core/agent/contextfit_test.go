package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// memSaved is an in-memory SavedResults.
type memSaved struct{ m map[string]string }

func (s *memSaved) Save(_, _, text string) (string, error) {
	if s.m == nil {
		s.m = map[string]string{}
	}
	name := fmt.Sprintf("tr_%012x", len(s.m)+1)
	s.m[name] = text
	return name, nil
}

func (s *memSaved) Read(name string, start, n int) (string, int, error) {
	t, ok := s.m[name]
	if !ok {
		return "", 0, errors.New("not found")
	}
	r := []rune(t)
	if start > len(r) {
		start = len(r)
	}
	end := min(start+n, len(r))
	return string(r[start:end]), len(r), nil
}

// answers is a fake model that gives each result or error in order.
type answers struct {
	results []*llm.Result
	errs    []error
	reqs    []llm.Request
}

func (a *answers) StreamChat(_ context.Context, req llm.Request, _ func(llm.Delta)) (*llm.Result, error) {
	a.reqs = append(a.reqs, req)
	i := len(a.reqs) - 1
	var err error
	if i < len(a.errs) {
		err = a.errs[i]
	}
	if err != nil {
		return nil, err
	}
	return a.results[i], nil
}

func bigHost(text string) *tools.FuncHost {
	return tools.NewFuncHost(tools.FuncTool{
		Tool: tools.Tool{Name: "big"},
		Fn:   func(context.Context, json.RawMessage) (string, error) { return text, nil },
	})
}

func hasTool(ts []llm.Tool, name string) bool {
	for _, t := range ts {
		if t.Function.Name == name {
			return true
		}
	}
	return false
}

func TestRun_BigResultIsSavedAndRead(t *testing.T) {
	big := strings.Repeat("a", 1000) + strings.Repeat("b", 49_000) + "THE END"
	saved := &memSaved{}
	fake := &scripted{results: []*llm.Result{
		{ToolCalls: []llm.ToolCall{call("c1", "big", `{}`)}},
		{ToolCalls: []llm.ToolCall{call("c2", ToolReadSaved, `{"name":"tr_000000000001","start":49000}`)}},
		{Content: "done"},
	}}
	r := &Runner{LLM: fake, Tools: bigHost(big), Saved: saved}
	out, err := r.Run(context.Background(), Agent{Model: "m", UseTools: true},
		[]llm.Message{{Role: llm.RoleUser, Content: "go"}}, Hooks{})
	if err != nil || out.Final != "done" {
		t.Fatalf("out %+v err %v", out, err)
	}
	if saved.m["tr_000000000001"] != big {
		t.Fatal("the whole result should be saved")
	}
	if hasTool(fake.reqs[0].Tools, ToolReadSaved) {
		t.Error("the read tool should wait until something is saved")
	}
	if !hasTool(fake.reqs[1].Tools, ToolReadSaved) {
		t.Error("the read tool should be offered after a save")
	}
	preview := fake.reqs[1].Messages[2].Content
	if len(preview) > 3000 || !strings.HasPrefix(preview, "[This result is long (50007 characters), so it was saved as tr_000000000001") || strings.Contains(preview, "b") && strings.Contains(preview, "THE END") {
		t.Errorf("preview (%d chars): %.300q", len(preview), preview)
	}
	read := fake.reqs[2].Messages[4].Content
	if !strings.HasPrefix(read, "[tr_000000000001, characters 49000 to 50007 of 50007; this is the end]") || !strings.HasSuffix(read, "THE END") {
		t.Errorf("read: %.200q", read)
	}
}

func TestRun_BigResultWithoutStoreIsCut(t *testing.T) {
	fake := &scripted{results: []*llm.Result{
		{ToolCalls: []llm.ToolCall{call("c1", "big", `{}`)}},
		{Content: "done"},
	}}
	r := &Runner{LLM: fake, Tools: bigHost(strings.Repeat("x", 50_000))}
	if _, err := r.Run(context.Background(), Agent{Model: "m", UseTools: true}, []llm.Message{{Role: llm.RoleUser, Content: "go"}}, Hooks{}); err != nil {
		t.Fatal(err)
	}
	got := fake.reqs[1].Messages[2].Content
	if len(got) > SaveOver+200 || !strings.Contains(got, "10000 more characters left out") || hasTool(fake.reqs[1].Tools, ToolReadSaved) {
		t.Errorf("cut result: %d chars, tools %v", len(got), fake.reqs[1].Tools)
	}
}

func TestRun_ReadToolOfferedWhenHistoryNamesOne(t *testing.T) {
	fake := &scripted{results: []*llm.Result{{Content: "ok"}}}
	r := &Runner{LLM: fake, Tools: echoHost(), Saved: &memSaved{}}
	hist := []llm.Message{{Role: llm.RoleAssistant, Content: "I saved it as tr_0123456789ab."}, {Role: llm.RoleUser, Content: "read more"}}
	if _, err := r.Run(context.Background(), Agent{Model: "m", UseTools: true}, hist, Hooks{}); err != nil {
		t.Fatal(err)
	}
	if !hasTool(fake.reqs[0].Tools, ToolReadSaved) {
		t.Error("a name in the history should offer the read tool")
	}
	// Made up by the model without it being offered: refused.
	fake2 := &scripted{results: []*llm.Result{{ToolCalls: []llm.ToolCall{call("c", ToolReadSaved, `{"name":"tr_0123456789ab"}`)}}, {Content: "ok"}}}
	r2 := &Runner{LLM: fake2, Tools: echoHost(), Saved: &memSaved{}}
	if _, err := r2.Run(context.Background(), Agent{Model: "m", UseTools: true}, []llm.Message{{Role: llm.RoleUser, Content: "go"}}, Hooks{}); err != nil {
		t.Fatal(err)
	}
	if got := fake2.reqs[1].Messages[2].Content; !strings.Contains(got, "not available") {
		t.Errorf("not offered: %q", got)
	}
}

func TestFit_DropsOldestHistory(t *testing.T) {
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "system"}}
	for i := range 20 {
		msgs = append(msgs, llm.Message{Role: llm.RoleUser, Content: fmt.Sprintf("old %d ", i) + strings.Repeat("w", 3000)})
	}
	msgs = append(msgs, llm.Message{Role: llm.RoleUser, Content: "latest question"})
	fake := &scripted{results: []*llm.Result{{Content: "ok"}}}
	r := &Runner{LLM: fake, ContextOf: func(m string) int {
		if m == "small" {
			return 8000 // budget 6,400 tokens ≈ 19,000 characters
		}
		return 0
	}}
	if _, err := r.Run(context.Background(), Agent{Model: "small"}, msgs, Hooks{}); err != nil {
		t.Fatal(err)
	}
	sent := fake.reqs[0].Messages
	if est := estimateTokens(sent, nil); est > budgetFor(8000) {
		t.Errorf("still %d tokens", est)
	}
	if sent[0].Content != "system" || sent[len(sent)-1].Content != "latest question" {
		t.Errorf("system prompt and the latest message must stay: %q … %q", sent[0].Content, sent[len(sent)-1].Content)
	}
	if !strings.Contains(sent[1].Content, "older messages of this conversation were left out") {
		t.Errorf("a note should say what was left out: %.80q", sent[1].Content)
	}
	if !strings.HasPrefix(sent[len(sent)-2].Content, "old 19 ") {
		t.Errorf("the newest old messages stay: %.20q", sent[len(sent)-2].Content)
	}

	// Unknown size: nothing is left out.
	fake2 := &scripted{results: []*llm.Result{{Content: "ok"}}}
	r.LLM = fake2
	if _, err := r.Run(context.Background(), Agent{Model: "big-unknown"}, msgs, Hooks{}); err != nil {
		t.Fatal(err)
	}
	if len(fake2.reqs[0].Messages) != len(msgs) {
		t.Errorf("unknown size: %d of %d sent", len(fake2.reqs[0].Messages), len(msgs))
	}
}

func TestFit_NoOrphanToolResults(t *testing.T) {
	msgs := []llm.Message{
		{Role: llm.RoleSystem, Content: "s"},
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{call("a", "echo", "{}")}},
		{Role: llm.RoleTool, ToolCallID: "a", Content: strings.Repeat("r", 9000)},
		{Role: llm.RoleAssistant, Content: strings.Repeat("x", 3000)},
		{Role: llm.RoleUser, Content: "now"},
	}
	out := fitMessages(msgs, len(msgs), nil, 2000)
	for _, m := range out {
		if m.Role == llm.RoleTool {
			t.Errorf("a tool result without its call was kept: %+v", out)
		}
	}
}

func TestRun_OverflowRetriesOnceThenSaysSo(t *testing.T) {
	tooLong := &llm.APIError{Status: 400, Code: "context_length_exceeded", Message: "maximum context length exceeded"}
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "s"}}
	for range 10 {
		msgs = append(msgs, llm.Message{Role: llm.RoleUser, Content: strings.Repeat("w", 3000)})
	}
	msgs = append(msgs, llm.Message{Role: llm.RoleUser, Content: "q"})

	ok := &answers{errs: []error{tooLong}, results: []*llm.Result{nil, {Content: "fits now"}}}
	out, err := (&Runner{LLM: ok}).Run(context.Background(), Agent{Model: "m"}, msgs, Hooks{})
	if err != nil || out.Final != "fits now" || len(ok.reqs) != 2 {
		t.Fatalf("out %+v err %v reqs %d", out, err, len(ok.reqs))
	}
	if a, b := estimateTokens(ok.reqs[0].Messages, nil), estimateTokens(ok.reqs[1].Messages, nil); b > a/2+50 {
		t.Errorf("the retry should be about half: %d then %d", a, b)
	}

	bad := &answers{errs: []error{tooLong, tooLong, tooLong}}
	_, err = (&Runner{LLM: bad}).Run(context.Background(), Agent{Model: "m"}, msgs, Hooks{})
	if !errors.Is(err, ErrTooLong) || len(bad.reqs) != 2 {
		t.Errorf("err %v after %d requests", err, len(bad.reqs))
	}

	// Other errors are not retried here.
	other := &answers{errs: []error{&llm.APIError{Status: 401, Message: "bad key"}}}
	_, err = (&Runner{LLM: other}).Run(context.Background(), Agent{Model: "m"}, msgs, Hooks{})
	if err == nil || errors.Is(err, ErrTooLong) || len(other.reqs) != 1 {
		t.Errorf("err %v after %d requests", err, len(other.reqs))
	}
}

func TestBudgetFor(t *testing.T) {
	for _, c := range [][2]int{{0, 0}, {4096, 3072}, {8000, 6400}, {128_000, 111_616}, {1_000_000, 983_616}} {
		if got := budgetFor(c[0]); got != c[1] {
			t.Errorf("budgetFor(%d) = %d, want %d", c[0], got, c[1])
		}
	}
}
