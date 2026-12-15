package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/agentfiles"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
)

func TestAgentFolders(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir on Windows
	data := filepath.Join(home, "gotong-data")
	ws := filepath.Join(home, "agent-work")
	proj := filepath.Join(home, "code", "app")
	wt := filepath.Join(data, "worktrees", "t1")
	closed := filepath.Join(data, "worktrees", "t2")
	for _, d := range []string{data, ws, proj, wt, closed} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// One MCP server works in ws; another names ~/.ssh (never shown).
	mcp := `{"mcpServers":{"fs":{"command":"npx","args":["-y","fs-server","` + filepath.ToSlash(ws) + `"]},` +
		`"bad":{"command":"x","args":["` + filepath.ToSlash(filepath.Join(home, ".ssh")) + `"]}}}`
	os.MkdirAll(filepath.Join(home, ".ssh"), 0o700)
	if err := os.WriteFile(filepath.Join(data, "mcp.json"), []byte(mcp), 0o600); err != nil {
		t.Fatal(err)
	}
	st := store.NewMem()
	ctx := context.Background()
	st.SaveTask(ctx, store.Task{RootID: "r1", Project: "app", Title: "add login", Dir: wt, Status: store.TaskOpen, CreatedAt: time.Now()})
	st.SaveTask(ctx, store.Task{RootID: "r2", Project: "app", Title: "old", Dir: closed, Status: store.TaskMerged, CreatedAt: time.Now()})
	svc, err := service.New(&agent.Runner{}, st, []agent.Agent{{Handle: "coder", Model: "m"}}, "coder",
		service.EmitterFunc(func(string, any) {}))
	if err != nil {
		t.Fatal(err)
	}
	a := &App{dir: data, Service: svc}
	// The same folder twice is listed once.
	a.settings.Projects = []config.Project{{Name: "app", Dir: proj}, {Name: "again", Dir: ws}}

	got := map[string]agentfiles.Folder{}
	for _, f := range a.AgentFolders() {
		got[f.Path] = f
	}
	if len(got) != 3 {
		t.Fatalf("folders: %+v", got)
	}
	if f := got[wt]; f.Kind != agentfiles.KindTask || f.Label != "app: add login" {
		t.Errorf("open task: %+v", f)
	}
	if f := got[proj]; f.Kind != agentfiles.KindProject || f.Label != "app" {
		t.Errorf("project: %+v", f)
	}
	if _, ok := got[ws]; !ok {
		t.Error("the MCP workspace is listed")
	}
	if _, ok := got[closed]; ok {
		t.Error("a merged task's folder is not listed")
	}

	os.WriteFile(filepath.Join(wt, "login.go"), []byte("package app"), 0o644)
	os.WriteFile(filepath.Join(data, "settings.json"), []byte("{}"), 0o600)
	list := a.ListAgentFiles("")
	if len(list) == 0 || list[0].Path != wt || list[0].Files[0].Name != "login.go" {
		t.Errorf("list: %+v", list)
	}
	if c, err := a.GetAgentFile(wt, "login.go"); err != nil || c.Type != "text/plain" {
		t.Errorf("get: %+v %v", c, err)
	}
	// Gotong's own data folder is never one of the folders.
	if _, err := a.GetAgentFile(data, "settings.json"); err == nil || !strings.HasPrefix(err.Error(), "folder:") {
		t.Errorf("data folder: %v", err)
	}
	if _, err := a.GetAgentFile(wt, "../../settings.json"); err == nil {
		t.Error("a path out of a task folder")
	}

	// A project that is the whole home folder holds the data folder: the
	// data folder is left out of the list and can't be opened, but the
	// task worktrees inside it still show as their own folders.
	a.settings.Projects = []config.Project{{Name: "home", Dir: home}}
	os.WriteFile(filepath.Join(home, "notes.txt"), []byte("hi"), 0o644)
	for _, ff := range a.ListAgentFiles("") {
		if ff.Path != home {
			continue
		}
		var names []string
		for _, f := range ff.Files {
			names = append(names, f.Path)
			if strings.HasPrefix(f.Path, "gotong-data/") {
				t.Errorf("the data folder is listed: %s", f.Path)
			}
		}
		if !strings.Contains(strings.Join(names, ","), "notes.txt") {
			t.Errorf("home files: %v", names)
		}
	}
	if _, err := a.GetAgentFile(home, "gotong-data/settings.json"); err == nil || !strings.Contains(err.Error(), "data folder") {
		t.Errorf("data folder through a project: %v", err)
	}
	if _, err := a.GetAgentFile(wt, "login.go"); err != nil {
		t.Errorf("the task still opens: %v", err)
	}
}
