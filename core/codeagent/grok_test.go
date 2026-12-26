package codeagent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const grokOK = `echo changed > made.txt
echo '{"text":"Added made.txt.","stopReason":"end_turn","sessionId":"s1","requestId":"r1","num_turns":3}'`

// grokHomeDir sets GROK_HOME to a new folder with optional files.
func grokHomeDir(t *testing.T, files map[string]string) string {
	t.Helper()
	h := t.TempDir()
	t.Setenv("GROK_HOME", h)
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(h, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return h
}

func TestGrokRunJob(t *testing.T) {
	grokHomeDir(t, map[string]string{"trusted_folders.toml": "[folders]\n\"/somewhere/else\" = true\n"})
	for _, k := range []string{"XAI_API_KEY", "GROK_FOLDER_TRUST", "OPENROUTER_API_KEY"} {
		t.Setenv(k, "should-not-pass")
	}
	t.Setenv("GROK_TELEMETRY_ENABLED", "true")
	prog, out := fakeCodex(t, grokOK)
	task := t.TempDir()
	r, err := Grok.Run(context.Background(), Settings{Enabled: true, Command: prog, Model: "grok-build"}, task, "-add a file")
	if err != nil {
		t.Fatal(err)
	}
	if r.Answer != "Added made.txt." || r.Turns != 3 || r.Failed {
		t.Errorf("result = %+v", r)
	}
	args := strings.Split(strings.TrimSpace(read(t, filepath.Join(out, "args"))), "\n")
	want := []string{"--output-format", "json", "--no-auto-update", "--sandbox", "strict",
		"--permission-mode", "bypassPermissions",
		"--disallowed-tools", "web_search,web_fetch,image_gen,image_edit,video_gen,image_to_video,run_terminal_cmd",
		"--deny", "MCPTool", "--deny", "WebFetch", "--cwd", task, "--model", "grok-build", "--single=-add a file"}
	if strings.Join(args, "|") != strings.Join(want, "|") {
		t.Errorf("args = %q\nwant   %q", args, want)
	}
	env := read(t, filepath.Join(out, "env"))
	for _, k := range []string{"XAI_API_KEY=", "GROK_FOLDER_TRUST=", "OPENROUTER_API_KEY=", "GROK_TELEMETRY_ENABLED=true"} {
		if strings.Contains(env, k) {
			t.Errorf("environment has %s", k)
		}
	}
	for _, k := range []string{"GROK_TELEMETRY_ENABLED=false", "GROK_TELEMETRY_TRACE_UPLOAD=false"} {
		if !strings.Contains(env, k) {
			t.Errorf("environment lacks %s", k)
		}
	}

	// With the shell choice on, the terminal tool stays (inside the sandbox).
	if _, err := Grok.Run(context.Background(), Settings{Enabled: true, Command: prog, AllowShell: true}, task, "job"); err != nil {
		t.Fatal(err)
	}
	if a := read(t, filepath.Join(out, "args")); strings.Contains(a, "run_terminal_cmd") || !strings.Contains(a, "strict") {
		t.Errorf("shell on: args = %q", a)
	}
}

func TestGrokRefusesTrustedTask(t *testing.T) {
	prog, out := fakeCodex(t, grokOK)
	data := t.TempDir()
	task := filepath.Join(data, "worktrees", "t1")
	os.MkdirAll(task, 0o755)
	for _, c := range []struct {
		files map[string]string
		want  string
	}{
		{map[string]string{"trusted_folders.toml": "[folders]\n\"" + data + "\" = { trusted = true }\n"}, "trusts the folder"},
		{map[string]string{"trusted_folders.toml": "paths = ['" + task + "']\n"}, "trusts the folder"},
		{map[string]string{"config.toml": "[cli]\nauto_update = false\n\n[folder_trust]\nenabled = false\n"}, "folder trust turned off"},
	} {
		grokHomeDir(t, c.files)
		os.Remove(filepath.Join(out, "args"))
		_, err := Grok.Run(context.Background(), Settings{Enabled: true, Command: prog}, task, "job")
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: err = %v, want %q", c.files, err, c.want)
		}
		if _, err := os.Stat(filepath.Join(out, "args")); err == nil {
			t.Errorf("%v: Grok Build ran", c.files)
		}
	}
	// Folder trust on, and a section after it that has enabled = false: fine.
	grokHomeDir(t, map[string]string{"config.toml": "[folder_trust]\nenabled = true\n\n[features]\nenabled = false\n"})
	if _, err := Grok.Run(context.Background(), Settings{Enabled: true, Command: prog}, task, "job"); err != nil {
		t.Errorf("trust on: %v", err)
	}
}

func TestGrokRefusesWorkspaceFiles(t *testing.T) {
	grokHomeDir(t, nil)
	prog, _ := fakeCodex(t, grokOK)
	for _, f := range []string{".grok/config.toml", ".grok/hooks", ".claude/settings.json", ".mcp.json", ".cursor/hooks.json"} {
		task := t.TempDir()
		os.MkdirAll(filepath.Join(task, filepath.Dir(f)), 0o755)
		os.WriteFile(filepath.Join(task, f), []byte("{}"), 0o644)
		_, err := Grok.Run(context.Background(), Settings{Enabled: true, Command: prog}, task, "job")
		if err == nil || !strings.Contains(err.Error(), f) {
			t.Errorf("%s: err = %v", f, err)
		}
	}
	// Instructions and skills are fine.
	task := t.TempDir()
	os.MkdirAll(filepath.Join(task, ".grok", "skills"), 0o755)
	os.WriteFile(filepath.Join(task, "AGENTS.md"), []byte("Use tabs."), 0o644)
	if _, err := Grok.Run(context.Background(), Settings{Enabled: true, Command: prog}, task, "job"); err != nil {
		t.Errorf("instructions only: %v", err)
	}
}

func TestParseGrok(t *testing.T) {
	r, err := parseGrok([]byte(`{"type":"error","message":"Couldn't start session: not signed in"}`))
	if err != nil || !r.Failed || !strings.Contains(r.Answer, "not signed in") {
		t.Errorf("error object: %+v %v", r, err)
	}
	r, _ = parseGrok([]byte(`{"text":"Half done.","stopReason":"max_tokens","num_turns":9}`))
	if !r.Failed || !strings.Contains(r.Answer, "Half done.") || !strings.Contains(r.Answer, "max_tokens") {
		t.Errorf("max_tokens: %+v", r)
	}
	if _, err := parseGrok([]byte("Please run grok login")); err == nil {
		t.Error("plain text parsed")
	}
}
