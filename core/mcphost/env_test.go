package mcphost

import (
	"slices"
	"testing"
)

func TestChildEnv_DropsGotongSecrets(t *testing.T) {
	parent := []string{"PATH=/usr/bin", "OPENROUTER_API_KEY=sk-or-secret", "TAVILY_API_KEY=tvly-secret", "GOTONG_TOKEN=gts_secret", "HOME=/home/a"}
	got := ChildEnv(parent, map[string]string{"GITHUB_TOKEN": "x"})
	for _, kv := range got {
		if kv == "OPENROUTER_API_KEY=sk-or-secret" || kv == "TAVILY_API_KEY=tvly-secret" || kv == "GOTONG_TOKEN=gts_secret" {
			t.Fatalf("secret passed to MCP server: %v", got)
		}
	}
	for _, want := range []string{"PATH=/usr/bin", "HOME=/home/a", "GITHUB_TOKEN=x"} {
		if !slices.Contains(got, want) {
			t.Fatalf("missing %s in %v", want, got)
		}
	}
	// A server that is meant to have the key gets it from its own settings.
	got = ChildEnv(parent, map[string]string{"TAVILY_API_KEY": "own"})
	if !slices.Contains(got, "TAVILY_API_KEY=own") {
		t.Fatalf("own setting dropped: %v", got)
	}
}
