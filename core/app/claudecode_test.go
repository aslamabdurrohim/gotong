package app

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/codeagent"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/project"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// fakeClaudeProgram acts like `claude -p`: it writes hello.go in its
// working folder and answers in JSON.
func fakeClaudeProgram(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script")
	}
	p := filepath.Join(t.TempDir(), "claude")
	script := `#!/bin/sh
if [ "$1" = "--version" ]; then echo "9.9.9 (Claude Code)"; exit 0; fi
job=$(cat)
printf 'package main\n\n// %s\nfunc hello() {}\n' "$job" > hello.go
echo '{"type":"result","subtype":"success","is_error":false,"num_turns":3,"result":"Wrote hello.go."}'
`
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestClaudeCodeTool(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := t.TempDir()
	for _, a := range [][]string{{"init", "--quiet", "--initial-branch=main"}, {"-c", "user.name=t", "-c", "user.email=t@x", "commit", "--quiet", "--allow-empty", "-m", "first"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	svc, err := service.New(&agent.Runner{}, store.NewMem(), []agent.Agent{{Handle: "coder", Model: "m"}}, "coder",
		service.EmitterFunc(func(string, any) {}))
	if err != nil {
		t.Fatal(err)
	}
	svc.SetProjects(func() []project.Project { return []project.Project{{Name: "demo", Dir: repo, Base: "main"}} }, t.TempDir())
	ch, _ := svc.CreateChannel("code", "")
	ch, _ = svc.SetChannelProject(ch.ID, "demo")
	res, err := svc.Send(ch.ID, "", "Add a hello function")
	if err != nil {
		t.Fatal(err)
	}

	cs := codeagent.Settings{}
	h := tools.NewFuncHost()
	addClaudeCodeTool(h, func() *service.Service { return svc }, func() codeagent.Settings { return cs }, t.TempDir())
	offered := func(ctx context.Context) bool {
		ts, _ := h.List(ctx)
		return len(ts) == 1 && ts[0].Name == ClaudeCodeTool
	}
	task, _ := agent.WithTurn(service.WithConversation(context.Background(), ch, res.Message.ID, "m"))
	plain, _ := agent.WithTurn(service.WithConversation(context.Background(), service.Channel{ID: "main"}, "", "m"))

	if !offered(context.Background()) {
		t.Error("the Tools screen doesn't list it")
	}
	if offered(task) {
		t.Error("offered while Claude Code is off")
	}
	cs = codeagent.Settings{Enabled: true, Command: fakeClaudeProgram(t)}
	if !offered(task) {
		t.Error("not offered in a task with Claude Code on")
	}
	if offered(plain) {
		t.Error("offered outside a project")
	}
	ts, _ := h.List(task)
	if ts[0].Timeout < 60*60*1e9 {
		t.Errorf("tool timeout %s: the runner's 60 s would stop Claude Code", ts[0].Timeout)
	}

	args, _ := json.Marshal(map[string]string{"job": "say hello"})
	r, err := h.Call(task, ClaudeCodeTool, args)
	if err != nil || r.IsError {
		t.Fatalf("%v %s", err, r.Text)
	}
	for _, want := range []string{"finished", "3 steps", "Wrote hello.go.", "hello.go +4 -0", "task_diff"} {
		if !strings.Contains(r.Text, want) {
			t.Errorf("report lacks %q:\n%s", want, r.Text)
		}
	}
	// It worked in the task's worktree, not in the project folder.
	if _, err := os.Stat(filepath.Join(repo, "hello.go")); err == nil {
		t.Error("Claude Code wrote into the project folder")
	}
	v, err := svc.TaskInfo(res.Message.ID)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(v)
	if !strings.Contains(string(b), "hello.go") {
		t.Errorf("the task card doesn't show Claude Code's change: %s", b)
	}

	if r, _ := h.Call(task, ClaudeCodeTool, []byte(`{"job":""}`)); !r.IsError {
		t.Error("empty job ran")
	}
	cs.Enabled = false
	if r, _ := h.Call(task, ClaudeCodeTool, args); !r.IsError || !strings.Contains(r.Text, "turned off") {
		t.Errorf("ran while off: %s", r.Text)
	}
	svc.WaitBackground()
}

func TestSetClaudeCode(t *testing.T) {
	a := &App{dir: t.TempDir()}
	ctx := context.Background()
	if st := a.ClaudeCode(ctx); st.Enabled || st.Command != "claude" || st.Minutes != codeagent.DefaultMinutes {
		t.Errorf("default %+v", st)
	}
	if _, err := a.SetClaudeCode(ctx, codeagent.Settings{Enabled: true, Command: "/no/such/claude"}); err == nil {
		t.Error("saved a program that doesn't run")
	}
	if a.claudeCode().Enabled {
		t.Error("turned on anyway")
	}
	if _, err := a.SetClaudeCode(ctx, codeagent.Settings{Minutes: 999}); err == nil {
		t.Error("time limit out of range")
	}
	prog := fakeClaudeProgram(t)
	st, err := a.SetClaudeCode(ctx, codeagent.Settings{Enabled: true, Command: prog, AllowShell: true, Minutes: 5})
	if err != nil || st.Version != "9.9.9 (Claude Code)" || st.Problem != "" {
		t.Fatalf("%+v %v", st, err)
	}
	saved, err := config.LoadSettings(a.dir)
	if err != nil || saved.ClaudeCode == nil || !saved.ClaudeCode.Enabled || !saved.ClaudeCode.AllowShell || saved.ClaudeCode.Minutes != 5 {
		t.Errorf("settings.json: %+v %v", saved.ClaudeCode, err)
	}
	// Off with an empty program name is fine: nothing to check.
	if st, err := a.SetClaudeCode(ctx, codeagent.Settings{}); err != nil || st.Enabled {
		t.Errorf("off: %+v %v", st, err)
	}
}
