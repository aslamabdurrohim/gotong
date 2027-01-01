package codeagent

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fakeClaude writes a shell script that acts like `claude -p`: it saves its
// arguments, environment and standard input next to it, edits a file in its
// working folder and prints the JSON result.
func fakeClaude(t *testing.T, body string) (string, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "claude")
	script := "#!/bin/sh\n" +
		`if [ "$1" = "--version" ]; then echo "9.9.9 (Claude Code)"; exit 0; fi` + "\n" +
		`printf '%s\n' "$@" > "` + dir + `/args"` + "\n" +
		`env > "` + dir + `/env"` + "\n" +
		`cat > "` + dir + `/stdin"` + "\n" +
		body + "\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, dir
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRunJob(t *testing.T) {
	cmd, log := fakeClaude(t, `echo hi > hello.txt
echo '{"type":"result","subtype":"success","is_error":false,"num_turns":4,"result":"Added hello.txt."}'`)
	work := t.TempDir()
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-test")
	t.Setenv("OPENROUTER_API_KEY", "sk-or-test")
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("GOTONG_TOKEN", "gts_test") // gotong-cli's device token

	r, err := Run(context.Background(), Settings{Enabled: true, Command: cmd}, work, "--add a hello file")
	if err != nil {
		t.Fatal(err)
	}
	if r.Answer != "Added hello.txt." || r.Turns != 4 || r.Failed {
		t.Errorf("result %+v", r)
	}
	if _, err := os.Stat(filepath.Join(work, "hello.txt")); err != nil {
		t.Errorf("not run in the task's folder: %v", err)
	}
	if got := read(t, filepath.Join(log, "stdin")); got != "--add a hello file" {
		t.Errorf("job on stdin = %q", got)
	}
	args := read(t, filepath.Join(log, "args"))
	for _, want := range []string{"-p", "json", "acceptEdits", "Read(./**),Glob,Grep,LS,Edit(./**)",
		// The folder's own .claude/settings.json and .mcp.json are not used.
		"--setting-sources\nuser", "--strict-mcp-config", "--no-session-persistence"} {
		if !strings.Contains(args, want+"\n") {
			t.Errorf("args lack %q:\n%s", want, args)
		}
	}
	env := read(t, filepath.Join(log, "env"))
	for _, k := range []string{"ANTHROPIC_API_KEY", "OPENROUTER_API_KEY", "CLAUDECODE", "GOTONG_TOKEN"} {
		if strings.Contains(env, k+"=") {
			t.Errorf("%s reached Claude Code", k)
		}
	}
}

func TestShellOnlyWhenAllowed(t *testing.T) {
	a := strings.Join(Args(Settings{AllowShell: true}), " ")
	if !strings.Contains(a, "Edit(./**),Bash") || strings.Contains(a, "WebSearch,Bash") {
		t.Errorf("shell allowed: %s", a)
	}
	a = strings.Join(Args(Settings{}), " ")
	if strings.Contains(a, "Edit(./**),Bash") || !strings.Contains(a, "WebSearch,Bash") {
		t.Errorf("shell not allowed: %s", a)
	}
}

// File tools are limited to the task's folder (a bare "Read" would allow
// every path), and private folders are denied, Gotong's data folder too.
func TestFileToolsStayInFolder(t *testing.T) {
	args := Args(Settings{}, "/Users/me/Library/Application Support/Gotong Server", "relative/skipped", "")
	allowed, denied := "", ""
	for i, a := range args {
		switch a {
		case "--allowedTools":
			allowed = args[i+1]
		case "--disallowedTools":
			denied = args[i+1]
		}
	}
	for _, tool := range strings.Split(allowed, ",") {
		if tool == "Read" || tool == "Edit" || tool == "Write" || tool == "MultiEdit" {
			t.Errorf("bare %s allows every path: %s", tool, allowed)
		}
	}
	home, _ := os.UserHomeDir()
	for _, want := range []string{"Read(/" + home + "/.ssh/**)", "Edit(/" + home + "/.claude/**)", "Read(/" + home + "/.gotong/**)",
		"Read(//Users/me/Library/Application?Support/Gotong?Server/**)", "Edit(//Users/me/Library/Application?Support/Gotong?Server/**)"} {
		if !strings.Contains(","+denied+",", ","+want+",") {
			t.Errorf("denied lacks %s: %s", want, denied)
		}
	}
	if strings.Contains(denied, " ") || strings.Contains(denied, "relative") {
		t.Errorf("denied = %s", denied)
	}
}

// A task's folder is inside Gotong's data folder (data/worktrees/…): the
// data folder is denied around it, never the task itself.
func TestPrivateFolderAroundTheTask(t *testing.T) {
	// realPath: on a Mac the temp folder (/var/…) is itself a link.
	data := filepath.Join(realPath(t.TempDir()), "Gotong Server")
	task := filepath.Join(data, "worktrees", "proj", "task-1")
	for _, d := range []string{task, filepath.Join(data, "worktrees", "proj", "task-2"), filepath.Join(data, "worktrees", "other"), filepath.Join(data, "backups")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(data, "secrets.json"), []byte("{}"), 0o600)
	var denied string
	args := ArgsIn(Settings{}, task, data)
	for i, a := range args {
		if a == "--disallowedTools" {
			denied = "," + args[i+1] + ","
		}
	}
	d := rulePath(data)
	for _, want := range []string{d + "/secrets.json", d + "/backups/**", d + "/worktrees/other/**",
		d + "/worktrees/proj/task-2/**"} {
		if !strings.Contains(denied, ",Read("+want+"),") || !strings.Contains(denied, ",Edit("+want+"),") {
			t.Errorf("denied lacks %s:\n%s", want, denied)
		}
	}
	checkTaskOpen(t, privateRules(data, task), task)
	// A task folder outside: the data folder is denied whole.
	if r := privateRules(data, realPath(t.TempDir())); len(r) != 1 || r[0] != d+"/**" {
		t.Errorf("outside: %v", r)
	}
}

// On a Mac /tmp is a link to /private/tmp: the data folder and the task
// folder can be spelled with and without the link. The task must still be
// left open, and the rules must cover both spellings.
func TestPrivateFolderThroughALink(t *testing.T) {
	base := realPath(t.TempDir())
	real := filepath.Join(base, "private", "tmp")
	task := filepath.Join(real, "data", "worktrees", "task-1")
	if err := os.MkdirAll(task, 0o700); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(real, "data", "backups"), 0o700)
	link := filepath.Join(base, "tmp")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("no links here:", err)
	}
	for _, c := range []struct{ name, data, cwd string }{
		{"data via link", filepath.Join(link, "data"), task},
		{"task via link", filepath.Join(real, "data"), filepath.Join(link, "data", "worktrees", "task-1")},
	} {
		rules := privateRules(c.data, c.cwd)
		all := "," + strings.Join(rules, ",") + ","
		for _, d := range []string{rulePath(filepath.Join(real, "data")), rulePath(filepath.Clean(c.data))} {
			if strings.Contains(all, ","+d+"/**,") {
				t.Errorf("%s: the whole data folder is denied: %v", c.name, rules)
			}
			for _, want := range []string{d + "/backups", d + "/backups/**"} {
				if !strings.Contains(all, ","+want+",") {
					t.Errorf("%s: lacks %s: %v", c.name, want, rules)
				}
			}
		}
		checkTaskOpen(t, rules, task)
	}
}

// checkTaskOpen fails when a rule could deny the task folder. Claude Code
// reads rules like .gitignore: a rule that matches the task folder or a
// folder above it (also with "*") denies everything in the task.
func checkTaskOpen(t *testing.T, rules []string, task string) {
	t.Helper()
	tp := rulePath(task)
	for _, r := range rules {
		if strings.HasSuffix(r, "/*") || r == tp || strings.HasPrefix(tp+"/", strings.TrimSuffix(r, "**")) {
			t.Errorf("rule %s can deny the task folder %s", r, tp)
		}
	}
}

func TestRunOffAndErrors(t *testing.T) {
	if _, err := Run(context.Background(), Settings{}, t.TempDir(), "x"); err != ErrOff {
		t.Errorf("off: %v", err)
	}
	if _, err := Run(context.Background(), Settings{Enabled: true, Command: "/no/such/claude"}, t.TempDir(), "x"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("missing program: %v", err)
	}
	cmd, _ := fakeClaude(t, `echo "Invalid API key · Please run /login" >&2; exit 1`)
	_, err := Run(context.Background(), Settings{Enabled: true, Command: cmd}, t.TempDir(), "x")
	if err == nil || !strings.Contains(err.Error(), "/login") {
		t.Errorf("claude's own error should reach the agent: %v", err)
	}
	if _, err := Run(context.Background(), Settings{Enabled: true, Command: cmd}, t.TempDir(), "  "); err == nil {
		t.Error("empty job accepted")
	}
	if _, err := Run(context.Background(), Settings{Enabled: true, Command: cmd}, t.TempDir(), strings.Repeat("x", MaxPrompt+1)); err == nil {
		t.Error("long job accepted")
	}
}

func TestRunFailedJob(t *testing.T) {
	cmd, _ := fakeClaude(t, `echo '[{"type":"system"},{"type":"result","subtype":"error_max_turns","is_error":true,"num_turns":30,"result":""}]'`)
	r, err := Run(context.Background(), Settings{Enabled: true, Command: cmd}, t.TempDir(), "x")
	if err != nil {
		t.Fatal(err)
	}
	if !r.Failed || r.Answer != "(stopped: error_max_turns)" || r.Turns != 30 {
		t.Errorf("result %+v", r)
	}
}

func TestTimeLimit(t *testing.T) {
	cmd, _ := fakeClaude(t, `sleep 30`)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := Run(ctx, Settings{Enabled: true, Command: cmd}, t.TempDir(), "x")
	if err == nil || time.Since(start) > 15*time.Second {
		t.Errorf("not stopped: %v after %s", err, time.Since(start))
	}
}

func TestSettings(t *testing.T) {
	s, err := Settings{}.Normal()
	if err != nil || s.Command != "claude" || s.Minutes != DefaultMinutes {
		t.Errorf("defaults %+v %v", s, err)
	}
	if _, err := (Settings{Minutes: MaxMinutes + 1}).Normal(); err == nil {
		t.Error("too long accepted")
	}
	if _, err := (Settings{Command: "claude\n--x"}).Normal(); err == nil {
		t.Error("line break accepted")
	}
	if (Settings{Minutes: 5}).Timeout() != 5*time.Minute {
		t.Error("timeout")
	}
}

func TestVersion(t *testing.T) {
	cmd, _ := fakeClaude(t, ``)
	v, err := Version(context.Background(), cmd)
	if err != nil || v != "9.9.9 (Claude Code)" {
		t.Errorf("%q %v", v, err)
	}
	if _, err := Version(context.Background(), "/no/such/claude"); err == nil {
		t.Error("missing program")
	}
}

func TestModel(t *testing.T) {
	if a := strings.Join(Args(Settings{}), " "); strings.Contains(a, "--model") {
		t.Errorf("no model: %s", a)
	}
	s, err := Settings{Model: " opus "}.Normal()
	if err != nil || s.Model != "opus" {
		t.Fatalf("normal: %+v %v", s, err)
	}
	if a := Args(s); a[len(a)-2] != "--model" || a[len(a)-1] != "opus" {
		t.Errorf("args: %v", a)
	}
	for _, bad := range []string{"-p", "--dangerously-skip-permissions", "opus sonnet", "/etc/x", "../x", "a\nb"} {
		if _, err := (Settings{Model: bad}).Normal(); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	for _, good := range []string{"claude-opus-5-5[1m]", "anthropic/claude-sonnet-5-5", "openai/gpt-5.5#high", "ollama:llama4"} {
		if _, err := (Settings{Model: good}).Normal(); err != nil {
			t.Errorf("%q: %v", good, err)
		}
	}
}
