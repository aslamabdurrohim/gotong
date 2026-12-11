package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/codetools"
	"github.com/aslamabdurrohim/gotong/core/project"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

func TestProjectTools(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := t.TempDir()
	for _, a := range [][]string{{"init", "--quiet", "--initial-branch=main"}, {"-c", "user.name=t", "-c", "user.email=t@x", "commit", "--quiet", "--allow-empty", "-m", "first"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module demo\n\ngo 1.21\n"), 0o644)
	exec.Command("git", "-C", repo, "add", ".").Run()
	exec.Command("git", "-C", repo, "-c", "user.name=t", "-c", "user.email=t@x", "commit", "--quiet", "-m", "mod").Run()

	svc, err := service.New(&agent.Runner{}, store.NewMem(), []agent.Agent{{Handle: "coder", Model: "m"}}, "coder",
		service.EmitterFunc(func(string, any) {}))
	if err != nil {
		t.Fatal(err)
	}
	svc.SetProjects(func() []project.Project { return []project.Project{{Name: "demo", Dir: repo, Base: "main"}} }, t.TempDir())
	ch, _ := svc.CreateChannel("code", "")
	ch, _ = svc.SetChannelProject(ch.ID, "demo")
	res, err := svc.Send(ch.ID, "", "Add a hello program")
	if err != nil {
		t.Fatal(err)
	}

	h := tools.NewFuncHost()
	addProjectTools(h, func() *service.Service { return svc })
	names := func(ctx context.Context) string {
		ts, _ := h.List(ctx)
		var n []string
		for _, x := range ts {
			n = append(n, x.Name)
		}
		return strings.Join(n, ",")
	}
	if got := names(context.Background()); !strings.Contains(got, "write_file") {
		t.Errorf("the Tools screen doesn't list them: %s", got)
	}
	plain, _ := agent.WithTurn(service.WithConversation(context.Background(), service.Channel{ID: "main"}, "", "m"))
	if got := names(plain); got != "" {
		t.Errorf("offered outside a project: %s", got)
	}
	ctx, _ := agent.WithTurn(service.WithConversation(context.Background(), ch, res.Message.ID, "m"))
	if got := names(ctx); strings.Count(got, ",") != len(ProjectTools)-1 {
		t.Errorf("in a task: %s", got)
	}

	for _, x := range func() []tools.Tool { ts, _ := h.List(ctx); return ts }() {
		if x.Name == "run_go" && x.Timeout <= 60*time.Second {
			t.Errorf("run_go keeps the runner's 60 s limit, shorter than its own %s", codetools.Timeout)
		}
	}
	call := func(name string, a map[string]any) (string, bool) {
		t.Helper()
		r, err := h.Call(ctx, name, args(a))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return r.Text, r.IsError
	}
	if out, isErr := call("task_diff", nil); isErr || !strings.Contains(out, "No changes yet") {
		t.Errorf("diff before: %s", out)
	}
	if out, isErr := call("write_file", map[string]any{"path": "main.go", "content": "package main\n\nfunc main() { println(\"hi\") }\n"}); isErr {
		t.Fatalf("write: %s", out)
	}
	if out, isErr := call("edit_file", map[string]any{"path": "main.go", "old_text": "\"hi\"", "new_text": "\"hello\""}); isErr {
		t.Fatalf("edit: %s", out)
	}
	if out, _ := call("read_lines", map[string]any{"path": "main.go"}); !strings.Contains(out, "hello") {
		t.Errorf("read: %s", out)
	}
	if out, _ := call("list_files", nil); !strings.Contains(out, "main.go") || !strings.Contains(out, "go.mod") {
		t.Errorf("list: %s", out)
	}
	if out, _ := call("search_code", map[string]any{"pattern": "println"}); !strings.Contains(out, "main.go:3") {
		t.Errorf("search: %s", out)
	}
	if out, isErr := call("run_go", map[string]any{"command": "vet"}); isErr {
		t.Errorf("vet: %s", out)
	}
	if out, isErr := call("run_go", map[string]any{"command": "rm"}); !isErr {
		t.Errorf("unknown command: %s", out)
	}
	if out, _ := call("task_diff", nil); !strings.Contains(out, "main.go +3 -0") || !strings.Contains(out, "+func main()") {
		t.Errorf("diff: %s", out)
	}
	// The project folder itself is untouched.
	if _, err := os.Stat(filepath.Join(repo, "main.go")); err == nil {
		t.Error("wrote into the project folder")
	}
	if _, isErr := call("write_file", map[string]any{"path": "../escape.txt", "content": "x"}); !isErr {
		t.Error("wrote outside")
	}
	if out, _ := call("sync_with_base", nil); !strings.Contains(out, "Keep or Undo") {
		t.Errorf("sync with changes: %s", out)
	}
	if _, err := svc.KeepTask(res.Message.ID); err != nil {
		t.Fatal(err)
	}
	if out, isErr := call("sync_with_base", nil); isErr || !strings.Contains(out, "already has the newest main") {
		t.Errorf("sync: %s", out)
	}
	svc.WaitBackground()
}

func TestSaveProject(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := t.TempDir()
	exec.Command("git", "-C", repo, "init", "--quiet", "--initial-branch=main").Run()
	exec.Command("git", "-C", repo, "-c", "user.name=t", "-c", "user.email=t@x", "commit", "--quiet", "--allow-empty", "-m", "first").Run()
	svc, _ := service.New(&agent.Runner{}, store.NewMem(), []agent.Agent{{Handle: "coder", Model: "m"}}, "coder",
		service.EmitterFunc(func(string, any) {}))
	a := &App{dir: t.TempDir(), Service: svc}
	svc.SetProjects(a.projects, t.TempDir())
	ctx := context.Background()
	list, err := a.SaveProject(ctx, project.Project{Name: "demo", Dir: repo}, "")
	if err != nil || len(list) != 1 || list[0].Base != "main" {
		t.Fatalf("add: %+v %v", list, err)
	}
	if _, err := a.SaveProject(ctx, project.Project{Name: "demo", Dir: repo}, ""); err == nil {
		t.Error("same name twice")
	}
	if _, err := a.SaveProject(ctx, project.Project{Name: "x", Dir: t.TempDir()}, ""); err == nil {
		t.Error("not a git folder accepted")
	}
	ch, _ := svc.CreateChannel("code", "")
	if _, err := svc.SetChannelProject(ch.ID, "demo"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SaveProject(ctx, project.Project{Name: "renamed", Dir: repo}, "demo"); err == nil {
		t.Error("renamed a project a channel uses")
	}
	if _, err := a.DeleteProject("demo"); err == nil {
		t.Error("removed a project a channel uses")
	}
	svc.SetChannelProject(ch.ID, "")
	if list, err := a.SaveProject(ctx, project.Project{Name: "renamed", Dir: repo}, "demo"); err != nil || list[0].Name != "renamed" {
		t.Fatalf("rename: %+v %v", list, err)
	}
	if list, err := a.DeleteProject("renamed"); err != nil || len(list) != 0 {
		t.Fatalf("delete: %+v %v", list, err)
	}
}
