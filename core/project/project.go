// Package project runs the git side of coding tasks. A project is a git
// folder on the server with a base branch. Each task (a thread in a
// project's channel) gets its own worktree on its own branch, so agents in
// different tasks never change the same files. Changes are kept (commit),
// undone, merged into the base branch or pushed from here.
//
// Only fixed git commands run (no shell), with a time limit, with
// GIT_TERMINAL_PROMPT=0 so nothing waits for a password.
package project

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/aslamabdurrohim/gotong/core/childenv"
)

// Project is a git folder agents can work on.
type Project struct {
	Name string `json:"name"` // short, like gotong or idx-bot
	Dir  string `json:"dir"`  // absolute path of the git folder
	Base string `json:"base"` // branch tasks start from and merge into
	// Preview starts the project's web page for testing in a coding task,
	// like "npx vite --port {port}". {port} is a free port Gotong picks
	// (also in $PORT). Run without a shell. Empty: no preview.
	Preview string `json:"preview,omitempty"`
	// PreviewSetup runs once in a task's folder before its first preview,
	// like "npm ci" (a new worktree has no node_modules). Optional.
	PreviewSetup string `json:"previewSetup,omitempty"`
}

var (
	nameRE   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	branchRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,100}$`)
)

// gitTimeout is the longest one git command may take (a push can be slow).
const gitTimeout = 2 * time.Minute

// MaxDiff is how much of a diff is returned (bytes); the rest is cut.
const MaxDiff = 200_000

// Check tidies and checks a project: a short name, an absolute folder that
// is the top of a git repository, and an existing base branch (default: the
// folder's current branch).
func Check(ctx context.Context, p Project) (Project, error) {
	p.Name = strings.ToLower(strings.TrimSpace(p.Name))
	p.Dir = strings.TrimSpace(p.Dir)
	p.Base = strings.TrimSpace(p.Base)
	p.Preview = strings.Join(strings.Fields(p.Preview), " ")
	p.PreviewSetup = strings.Join(strings.Fields(p.PreviewSetup), " ")
	if err := checkCommand("preview command", p.Preview); err != nil {
		return p, err
	}
	if err := checkCommand("preview setup", p.PreviewSetup); err != nil {
		return p, err
	}
	if p.PreviewSetup != "" && p.Preview == "" {
		return p, errors.New("preview setup: give a preview command too")
	}
	if !nameRE.MatchString(p.Name) {
		return p, errors.New("name: use 1-40 small letters, digits and -, like my-app")
	}
	if !filepath.IsAbs(p.Dir) {
		return p, errors.New("folder: give the full path, like /Users/you/code/my-app")
	}
	p.Dir = filepath.Clean(p.Dir)
	if st, err := os.Stat(p.Dir); err != nil || !st.IsDir() {
		return p, fmt.Errorf("folder: %s is not a folder on the server", p.Dir)
	}
	top, err := git(ctx, p.Dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return p, fmt.Errorf("folder: %s is not a git repository", p.Dir)
	}
	real, _ := filepath.EvalSymlinks(p.Dir)
	if top = strings.TrimSpace(top); top != p.Dir && top != real {
		return p, fmt.Errorf("folder: give the top of the repository (%s)", top)
	}
	if p.Base == "" {
		cur, err := git(ctx, p.Dir, "symbolic-ref", "--short", "HEAD")
		if err != nil {
			return p, errors.New("base branch: the folder is not on a branch; give one")
		}
		p.Base = strings.TrimSpace(cur)
	}
	if !validBranch(p.Base) {
		return p, fmt.Errorf("base branch: %q is not a branch name", p.Base)
	}
	if _, err := git(ctx, p.Dir, "rev-parse", "--verify", "--quiet", "refs/heads/"+p.Base); err != nil {
		return p, fmt.Errorf("base branch: %q does not exist in %s", p.Base, p.Dir)
	}
	return p, nil
}

func validBranch(b string) bool {
	return branchRE.MatchString(b) && !strings.Contains(b, "..") && !strings.HasSuffix(b, ".lock") &&
		!strings.HasSuffix(b, "/") && !strings.Contains(b, "//")
}

// BranchName makes a task's branch name from its title and id, like
// gotong/add-login-page-a1b2.
func BranchName(title, id string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(title) {
		if r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
		if b.Len() >= 30 {
			break
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		slug = "task"
	}
	tail := strings.Map(func(r rune) rune {
		if r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return unicode.ToLower(r)
		}
		return -1
	}, id)
	if len(tail) > 4 {
		tail = tail[len(tail)-4:]
	}
	return "gotong/" + slug + "-" + tail
}

// git runs one git command in dir and returns its output; on failure the
// error has the output.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(childenv.Without(os.Environ()), "GIT_TERMINAL_PROMPT=0", "GIT_EDITOR=true", "LC_ALL=C")
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return out.String(), fmt.Errorf("git %s: stopped after %s", args[0], gitTimeout)
	}
	if err != nil {
		msg := strings.TrimSpace(out.String())
		if len(msg) > 2000 {
			msg = msg[len(msg)-2000:]
		}
		return out.String(), fmt.Errorf("git %s: %s", args[0], msg)
	}
	return out.String(), nil
}

// identity is the author of commits Gotong makes.
func identity(who string) []string {
	if who == "" {
		who = "Gotong"
	}
	return []string{"-c", "user.name=" + who, "-c", "user.email=gotong@localhost"}
}

// AddWorktree makes a new worktree at dir on a new branch from the base.
func AddWorktree(ctx context.Context, p Project, branch, dir string) error {
	if !validBranch(branch) {
		return fmt.Errorf("branch %q is not valid", branch)
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	_, err := git(ctx, p.Dir, "worktree", "add", "-b", branch, dir, p.Base)
	return err
}

// RemoveWorktree removes a task's worktree (and its branch, if
// deleteBranch). A worktree that is already gone is fine.
func RemoveWorktree(ctx context.Context, p Project, dir, branch string, deleteBranch bool) error {
	if _, err := os.Stat(dir); err == nil {
		if _, err := git(ctx, p.Dir, "worktree", "remove", "--force", dir); err != nil {
			return err
		}
	}
	_, _ = git(ctx, p.Dir, "worktree", "prune")
	if deleteBranch {
		if _, err := git(ctx, p.Dir, "branch", "-D", branch); err != nil {
			return err
		}
	}
	return nil
}

// FileStat is one changed file.
type FileStat struct {
	Path    string `json:"path"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Binary  bool   `json:"binary,omitempty"`
}

// Changes is what a task changed.
type Changes struct {
	// Files and Diff: changes not kept yet (against the last commit).
	Files []FileStat `json:"files"`
	Diff  string     `json:"diff"`
	Cut   bool       `json:"cut,omitempty"` // Diff was longer than MaxDiff
	// Kept are the task's commits that are not in the base branch yet,
	// newest first ("abc1234 message").
	Kept []string `json:"kept"`
	// Conflicts: files with merge conflicts (after SyncWithBase).
	Conflicts []string `json:"conflicts,omitempty"`
	Merging   bool     `json:"merging,omitempty"`
}

// Dirty reports whether there are changes that are not kept.
func (c Changes) Dirty() bool { return len(c.Files) > 0 || c.Merging }

// ReadChanges returns a worktree's changes. New files count too.
func ReadChanges(ctx context.Context, dir, base string) (Changes, error) {
	var c Changes
	c.Merging = merging(ctx, dir)
	c.Conflicts = conflicts(ctx, dir)
	// "intent to add" makes new files show in git diff (nothing is
	// staged). Not during a merge: it would mark conflicts as resolved.
	if !c.Merging {
		if _, err := git(ctx, dir, "add", "--all", "--intent-to-add"); err != nil {
			return c, err
		}
	}
	num, err := git(ctx, dir, "diff", "--no-ext-diff", "--numstat", "HEAD")
	if err != nil {
		return c, err
	}
	for _, line := range strings.Split(strings.TrimSpace(num), "\n") {
		f := strings.SplitN(line, "\t", 3)
		if len(f) != 3 {
			continue
		}
		fs := FileStat{Path: f[2]}
		if f[0] == "-" {
			fs.Binary = true
		} else {
			fs.Added, _ = strconv.Atoi(f[0])
			fs.Removed, _ = strconv.Atoi(f[1])
		}
		c.Files = append(c.Files, fs)
	}
	if len(c.Files) > 0 {
		diff, err := git(ctx, dir, "diff", "--no-ext-diff", "--no-color", "HEAD")
		if err != nil {
			return c, err
		}
		if len(diff) > MaxDiff {
			diff, c.Cut = diff[:MaxDiff], true
		}
		c.Diff = diff
	}
	if log, err := git(ctx, dir, "log", "--oneline", "--no-decorate", "-n", "50", base+"..HEAD", "--"); err == nil {
		for _, l := range strings.Split(strings.TrimSpace(log), "\n") {
			if l != "" {
				c.Kept = append(c.Kept, l)
			}
		}
	}
	return c, nil
}

func merging(ctx context.Context, dir string) bool {
	_, err := git(ctx, dir, "rev-parse", "--quiet", "--verify", "MERGE_HEAD")
	return err == nil
}

func conflicts(ctx context.Context, dir string) []string {
	out, _ := git(ctx, dir, "diff", "--name-only", "--diff-filter=U")
	var fs []string
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if l != "" {
			fs = append(fs, l)
		}
	}
	return fs
}

// ErrNothing: there is nothing to keep.
var ErrNothing = errors.New("there are no changes to keep")

// Keep commits all changes in the worktree (also finishing a merge from
// SyncWithBase). Hooks don't run. Returns the new commit's short id.
func Keep(ctx context.Context, dir, message, author string) (string, error) {
	if _, err := git(ctx, dir, "add", "--all"); err != nil {
		return "", err
	}
	if !merging(ctx, dir) {
		if _, err := git(ctx, dir, "diff", "--cached", "--quiet"); err == nil {
			return "", ErrNothing
		}
	}
	// A file that still has conflict markers is refused.
	if out, err := git(ctx, dir, "diff", "--cached", "--check"); err != nil && strings.Contains(out, "conflict marker") {
		return "", fmt.Errorf("a file still has merge conflict markers (<<<<<<<): fix it first\n%s", firstLines(out, 5))
	}
	message = strings.TrimSpace(message)
	if message == "" {
		message = "Gotong task"
	}
	args := append(identity(author), "commit", "--no-verify", "--quiet", "-m", message)
	if _, err := git(ctx, dir, args...); err != nil {
		return "", err
	}
	sha, err := git(ctx, dir, "rev-parse", "--short", "HEAD")
	return strings.TrimSpace(sha), err
}

// Undo throws away the changes that are not kept (and a merge in progress).
func Undo(ctx context.Context, dir string) error {
	if merging(ctx, dir) {
		if _, err := git(ctx, dir, "merge", "--abort"); err != nil {
			return err
		}
	}
	if _, err := git(ctx, dir, "reset", "--quiet", "--hard", "HEAD"); err != nil {
		return err
	}
	_, err := git(ctx, dir, "clean", "--quiet", "-fd")
	return err
}

// ErrNotKept: the worktree has changes that are not kept.
var ErrNotKept = errors.New("this task has changes that are not kept: Keep or Undo them first")

func clean(ctx context.Context, dir string) error {
	out, err := git(ctx, dir, "status", "--porcelain")
	if err != nil {
		return err
	}
	if strings.TrimSpace(out) != "" {
		return ErrNotKept
	}
	return nil
}

// SyncWithBase merges the base branch into the task's branch, so the task
// has the newest code (and a later merge has no conflicts). On a conflict
// the merge stays open: the files have conflict markers to fix, then Keep
// finishes it (or Undo cancels it). It returns what happened, in words.
func SyncWithBase(ctx context.Context, dir, base, author string) (string, error) {
	if err := clean(ctx, dir); err != nil {
		return "", err
	}
	args := append(identity(author), "merge", "--no-verify", "--no-edit", base)
	out, err := git(ctx, dir, args...)
	if err == nil {
		if strings.Contains(out, "Already up to date") {
			return "The task already has the newest " + base + ".", nil
		}
		return "Merged the newest " + base + " into the task. Run the checks again.", nil
	}
	if fs := conflicts(ctx, dir); len(fs) > 0 {
		return "Conflicts with " + base + " in: " + strings.Join(fs, ", ") +
			". Fix each file (remove the <<<<<<< ======= >>>>>>> markers), run the checks, then the user keeps the changes.", nil
	}
	return "", err
}

// Merge merges a task's branch into the project's base branch, in the
// project folder. The folder must be on the base branch with no
// uncommitted changes to tracked files. On a conflict nothing changes.
func Merge(ctx context.Context, p Project, dir, branch, message, author string) error {
	if err := clean(ctx, dir); err != nil {
		return err
	}
	cur, err := git(ctx, p.Dir, "symbolic-ref", "--short", "HEAD")
	if err != nil || strings.TrimSpace(cur) != p.Base {
		return fmt.Errorf("the project folder %s is not on %s (it is on %s): switch it back first", p.Dir, p.Base, strings.TrimSpace(cur))
	}
	if out, err := git(ctx, p.Dir, "status", "--porcelain", "--untracked-files=no"); err != nil || strings.TrimSpace(out) != "" {
		return fmt.Errorf("the project folder %s has changes that are not committed: commit or stash them first", p.Dir)
	}
	args := append(identity(author), "merge", "--no-ff", "--no-verify", "-m", message, branch)
	if _, err := git(ctx, p.Dir, args...); err != nil {
		fs := conflicts(ctx, p.Dir)
		_, _ = git(ctx, p.Dir, "merge", "--abort")
		if len(fs) > 0 {
			return fmt.Errorf("conflicts with %s in %s: ask the agent to sync the task with %s first", p.Base, strings.Join(fs, ", "), p.Base)
		}
		return err
	}
	return nil
}

// Push pushes a task's branch to the origin remote (to open a pull
// request there). It returns git's output, which often has the link.
func Push(ctx context.Context, dir, branch string) (string, error) {
	if err := clean(ctx, dir); err != nil {
		return "", err
	}
	out, err := git(ctx, dir, "push", "--set-upstream", "origin", branch)
	return strings.TrimSpace(out), err
}

func firstLines(s string, n int) string {
	lines := strings.SplitN(strings.TrimSpace(s), "\n", n+1)
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, "\n")
}

// checkCommand checks a preview command: one program and its arguments,
// run without a shell, so no pipes, &&, quotes or $VARIABLES.
func checkCommand(field, cmd string) error {
	if cmd == "" {
		return nil
	}
	if len(cmd) > 300 {
		return fmt.Errorf("%s: keep it under 300 characters", field)
	}
	if strings.ContainsAny(cmd, "|&;<>`$\"'\\") {
		return fmt.Errorf("%s: one program and its arguments only; Gotong runs it without a shell, so no |, &&, ;, quotes or $VARIABLES (use {port} for the port)", field)
	}
	return nil
}

// PreviewArgs splits a preview command into its program and arguments,
// with {port} filled in.
func PreviewArgs(cmd string, port int) []string {
	f := strings.Fields(cmd)
	for i := range f {
		f[i] = strings.ReplaceAll(f[i], "{port}", strconv.Itoa(port))
	}
	return f
}
