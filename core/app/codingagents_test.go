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

// fakeCodexProgram acts like `codex exec --json`: it writes hello.go in its
// working folder and prints JSON lines.
func fakeCodexProgram(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script")
	}
	p := filepath.Join(t.TempDir(), "codex")
	script := `#!/bin/sh
if [ "$1" = "--version" ]; then echo "codex-cli 9.9.9"; exit 0; fi
job=$(cat)
printf 'package main\n\n// %s\nfunc hello() {}\n' "$job" > hello.go
echo '{"type":"item.completed","item":{"id":"1","type":"file_change"}}'
echo '{"type":"item.completed","item":{"id":"2","type":"agent_message","text":"Wrote hello.go."}}'
echo '{"type":"turn.completed","usage":{"input_tokens":1,"output_tokens":1}}'
`
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCodexTool(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Setenv("CODEX_HOME", t.TempDir())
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

	settings := map[string]codeagent.Settings{}
	h := tools.NewFuncHost()
	addCodingAgentTools(h, func() *service.Service { return svc }, func(id string) codeagent.Settings { return settings[id] }, t.TempDir())
	names := func(ctx context.Context) []string {
		ts, _ := h.List(ctx)
		var out []string
		for _, x := range ts {
			out = append(out, x.Name)
		}
		return out
	}
	task, _ := agent.WithTurn(service.WithConversation(context.Background(), ch, res.Message.ID, "m"))
	if got := names(context.Background()); strings.Join(got, ",") != "antigravity,codex,copilot,grok,opencode" { // sorted by name
		t.Errorf("Tools screen lists %v", got)
	}
	if got := names(task); len(got) != 0 {
		t.Errorf("offered while off: %v", got)
	}
	settings["codex"] = codeagent.Settings{Enabled: true, Command: fakeCodexProgram(t)}
	if got := names(task); strings.Join(got, ",") != "codex" {
		t.Fatalf("not offered while on: %v", got)
	}
	r, err := h.Call(task, "codex", []byte(`{"job":"say hello"}`))
	if err != nil || r.IsError {
		t.Fatalf("%v %s", err, r.Text)
	}
	for _, want := range []string{"Codex finished", "2 steps", "Wrote hello.go.", "hello.go +4 -0", "task_diff"} {
		if !strings.Contains(r.Text, want) {
			t.Errorf("report lacks %q:\n%s", want, r.Text)
		}
	}
	if _, err := os.Stat(filepath.Join(repo, "hello.go")); err == nil {
		t.Error("Codex wrote into the project folder")
	}
	settings["codex"] = codeagent.Settings{}
	if r, _ := h.Call(task, "codex", []byte(`{"job":"x"}`)); !r.IsError || !strings.Contains(r.Text, "Codex is turned off") {
		t.Errorf("ran while off: %s", r.Text)
	}
	svc.WaitBackground()

	// Coding agents run code, so agents ask first by default.
	for _, tool := range []string{"builtin__codex", "builtin__copilot", "builtin__antigravity", "builtin__grok", "builtin__opencode"} {
		if p := (agent.Agent{}).PolicyFor(tool); p != agent.PolicyAsk {
			t.Errorf("%s: default policy %s", tool, p)
		}
	}
}

func TestSetCodingAgent(t *testing.T) {
	a := &App{dir: t.TempDir()}
	ctx := context.Background()
	list := a.CodingAgents(ctx)
	if len(list) != 5 || list[0].ID != "codex" || list[0].Enabled || list[0].Command != "codex" || !list[0].Sandboxed || list[0].Login == "" {
		t.Fatalf("list = %+v", list)
	}
	if list[1].ID != "copilot" || list[1].Sandboxed || list[1].Command != "copilot" {
		t.Errorf("copilot = %+v (it has a run-commands choice)", list[1])
	}
	if list[2].ID != "antigravity" || !list[2].NoShell || list[2].Command != "agy" {
		t.Errorf("antigravity = %+v (files only)", list[2])
	}
	if list[3].ID != "grok" || list[3].NoShell || list[3].Sandboxed || list[3].Command != "grok" || !strings.Contains(list[3].ShellNote, "macOS") {
		t.Errorf("grok = %+v (a run-commands choice with a note)", list[3])
	}
	if list[4].ID != "opencode" || !list[4].NoShell || list[4].Command != "opencode" {
		t.Errorf("opencode = %+v (files only)", list[4])
	}
	if _, err := a.SetCodingAgent(ctx, "nope", codeagent.Settings{}); err == nil {
		t.Error("unknown provider saved")
	}
	if _, err := a.SetCodingAgent(ctx, "codex", codeagent.Settings{Enabled: true, Command: "/no/such/codex"}); err == nil {
		t.Error("saved a program that doesn't run")
	}
	if a.codingAgent("codex").Enabled {
		t.Error("turned on anyway")
	}
	prog := fakeCodexProgram(t)
	st, err := a.SetCodingAgent(ctx, "codex", codeagent.Settings{Enabled: true, Command: prog, Model: "gpt-5-codex", AllowShell: true})
	if err != nil {
		t.Fatal(err)
	}
	if st.Version != "codex-cli 9.9.9" || st.AllowShell || st.Model != "gpt-5-codex" {
		t.Errorf("status = %+v (shell is not a choice for a sandboxed agent)", st)
	}
	saved, err := config.LoadSettings(a.dir)
	if err != nil {
		t.Fatal(err)
	}
	if c := saved.CodingAgents["codex"]; !c.Enabled || c.Command != prog {
		t.Errorf("saved = %+v", saved.CodingAgents)
	}
	b, _ := json.Marshal(a.CodingAgents(ctx)[0])
	if !strings.Contains(string(b), `"version":"codex-cli 9.9.9"`) {
		t.Errorf("status JSON = %s", b)
	}
}
