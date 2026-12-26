package codeagent

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeCodex writes a script that acts like `codex exec --json`: it saves
// its arguments, environment and standard input, edits a file and prints
// JSON lines.
func fakeCodex(t *testing.T, body string) (string, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "codex")
	script := "#!/bin/sh\n" +
		`if [ "$1" = "--version" ]; then echo "codex-cli 9.9.9"; exit 0; fi` + "\n" +
		`printf '%s\n' "$@" > "` + dir + `/args"` + "\n" +
		`env > "` + dir + `/env"` + "\n" +
		`cat > "` + dir + `/stdin"` + "\n" +
		body + "\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, dir
}

const codexOK = `echo changed > made.txt
echo '{"type":"thread.started","thread_id":"t1"}'
echo '{"type":"turn.started"}'
echo '{"type":"item.completed","item":{"id":"1","type":"command_execution","command":"ls"}}'
echo '{"type":"item.completed","item":{"id":"2","type":"agent_message","text":"Added made.txt."}}'
echo '{"type":"turn.completed","usage":{"input_tokens":10,"output_tokens":2}}'`

func TestCodexRunJob(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	t.Setenv("OPENAI_API_KEY", "sk-should-not-pass")
	t.Setenv("CODEX_API_KEY", "should-not-pass")
	t.Setenv("OPENROUTER_API_KEY", "should-not-pass")
	prog, out := fakeCodex(t, codexOK)
	data := t.TempDir()
	task := filepath.Join(data, "worktrees", "t1")
	if err := os.MkdirAll(task, 0o755); err != nil {
		t.Fatal(err)
	}

	r, err := Codex.Run(context.Background(), Settings{Enabled: true, Command: prog, Model: "gpt-5-codex"}, task, "-add a file", data)
	if err != nil {
		t.Fatal(err)
	}
	if r.Answer != "Added made.txt." || r.Turns != 2 || r.Failed {
		t.Errorf("result = %+v", r)
	}
	if read(t, filepath.Join(task, "made.txt")) != "changed\n" {
		t.Error("the program did not run in the task's folder")
	}
	if got := read(t, filepath.Join(out, "stdin")); got != "-add a file" {
		t.Errorf("stdin = %q (the job goes in on stdin)", got)
	}
	args := strings.Split(strings.TrimSpace(read(t, filepath.Join(out, "args"))), "\n")
	want := []string{"exec", "-p", "gotong", "--ephemeral", "--ignore-rules", "--web-search", "disabled", "--json", "-m", "gpt-5-codex", "-"}
	if strings.Join(args, " ") != strings.Join(want, " ") {
		t.Errorf("args = %q\nwant   %q", args, want)
	}
	env := read(t, filepath.Join(out, "env"))
	for _, k := range []string{"OPENAI_API_KEY=", "CODEX_API_KEY=", "OPENROUTER_API_KEY="} {
		if strings.Contains(env, k) {
			t.Errorf("environment has %s", k)
		}
	}

	// The profile: the data folder and Codex's sign-in are unreadable, the
	// task's folder is writable, web search is off.
	prof := read(t, filepath.Join(home, "gotong.config.toml"))
	for _, want := range []string{
		`default_permissions = "gotong"`,
		`web_search = "disabled"`,
		`[permissions.gotong.filesystem]`,
		`":root" = "read"`,
		tomlString(filepath.Clean(data)) + ` = "none"`,
		tomlString(filepath.Join(home, "auth.json")) + ` = "none"`,
		`":project_roots" = "write"`,
	} {
		if !strings.Contains(prof, want) {
			t.Errorf("profile has no %s:\n%s", want, prof)
		}
	}
	if strings.Contains(prof, tomlString(task)+` = "none"`) {
		t.Errorf("profile denies the task's own folder:\n%s", prof)
	}
}

func TestCodexRefusesTrustedFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	prog, out := fakeCodex(t, codexOK)
	data := t.TempDir()
	task := filepath.Join(data, "worktrees", "t1")
	os.MkdirAll(task, 0o755)
	cfg := "model = \"gpt-5\"\n\n[projects.\"/somewhere/else\"]\ntrust_level = \"trusted\"\n\n" +
		"[projects." + tomlString(data) + "]\ntrust_level = \"trusted\"\n"
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Codex.Run(context.Background(), Settings{Enabled: true, Command: prog}, task, "job", data)
	if err == nil || !strings.Contains(err.Error(), "trusts the folder") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "args")); err == nil {
		t.Error("Codex ran for a trusted folder")
	}
	// Untrusted (or another folder trusted): it runs.
	cfg = "[projects." + tomlString(data) + "]\ntrust_level = \"untrusted\"\n[projects.\"/somewhere/else\"]\ntrust_level = \"trusted\"\n"
	os.WriteFile(filepath.Join(home, "config.toml"), []byte(cfg), 0o600)
	if _, err := Codex.Run(context.Background(), Settings{Enabled: true, Command: prog}, task, "job", data); err != nil {
		t.Fatalf("untrusted: %v", err)
	}
}

func TestParseCodex(t *testing.T) {
	r, err := parseCodex([]byte(`{"type":"thread.started","thread_id":"t"}
{"type":"item.completed","item":{"id":"1","type":"agent_message","text":"Half done."}}
{"type":"turn.failed","error":{"message":"usage limit reached"}}
`))
	if err != nil || !r.Failed || !strings.Contains(r.Answer, "Half done.") || !strings.Contains(r.Answer, "usage limit reached") {
		t.Errorf("failed turn: %+v %v", r, err)
	}
	if _, err := parseCodex([]byte("Error: Not logged in")); err == nil {
		t.Error("plain text parsed as an answer")
	}
}

func TestCodexOffAndErrors(t *testing.T) {
	if _, err := Codex.Run(context.Background(), Settings{}, t.TempDir(), "x"); err == nil || !strings.Contains(err.Error(), "Codex is turned off") {
		t.Errorf("off: %v", err)
	}
	t.Setenv("CODEX_HOME", t.TempDir())
	prog, _ := fakeCodex(t, `echo "Error: Not logged in. Run codex login" >&2; exit 1`)
	_, err := Codex.Run(context.Background(), Settings{Enabled: true, Command: prog}, t.TempDir(), "x")
	if err == nil || !strings.Contains(err.Error(), "Codex failed") || !strings.Contains(err.Error(), "Not logged in") {
		t.Errorf("not signed in: %v", err)
	}
	if v, err := Codex.Version(context.Background(), prog); err != nil || v != "codex-cli 9.9.9" {
		t.Errorf("version = %q, %v", v, err)
	}
	if _, ok := ProviderByID("codex"); !ok {
		t.Error("codex is not a provider")
	}
	if Codex.ToolName() != "codex" || Claude.ToolName() != "claude_code" {
		t.Error("tool names")
	}
}

func TestTOMLString(t *testing.T) {
	if got := tomlString(`/a "b"\c` + "\n"); got != `"/a \"b\"\\c\u000A"` {
		t.Errorf("tomlString = %s", got)
	}
}

// With the real codex program (CODEX_SANDBOX_TEST=1), Gotong's profile is
// checked in Codex's own sandbox: the data folder is unreadable, the task
// is writable, nothing outside it is.
func TestCodexProfileInRealSandbox(t *testing.T) {
	if os.Getenv("CODEX_SANDBOX_TEST") != "1" {
		t.Skip("set CODEX_SANDBOX_TEST=1 to run with the real codex")
	}
	codex, err := exec.LookPath("codex")
	if err != nil {
		t.Skip("codex not installed")
	}
	base, _ := os.UserHomeDir()
	root, err := os.MkdirTemp(base, "gotong-codex-test-") // not under /tmp: Codex wants its home elsewhere
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	home := filepath.Join(root, "codexhome")
	data := filepath.Join(root, "data")
	task := filepath.Join(data, "worktrees", "t1")
	os.MkdirAll(task, 0o755)
	os.MkdirAll(home, 0o700)
	os.WriteFile(filepath.Join(data, "secrets.json"), []byte("TOPSECRET"), 0o600)
	os.WriteFile(filepath.Join(home, "auth.json"), []byte("TOKEN"), 0o600)
	if err := writeCodexProfile(home, task, []string{data}); err != nil {
		t.Fatal(err)
	}
	exec.Command("git", "-C", task, "init", "-q").Run()
	cmd := exec.Command(codex, "sandbox", "-p", "gotong", "--", "sh", "-c",
		`cat "$1" 2>/dev/null && echo READ_SECRET; cat "$2" 2>/dev/null && echo READ_AUTH; echo hi > in.txt && echo WROTE_TASK; echo x > "$3" 2>/dev/null && echo WROTE_OUTSIDE`,
		"sh", filepath.Join(data, "secrets.json"), filepath.Join(home, "auth.json"), filepath.Join(data, "x.txt"))
	cmd.Dir = task
	cmd.Env = append(os.Environ(), "CODEX_HOME="+home)
	out, _ := cmd.CombinedOutput()
	got := string(out)
	if !strings.Contains(got, "WROTE_TASK") || strings.Contains(got, "READ_SECRET") || strings.Contains(got, "READ_AUTH") || strings.Contains(got, "WROTE_OUTSIDE") {
		t.Errorf("sandbox output:\n%s", got)
	}
}
