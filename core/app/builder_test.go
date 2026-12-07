package app

import (
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

func TestMCPPolicy(t *testing.T) {
	all := []tools.Tool{{Name: "files__read"}, {Name: "files__write"}, {Name: "git__push"}}
	cur := map[string]string{"files__write": agent.PolicyAuto, "builtin__web_search": agent.PolicyDeny}
	got, err := mcpPolicy(all, cur, []string{"files__read", "files__write"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"files__read":         agent.PolicyAsk,  // wanted: asks first
		"files__write":        agent.PolicyAuto, // the user's own earlier choice stays
		"git__push":           agent.PolicyDeny, // not wanted: never
		"builtin__web_search": agent.PolicyDeny, // built-in settings kept
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
	if _, err := mcpPolicy(all, nil, []string{"shell__run"}); err == nil {
		t.Error("an invented tool was accepted")
	}
}

func TestFilterAndFormatModels(t *testing.T) {
	ms := []ModelOption{
		{ID: "openai/gpt-4o", Name: "GPT-4o", PromptPerM: 2.5, CompletionPerM: 10, ContextLength: 128000},
		{ID: "openai/gpt-4o-mini", Name: "GPT-4o mini", PromptPerM: 0.15, CompletionPerM: 0.6, ContextLength: 128000},
		{ID: "x/free", Name: "Free one", ContextLength: 8000},
		{ID: "local/llama3", Name: "llama3"},
	}
	max := 1.0
	got := filterModels(ms, "GPT 4o", &max, 100000)
	if len(got) != 1 || got[0].ID != "openai/gpt-4o-mini" {
		t.Fatalf("filter = %+v", got)
	}
	all := filterModels(ms, "", nil, 0)
	var order []string
	for _, m := range all {
		order = append(order, m.ID)
	}
	if strings.Join(order, ",") != "openai/gpt-4o-mini,openai/gpt-4o,local/llama3,x/free" {
		t.Errorf("order = %v, want paid cheapest first, then local, then free", order)
	}
	out := formatModels(all, 2)
	for _, w := range []string{"4 models match", "showing 2", "gpt-4o-mini"} {
		if !strings.Contains(out, w) {
			t.Errorf("output lacks %q:\n%s", w, out)
		}
	}
	if !strings.Contains(formatModels(all, 10), "free (often rate-limited") {
		t.Error("free model not marked")
	}
	if !strings.Contains(formatModels(all, 0), "local (no API cost)") {
		t.Error("local model not marked")
	}
	if !strings.Contains(formatModels(nil, 0), "No models match") {
		t.Error("empty result text")
	}
}
