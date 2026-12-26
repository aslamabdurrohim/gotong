package codeagent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const antigravityOK = `echo changed > made.txt
echo "a note on stdout first"
echo '{"conversation_id":"c1","status":"SUCCESS","response":"Added made.txt.","duration_seconds":3,"num_turns":4,"usage":{}}'`

// agyHome makes a home folder with an optional Antigravity settings file.
func agyHome(t *testing.T, settings string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	if settings != "" {
		dir := filepath.Join(home, ".gemini", "antigravity-cli")
		os.MkdirAll(dir, 0o700)
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(settings), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

func TestAntigravityRunJob(t *testing.T) {
	agyHome(t, `{
  // comments are fine
  "modelProvider": "google", /* and this */
  "permissions": {"allow": ["command(go test)", "read_file(/var/log/app)"]}
}`)
	for _, k := range []string{"GEMINI_API_KEY", "GOOGLE_API_KEY", "OPENROUTER_API_KEY"} {
		t.Setenv(k, "should-not-pass")
	}
	prog, out := fakeCodex(t, antigravityOK)
	task := t.TempDir()
	r, err := Antigravity.Run(context.Background(), Settings{Enabled: true, Command: prog, Model: "gemini-4"}, task, "-add a file")
	if err != nil {
		t.Fatal(err)
	}
	if r.Answer != "Added made.txt." || r.Turns != 4 || r.Failed {
		t.Errorf("result = %+v", r)
	}
	args := strings.Split(strings.TrimSpace(read(t, filepath.Join(out, "args"))), "\n")
	want := []string{"--mode", "accept-edits", "--sandbox", "--output-format", "json", "--model", "gemini-4", "--prompt=-add a file"}
	if strings.Join(args, "|") != strings.Join(want, "|") {
		t.Errorf("args = %q\nwant   %q", args, want)
	}
	env := read(t, filepath.Join(out, "env"))
	for _, k := range []string{"GEMINI_API_KEY=", "GOOGLE_API_KEY=", "OPENROUTER_API_KEY="} {
		if strings.Contains(env, k) {
			t.Errorf("environment has %s", k)
		}
	}
	// Even with AllowShell, Antigravity runs files only.
	if !Antigravity.NoShell {
		t.Error("Antigravity offers commands")
	}
}

func TestAntigravityRefusesLooseSettings(t *testing.T) {
	prog, out := fakeCodex(t, antigravityOK)
	data := t.TempDir()
	task := filepath.Join(data, "worktrees", "t1")
	os.MkdirAll(task, 0o755)
	for _, c := range []struct{ settings, want string }{
		{`{"allowNonWorkspaceAccess": true}`, "allowNonWorkspaceAccess"},
		{`{"toolPermission": "always-proceed"}`, "always-proceed"},
		{`{"permissions": {"allow": ["read_file(*)"]}}`, `"read_file(*)"`},
		{`{"permissions": {"allow": ["command(*)"]}}`, `"command(*)"`},
		{`{"permissions": {"allow": ["unsandboxed(git push)"]}}`, "unsandboxed"},
		{`{"trustedWorkspaces": ["` + data + `"]}`, "trusts the folder"},
		{`{"broken": `, "could not read"},
	} {
		agyHome(t, c.settings)
		os.Remove(filepath.Join(out, "args"))
		_, err := Antigravity.Run(context.Background(), Settings{Enabled: true, Command: prog}, task, "job")
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.settings, err, c.want)
		}
		if _, err := os.Stat(filepath.Join(out, "args")); err == nil {
			t.Errorf("%s: Antigravity ran", c.settings)
		}
	}
	// No settings file: the defaults are fine.
	agyHome(t, "")
	if _, err := Antigravity.Run(context.Background(), Settings{Enabled: true, Command: prog}, task, "job"); err != nil {
		t.Errorf("no settings: %v", err)
	}
}

func TestAntigravityRefusesWorkspaceHooks(t *testing.T) {
	agyHome(t, "")
	prog, _ := fakeCodex(t, antigravityOK)
	for _, f := range []string{".agents/hooks.json", ".agent/mcp_config.json", ".agents/plugins.json", ".gemini/settings.json"} {
		task := t.TempDir()
		os.MkdirAll(filepath.Join(task, filepath.Dir(f)), 0o755)
		os.WriteFile(filepath.Join(task, f), []byte("{}"), 0o644)
		_, err := Antigravity.Run(context.Background(), Settings{Enabled: true, Command: prog}, task, "job")
		if err == nil || !strings.Contains(err.Error(), f) {
			t.Errorf("%s: err = %v", f, err)
		}
	}
	// Rules and skills are only instructions: fine.
	task := t.TempDir()
	os.MkdirAll(filepath.Join(task, ".agents", "rules"), 0o755)
	os.WriteFile(filepath.Join(task, ".agents", "rules", "style.md"), []byte("Use tabs."), 0o644)
	if _, err := Antigravity.Run(context.Background(), Settings{Enabled: true, Command: prog}, task, "job"); err != nil {
		t.Errorf("rules only: %v", err)
	}
}

func TestParseAntigravity(t *testing.T) {
	r, err := parseAntigravity([]byte(`{"status":"ERROR","response":"","error":{"message":"quota reached"},"num_turns":1}`))
	if err != nil || !r.Failed || !strings.Contains(r.Answer, "quota reached") {
		t.Errorf("error envelope: %+v %v", r, err)
	}
	r, _ = parseAntigravity([]byte(`{"status":"ERROR","response":"Half.","error":"stopped by limit"}`))
	if !strings.Contains(r.Answer, "Half.") || !strings.Contains(r.Answer, "stopped by limit") {
		t.Errorf("string error: %+v", r)
	}
	if _, err := parseAntigravity([]byte("authentication required")); err == nil {
		t.Error("plain text parsed")
	}
	if got := string(stripJSONComments([]byte(`{"a":"x//y", // c
"b":1 /* d */}`))); got != "{\"a\":\"x//y\", \n\"b\":1 }" {
		t.Errorf("stripJSONComments = %q", got)
	}
}
