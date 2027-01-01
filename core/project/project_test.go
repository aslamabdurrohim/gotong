package project

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// repo makes a git repository with one commit on main.
func repo(t *testing.T) Project {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if out, err := git(context.Background(), dir, args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "--quiet", "--initial-branch=main")
	write(t, dir, "README.md", "hello\n")
	run("add", ".")
	run(append(identity("test"), "commit", "--quiet", "-m", "first")...)
	return Project{Name: "demo", Dir: dir, Base: "main"}
}

func write(t *testing.T, dir, name, text string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCheck(t *testing.T) {
	p := repo(t)
	ctx := context.Background()
	got, err := Check(ctx, Project{Name: " Demo ", Dir: p.Dir})
	if err != nil || got.Name != "demo" || got.Base != "main" {
		t.Fatalf("check = %+v, %v", got, err)
	}
	sub := filepath.Join(p.Dir, "sub")
	os.Mkdir(sub, 0o755)
	for name, bad := range map[string]Project{
		"name":     {Name: "Bad Name!", Dir: p.Dir},
		"relative": {Name: "x", Dir: "code/x"},
		"missing":  {Name: "x", Dir: filepath.Join(p.Dir, "nope")},
		"not top":  {Name: "x", Dir: sub},
		"no git":   {Name: "x", Dir: t.TempDir()},
		"base":     {Name: "x", Dir: p.Dir, Base: "nope"},
		"option":   {Name: "x", Dir: p.Dir, Base: "-x"},
	} {
		if _, err := Check(ctx, bad); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestBranchName(t *testing.T) {
	for in, want := range map[[2]string]string{
		{"Add a login page, please!", "msg_1_42"}: "gotong/add-a-login-page-please-g142",
		{"", "abc"}:              "gotong/task-abc",
		{"日本語だけ", "x1"}:          "gotong/task-x1",
		{"Fix -- the BUG", "AB"}: "gotong/fix-the-bug-ab",
	} {
		if got := BranchName(in[0], in[1]); got != want || !validBranch(got) {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
}

func TestTaskFlow(t *testing.T) {
	p := repo(t)
	ctx := context.Background()
	wt := filepath.Join(t.TempDir(), "wt", "task1")
	branch := BranchName("Add notes", "m1")
	if err := AddWorktree(ctx, p, branch, wt); err != nil {
		t.Fatal(err)
	}
	if err := AddWorktree(ctx, p, branch, wt+"2"); err == nil {
		t.Error("same branch twice")
	}

	// Nothing yet.
	c, err := ReadChanges(ctx, wt, p.Base)
	if err != nil || c.Dirty() || len(c.Kept) != 0 {
		t.Fatalf("empty: %+v %v", c, err)
	}
	if _, err := Keep(ctx, wt, "x", "@coder"); err != ErrNothing {
		t.Errorf("keep nothing: %v", err)
	}

	// A new file and a change; the project folder doesn't see them.
	write(t, wt, "notes/a.md", "one\ntwo\n")
	write(t, wt, "README.md", "hello\nworld\n")
	c, err = ReadChanges(ctx, wt, p.Base)
	if err != nil || len(c.Files) != 2 || !strings.Contains(c.Diff, "+world") || !strings.Contains(c.Diff, "notes/a.md") {
		t.Fatalf("changes: %+v %v", c, err)
	}
	if _, err := os.Stat(filepath.Join(p.Dir, "notes/a.md")); err == nil {
		t.Error("the project folder got the task's file")
	}
	if err := Merge(ctx, p, wt, branch, "m", "Gotong"); err != ErrNotKept {
		t.Errorf("merge before keep: %v", err)
	}

	// Undo throws both away, new file too.
	if err := Undo(ctx, wt); err != nil {
		t.Fatal(err)
	}
	if c, _ := ReadChanges(ctx, wt, p.Base); c.Dirty() {
		t.Fatalf("after undo: %+v", c)
	}
	if _, err := os.Stat(filepath.Join(wt, "notes/a.md")); err == nil {
		t.Error("undo kept the new file")
	}

	// Keep commits.
	write(t, wt, "notes/a.md", "one\n")
	sha, err := Keep(ctx, wt, "Add notes", "@coder")
	if err != nil || sha == "" {
		t.Fatalf("keep: %q %v", sha, err)
	}
	c, _ = ReadChanges(ctx, wt, p.Base)
	if c.Dirty() || len(c.Kept) != 1 || !strings.Contains(c.Kept[0], "Add notes") {
		t.Fatalf("after keep: %+v", c)
	}
	if out, _ := git(ctx, wt, "log", "-1", "--format=%an"); strings.TrimSpace(out) != "@coder" {
		t.Errorf("author %q", out)
	}

	// Merge needs the project folder on main and clean.
	write(t, p.Dir, "README.md", "local edit\n")
	if err := Merge(ctx, p, wt, branch, "Merge", "Gotong"); err == nil || !strings.Contains(err.Error(), "not committed") {
		t.Errorf("merge into a dirty folder: %v", err)
	}
	git(ctx, p.Dir, "checkout", "--", "README.md")
	if err := Merge(ctx, p, wt, branch, "Merge gotong task", "Gotong"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(p.Dir, "notes/a.md")); err != nil {
		t.Error("merged file missing in the project folder")
	}
	if err := RemoveWorktree(ctx, p, wt, branch, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(wt); err == nil {
		t.Error("worktree still there")
	}
	if err := RemoveWorktree(ctx, p, wt, branch, false); err != nil {
		t.Errorf("removing again: %v", err)
	}
}

func TestSyncWithBaseConflict(t *testing.T) {
	p := repo(t)
	ctx := context.Background()
	wt := filepath.Join(t.TempDir(), "task")
	branch := "gotong/conflict-1"
	if err := AddWorktree(ctx, p, branch, wt); err != nil {
		t.Fatal(err)
	}
	write(t, wt, "README.md", "from the task\n")
	if _, err := Keep(ctx, wt, "task edit", "@coder"); err != nil {
		t.Fatal(err)
	}
	// main changes the same line meanwhile.
	write(t, p.Dir, "README.md", "from main\n")
	git(ctx, p.Dir, append(identity("you"), "commit", "--quiet", "-am", "main edit")...)

	if err := Merge(ctx, p, wt, branch, "Merge", "Gotong"); err == nil || !strings.Contains(err.Error(), "conflicts") {
		t.Fatalf("merge with a conflict: %v", err)
	}
	if out, _ := git(ctx, p.Dir, "status", "--porcelain"); strings.TrimSpace(out) != "" {
		t.Errorf("project folder left changed: %s", out)
	}

	msg, err := SyncWithBase(ctx, wt, p.Base, "@coder")
	if err != nil || !strings.Contains(msg, "README.md") {
		t.Fatalf("sync: %q %v", msg, err)
	}
	c, _ := ReadChanges(ctx, wt, p.Base)
	if !c.Merging || len(c.Conflicts) != 1 {
		t.Fatalf("conflict state: %+v", c)
	}
	if _, err := Keep(ctx, wt, "fix", "@coder"); err == nil {
		t.Error("kept with a conflict")
	}
	write(t, wt, "README.md", "from both\n")
	if _, err := Keep(ctx, wt, "Merge main into the task", "@coder"); err != nil {
		t.Fatal(err)
	}
	if err := Merge(ctx, p, wt, branch, "Merge", "Gotong"); err != nil {
		t.Fatalf("merge after sync: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(p.Dir, "README.md")); string(b) != "from both\n" {
		t.Errorf("README = %q", b)
	}

	// Undo cancels an open merge.
	wt2 := filepath.Join(t.TempDir(), "task2")
	AddWorktree(ctx, p, "gotong/two", wt2)
	write(t, wt2, "README.md", "two\n")
	Keep(ctx, wt2, "two", "@coder")
	write(t, p.Dir, "README.md", "main again\n")
	git(ctx, p.Dir, append(identity("you"), "commit", "--quiet", "-am", "main again")...)
	if msg, _ := SyncWithBase(ctx, wt2, p.Base, "@coder"); !strings.Contains(msg, "Conflicts") {
		t.Fatalf("sync 2: %s", msg)
	}
	if err := Undo(ctx, wt2); err != nil {
		t.Fatal(err)
	}
	if c, _ := ReadChanges(ctx, wt2, p.Base); c.Merging || c.Dirty() {
		t.Errorf("after undo: %+v", c)
	}
}

func TestPreviewCommand(t *testing.T) {
	for _, ok := range []string{"", "npx vite --port {port}", "python3 -m http.server {port} --bind 127.0.0.1", "npm ci"} {
		if err := checkCommand("preview command", ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"npm ci && npm run dev", "serve | tee log", "echo $HOME", "sh -c 'x'", "a;b", "a > out", "`id`", strings.Repeat("x", 301)} {
		if checkCommand("preview command", bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	got := PreviewArgs("npx  vite --port {port} --strictPort", 41234)
	if strings.Join(got, "|") != "npx|vite|--port|41234|--strictPort" {
		t.Errorf("args = %q", got)
	}
}

// git (and the hooks and aliases it may run) gets the server's environment
// without Gotong's secrets.
func TestGitEnvHasNoSecrets(t *testing.T) {
	p := repo(t)
	t.Setenv("OPENROUTER_API_KEY", "sk-or-secret")
	t.Setenv("GOTONG_TOKEN", "gts_secret")
	if out, err := git(context.Background(), p.Dir, "config", "alias.showenv", "!env"); err != nil {
		t.Fatal(err, out)
	}
	out, err := git(context.Background(), p.Dir, "showenv")
	if err != nil {
		t.Fatal(err, out)
	}
	if !strings.Contains(out, "GIT_TERMINAL_PROMPT=0") {
		t.Fatalf("alias output is not git's environment:\n%s", out)
	}
	for _, k := range []string{"OPENROUTER_API_KEY=", "GOTONG_TOKEN="} {
		if strings.Contains(out, k) {
			t.Errorf("%s reached git", k)
		}
	}
}
