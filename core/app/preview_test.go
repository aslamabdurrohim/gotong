package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/mcphost"
	"github.com/aslamabdurrohim/gotong/core/project"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// TestPreview starts a real preview (python3's small web server) in a coding
// task's folder, opens it, and stops it.
func TestPreview(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not installed")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@x"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "--quiet", "--initial-branch=main")
	os.WriteFile(filepath.Join(repo, "index.html"), []byte("<h1>Hello from the task</h1>"), 0o644)
	git("add", ".")
	git("commit", "--quiet", "-m", "page")

	proj := project.Project{Name: "site", Dir: repo, Base: "main",
		Preview: py + " -m http.server {port} --bind 127.0.0.1", PreviewSetup: "git status --short"}
	svc, err := service.New(&agent.Runner{}, store.NewMem(), []agent.Agent{{Handle: "coder", Model: "m"}}, "coder",
		service.EmitterFunc(func(string, any) {}))
	if err != nil {
		t.Fatal(err)
	}
	svc.SetProjects(func() []project.Project { return []project.Project{proj} }, t.TempDir())
	ch, _ := svc.CreateChannel("web", "")
	ch, _ = svc.SetChannelProject(ch.ID, "site")
	res, err := svc.Send(ch.ID, "", "Check the page")
	if err != nil {
		t.Fatal(err)
	}

	a := &App{}
	defer a.stopAllPreviews()
	h := tools.NewFuncHost()
	a.addPreviewTools(h, func() *service.Service { return svc })
	call := func(ctx context.Context, name string) (string, error) {
		r, err := h.Call(ctx, name, json.RawMessage(`{}`))
		return r.Text, err
	}
	list := func(ctx context.Context) int { ts, _ := h.List(ctx); return len(ts) }
	plain, _ := agent.WithTurn(service.WithConversation(context.Background(), service.Channel{ID: "main"}, "", "m"))
	if list(plain) != 0 {
		t.Error("offered outside a project")
	}
	ctx, _ := agent.WithTurn(service.WithConversation(context.Background(), ch, res.Message.ID, "m"))
	if list(ctx) != 2 {
		t.Fatal("not offered in the task")
	}

	out, err := call(ctx, "start_preview")
	if err != nil {
		t.Fatal(err)
	}
	i := strings.Index(out, "http://localhost:")
	if i < 0 {
		t.Fatalf("no address: %s", out)
	}
	addr := strings.Fields(out[i:])[0]
	addr = strings.TrimSuffix(addr, ".")
	page := strings.Replace(addr, "localhost", "127.0.0.1", 1)
	r, err := http.Get(page)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if !strings.Contains(string(body), "Hello from the task") {
		t.Errorf("page = %s", body)
	}
	// The browser may open it now, and the same call doesn't start a second one.
	if err := mcphost.CheckPublicURL(context.Background(), page); err != nil {
		t.Errorf("browser can't open the preview: %v", err)
	}
	if again, _ := call(ctx, "start_preview"); !strings.Contains(again, "already runs") {
		t.Errorf("second start: %s", again)
	}

	if out, _ := call(ctx, "stop_preview"); out != "Stopped the preview." {
		t.Errorf("stop: %s", out)
	}
	if mcphost.CheckPublicURL(context.Background(), page) == nil {
		t.Error("the browser can still open a stopped preview")
	}
	if _, err := http.Get(page); err == nil {
		t.Error("the page still answers after stop")
	}
}

func TestPreview_CommandThatEnds(t *testing.T) {
	if _, err := exec.LookPath("true"); err != nil {
		t.Skip("no true")
	}
	a := &App{}
	dir := t.TempDir()
	w := service.Workspace{Dir: dir, Project: project.Project{Name: "x", Preview: "true {port}"}, Task: &store.Task{RootID: "r"}}
	_, err := a.startPreview(context.Background(), w)
	if err == nil || !strings.Contains(err.Error(), "ended before the page answered") {
		t.Fatalf("err = %v", err)
	}
	w.Project.Preview = ""
	if _, err := a.startPreview(context.Background(), w); err == nil || !strings.Contains(err.Error(), "Settings → Projects") {
		t.Errorf("no command: %v", err)
	}
}

// A preview stops when its task's folder goes away (merged, undone, closed).
func TestPreview_StopsWhenTheFolderIsGone(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not installed")
	}
	old := previewFolderCheck
	previewFolderCheck = 100 * time.Millisecond
	defer func() { previewFolderCheck = old }()
	a := &App{}
	defer a.stopAllPreviews()
	dir := t.TempDir()
	task := filepath.Join(dir, "task")
	os.Mkdir(task, 0o755)
	w := service.Workspace{Dir: task, Project: project.Project{Name: "x", Preview: py + " -m http.server {port} --bind 127.0.0.1"},
		Task: &store.Task{RootID: "r"}}
	if _, err := a.startPreview(context.Background(), w); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(task); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		a.previews.mu.Lock()
		n := len(a.previews.m)
		a.previews.mu.Unlock()
		if n == 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the preview still runs after its folder was removed")
}
