package service

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/project"
	"github.com/aslamabdurrohim/gotong/core/store"
)

func gitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "--quiet", "--initial-branch=main"},
		{"-c", "user.name=t", "-c", "user.email=t@x", "commit", "--quiet", "--allow-empty", "-m", "first"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	return dir
}

func TestProjectTasks(t *testing.T) {
	svc, rec := newSvc(t)
	repo := gitRepo(t)
	wts := t.TempDir()
	svc.SetProjects(func() []project.Project {
		return []project.Project{{Name: "app", Dir: repo, Base: "main"}}
	}, wts)

	ch, _ := svc.CreateChannel("code", "assistant")
	if _, err := svc.SetChannelProject(ch.ID, "nope"); err == nil {
		t.Error("unknown project accepted")
	}
	if _, err := svc.SetChannelProject(DMChannelID("assistant"), "app"); err == nil {
		t.Error("a DM got a project")
	}
	ch, err := svc.SetChannelProject(ch.ID, "app")
	if err != nil || ch.Project != "app" {
		t.Fatalf("set project: %+v %v", ch, err)
	}
	if err := svc.ProjectInUse("app", true); err == nil {
		t.Error("project in use by a channel: no error")
	}

	// A message starts a task: the agent answers in its thread.
	res, err := svc.Send(ch.ID, "", "@assistant Add a notes file\nwith details")
	if err != nil || res.Thread != res.Message.ID {
		t.Fatalf("send: %+v %v", res, err)
	}
	<-rec.ends
	waitIdle(t, svc, ch.ID+"/"+res.Message.ID)
	thread, _ := svc.Thread(res.Message.ID)
	if len(thread) < 2 || thread[1].AuthorType != "agent" {
		t.Fatalf("thread = %+v", thread)
	}
	if top, _ := svc.History(ch.ID); len(top) != 1 {
		t.Errorf("the reply is not in the thread: %d top-level messages", len(top))
	}
	if _, err := svc.TaskInfo(res.Message.ID); err != store.ErrNotFound {
		t.Errorf("task before any change: %v", err)
	}

	// The agent's tools: reading uses the project folder, the first write
	// makes the worktree.
	conv := Channel{ID: ch.ID, Project: "app"}
	ctx := withConversation(context.Background(), conv, res.Message.ID, "m")
	if !svc.InProject(ctx) || svc.InProject(withConversation(context.Background(), conv, "", "m")) {
		t.Error("InProject")
	}
	w, err := svc.TaskWorkspace(ctx, false)
	if err != nil || w.Dir != repo || w.Task != nil {
		t.Fatalf("read workspace: %+v %v", w, err)
	}
	w, err = svc.TaskWorkspace(ctx, true)
	if err != nil || w.Task == nil || w.Task.Title != "Add a notes file" || !strings.HasPrefix(w.Dir, wts) ||
		!strings.HasPrefix(w.Task.Branch, "gotong/add-a-notes-file-") {
		t.Fatalf("write workspace: %+v %v", w, err)
	}
	if w2, _ := svc.TaskWorkspace(ctx, true); w2.Dir != w.Dir {
		t.Error("a second worktree for the same task")
	}
	if _, err := svc.TaskWorkspace(withConversation(context.Background(), Channel{ID: ch.ID}, res.Message.ID, "m"), true); err != ErrNoProject {
		t.Errorf("not a project: %v", err)
	}
	os.WriteFile(filepath.Join(w.Dir, "notes.md"), []byte("hello\n"), 0o644)

	v, err := svc.TaskInfo(res.Message.ID)
	if err != nil || len(v.Changes.Files) != 1 || v.Base != "main" || v.Busy {
		t.Fatalf("info: %+v %v", v, err)
	}
	if err := svc.DeleteChannel(ch.ID); err == nil || !strings.Contains(err.Error(), "open coding task") {
		t.Errorf("delete with an open task: %v", err)
	}
	if _, err := svc.MergeTask(res.Message.ID); err == nil {
		t.Error("merged before keep")
	}
	if v, err = svc.KeepTask(res.Message.ID); err != nil || len(v.Changes.Kept) != 1 || len(v.Changes.Files) != 0 {
		t.Fatalf("keep: %+v %v", v, err)
	}
	if v, err = svc.MergeTask(res.Message.ID); err != nil || v.Status != store.TaskMerged {
		t.Fatalf("merge: %+v %v", v, err)
	}
	if _, err := os.Stat(filepath.Join(repo, "notes.md")); err != nil {
		t.Error("merged file missing")
	}
	if _, err := os.Stat(w.Dir); err == nil {
		t.Error("worktree still there")
	}
	if _, err := svc.TaskWorkspace(ctx, true); err == nil || !strings.Contains(err.Error(), "merged") {
		t.Errorf("a merged task: %v", err)
	}
	if _, err := svc.KeepTask(res.Message.ID); err == nil {
		t.Error("keep on a merged task")
	}

	// Close throws a task away.
	res2, _ := svc.Send(ch.ID, "", "second task")
	<-rec.ends
	waitIdle(t, svc, ch.ID+"/"+res2.Message.ID)
	ctx2 := withConversation(context.Background(), conv, res2.Message.ID, "m")
	w, err = svc.TaskWorkspace(ctx2, true)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(w.Dir, "x.txt"), []byte("x"), 0o644)
	if v, err := svc.UndoTask(res2.Message.ID); err != nil || len(v.Changes.Files) != 0 {
		t.Fatalf("undo: %+v %v", v, err)
	}
	if v, err := svc.CloseTask(res2.Message.ID); err != nil || v.Status != store.TaskClosed {
		t.Fatalf("close: %+v %v", v, err)
	}
	if out, _ := exec.Command("git", "-C", repo, "branch", "--list", "gotong/*").Output(); strings.TrimSpace(string(out)) != "" {
		t.Errorf("branches left: %s", out)
	}

	// No open tasks: unlink and the project is free again.
	if _, err := svc.SetChannelProject(ch.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := svc.ProjectInUse("app", true); err != nil {
		t.Errorf("in use: %v", err)
	}
	// A message in a normal channel doesn't start a thread.
	if res, _ := svc.Send(ch.ID, "", "hi"); res.Thread != "" {
		t.Error("thread without a project")
	}
	<-rec.ends
}

// waitIdle waits until no turn runs in a conversation (its lock is free).
func waitIdle(t *testing.T, s *Service, key string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		l := s.locks[key]
		s.mu.Unlock()
		if l == nil || l.TryLock() {
			if l != nil {
				l.Unlock()
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s still busy", key)
}

func TestTaskTitle(t *testing.T) {
	for in, want := range map[string]string{
		"@coder Fix the login bug\nmore": "Fix the login bug",
		"@a @b":                          "Task",
		strings.Repeat("word ", 30):      strings.TrimSpace(strings.Repeat("word ", 16)) + "…",
	} {
		if got := taskTitle(in); got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
}
