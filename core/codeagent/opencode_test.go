package codeagent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const opencodeOK = `echo changed > made.txt
echo '{"type":"step_start","timestamp":1,"sessionID":"s","part":{"messageID":"m1"}}'
echo '{"type":"text","timestamp":2,"sessionID":"s","part":{"messageID":"m1","type":"text","text":"Looking."}}'
echo '{"type":"tool_use","timestamp":3,"sessionID":"s","part":{"messageID":"m1","tool":"edit","state":{"status":"completed"}}}'
echo '{"type":"text","timestamp":4,"sessionID":"s","part":{"messageID":"m2","type":"text","text":"Added "}}'
echo '{"type":"text","timestamp":5,"sessionID":"s","part":{"messageID":"m2","type":"text","text":"made.txt."}}'`

func TestOpenCodeRunJob(t *testing.T) {
	for _, k := range []string{"OPENCODE_CONFIG", "OPENCODE_CONFIG_PROJECT_DISABLE", "OPENROUTER_API_KEY"} {
		t.Setenv(k, "should-not-pass")
	}
	t.Setenv("OPENCODE_CONFIG_CONTENT", `{"permissions":[{"action":"*","resource":"*","effect":"allow"}]}`)
	prog, out := fakeCodex(t, opencodeOK)
	task := t.TempDir()
	r, err := OpenCode.Run(context.Background(), Settings{Enabled: true, Command: prog, Model: "anthropic/claude-sonnet-5-5", AllowShell: true}, task, "-add a file")
	if err != nil {
		t.Fatal(err)
	}
	if r.Answer != "Added made.txt." || r.Turns != 1 || r.Failed {
		t.Errorf("result = %+v", r)
	}
	args := strings.Split(strings.TrimSpace(read(t, filepath.Join(out, "args"))), "\n")
	want := []string{"run", "--standalone", "--format", "json", "--archived", "--agent", "build",
		"--model", "anthropic/claude-sonnet-5-5", "Job: -add a file"}
	if strings.Join(args, "|") != strings.Join(want, "|") {
		t.Errorf("args = %q\nwant   %q", args, want)
	}
	env := read(t, filepath.Join(out, "env"))
	for _, k := range []string{"OPENCODE_CONFIG=", "OPENCODE_CONFIG_PROJECT_DISABLE=", "OPENROUTER_API_KEY=", `"effect":"allow"}]}`} {
		if strings.Contains(env, k) {
			t.Errorf("environment has %s", k)
		}
	}
	if !strings.Contains(env, "OPENCODE_DISABLE_PROJECT_CONFIG=1") {
		t.Error("project config not turned off")
	}
}

func TestOpenCodeRules(t *testing.T) {
	var cfg struct {
		Permissions []map[string]string                                  `json:"permissions"`
		Agents      map[string]struct{ Permissions []map[string]string } `json:"agents"`
		Default     string                                               `json:"default_agent"`
	}
	if err := json.Unmarshal([]byte(opencodeConfig), &cfg); err != nil {
		t.Fatal(err)
	}
	// The last matching rule wins: everything not allowed is denied, and
	// outside-folder access is denied after the allows.
	effect := func(rules []map[string]string, action string) string {
		e := "ask"
		for _, r := range rules {
			if r["action"] == action || r["action"] == "*" {
				e = r["effect"]
			}
		}
		return e
	}
	for _, rules := range [][]map[string]string{cfg.Permissions, cfg.Agents["build"].Permissions} {
		for action, want := range map[string]string{
			"read": "allow", "edit": "allow", "grep": "allow",
			"shell": "deny", "bash": "deny", "webfetch": "deny", "websearch": "deny",
			"external_directory": "deny", "subagent": "deny", "some_mcp_tool": "deny",
		} {
			if got := effect(rules, action); got != want {
				t.Errorf("%s = %s, want %s", action, got, want)
			}
		}
	}
	if cfg.Default != "build" {
		t.Errorf("default agent = %q", cfg.Default)
	}
}

func TestOpenCodeRefusesWorkspaceFiles(t *testing.T) {
	prog, _ := fakeCodex(t, opencodeOK)
	for _, f := range []string{"opencode.json", ".opencode/plugins", ".opencode/opencode.jsonc"} {
		task := t.TempDir()
		os.MkdirAll(filepath.Join(task, filepath.Dir(f)), 0o755)
		os.WriteFile(filepath.Join(task, f), []byte("{}"), 0o644)
		_, err := OpenCode.Run(context.Background(), Settings{Enabled: true, Command: prog}, task, "job")
		if err == nil || !strings.Contains(err.Error(), f) {
			t.Errorf("%s: err = %v", f, err)
		}
	}
	task := t.TempDir()
	os.WriteFile(filepath.Join(task, "AGENTS.md"), []byte("Use tabs."), 0o644)
	if _, err := OpenCode.Run(context.Background(), Settings{Enabled: true, Command: prog}, task, "job"); err != nil {
		t.Errorf("instructions only: %v", err)
	}
}

func TestParseOpenCode(t *testing.T) {
	r, err := parseOpenCode([]byte(`{"type":"text","part":{"messageID":"m1","text":"Half."}}
{"type":"error","timestamp":9,"sessionID":"s","error":{"type":"unknown","message":"Provider is not signed in"}}`))
	if err != nil || !r.Failed || !strings.Contains(r.Answer, "Half.") || !strings.Contains(r.Answer, "not signed in") {
		t.Errorf("error event: %+v %v", r, err)
	}
	if _, err := parseOpenCode([]byte("Error: no provider")); err == nil {
		t.Error("plain text parsed")
	}
}
