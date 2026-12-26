// Package codeagent hands a coding job to a coding agent program (Claude
// Code, Codex; see Provider), run in a coding task's own folder (its git
// worktree). The comments below are about Claude Code; codex.go has Codex's
// rules.
//
// Claude Code (`claude -p`) runs in the task's folder. Claude Code works on the
// user's own Claude subscription, so Gotong removes Anthropic API keys from
// its environment: with one set, Claude Code would bill the API instead.
//
// What Claude Code may do is fixed here, not by the model that asks: it
// reads and edits files in the folder; it runs shell commands only when the
// user allowed that in Settings → Projects.
package codeagent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Settings are the user's choices (Settings → Projects → Claude Code).
type Settings struct {
	Enabled bool `json:"enabled"`
	// Command is the claude program: a name found in PATH or a full path
	// (default "claude").
	Command string `json:"command,omitempty"`
	// AllowShell lets Claude Code run shell commands (builds, tests, git)
	// in the task's folder. Off: it only reads and edits files.
	AllowShell bool `json:"allowShell,omitempty"`
	// Minutes is how long one job may take (default DefaultMinutes).
	Minutes int `json:"minutes,omitempty"`
	// Model is passed as --model (an alias like opus or sonnet, or a full
	// model name). Empty: Claude Code's own default, which on some plans
	// needs extra usage credits.
	Model string `json:"model,omitempty"`
}

const (
	DefaultCommand = "claude"
	DefaultMinutes = 20
	MaxMinutes     = 60
	// MaxPrompt is the longest job an agent may send.
	MaxPrompt = 20_000
	// MaxAnswer is how much of Claude Code's answer goes back to the agent.
	MaxAnswer = 20_000
	// MaxJobs is how many jobs run at once on this server.
	MaxJobs = 2
)

// Normal returns s with defaults filled in, or an error for values out of range.
func (s Settings) Normal() (Settings, error) {
	s.Command = strings.TrimSpace(s.Command)
	if s.Command == "" {
		s.Command = DefaultCommand
	}
	if strings.ContainsAny(s.Command, "\n\r\x00") {
		return s, errors.New("the program name has a line break in it")
	}
	if s.Minutes == 0 {
		s.Minutes = DefaultMinutes
	}
	s.Model = strings.TrimSpace(s.Model)
	if s.Model != "" && !modelRE.MatchString(s.Model) {
		return s, errors.New("model: use a model name like opus, gpt-5-codex or anthropic/claude-sonnet-5-5 (letters, digits, . - _ / : #)")
	}
	if s.Minutes < 1 || s.Minutes > MaxMinutes {
		return s, fmt.Errorf("time limit: 1 to %d minutes", MaxMinutes)
	}
	return s, nil
}

// modelRE is what a --model value may look like (never an option).
// "/", ":" and "#" are for provider/model#variant names (OpenCode); the first
// character is a letter or digit, so a model name is never read as a flag.
var modelRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._\[\]/:#-]{0,119}$`)

// Timeout is how long one job may take.
func (s Settings) Timeout() time.Duration {
	n, err := s.Normal()
	if err != nil {
		n.Minutes = DefaultMinutes
	}
	return time.Duration(n.Minutes) * time.Minute
}

// The tools Claude Code may use without asking. A bare tool name ("Read")
// allows that tool on every path, so file tools are limited to the task's
// folder ("./**"). Editing tools (Write, MultiEdit, NotebookEdit) follow the
// Edit rule. Glob, Grep and LS only list and search; Claude Code applies
// the Read deny rules below to them too.
var (
	readTools  = []string{"Read(./**)", "Glob", "Grep", "LS"}
	editTools  = []string{"Edit(./**)"}
	shellTools = []string{"Bash"}
	// neverTools are refused even with AllowShell: nothing leaves the
	// folder or the machine on Claude Code's own initiative.
	neverTools = []string{"WebFetch", "WebSearch"}
	// privateDirs are never read or changed, even if a rule above is wider
	// than meant: keys, Claude Code's own settings (a hook there would run
	// commands on the next job), and Gotong's program folder.
	privateDirs = []string{"~/.ssh", "~/.claude", "~/.gotong", "~/.aws", "~/.config/gotong", "~/.gnupg"}
)

// ArgsIn returns the claude arguments for one job that works in the folder
// cwd. The job itself goes in on standard input, so a job that starts with
// "-" can't be read as a flag. private are more folders to keep Claude Code
// out of (Gotong's data folder, which holds secrets.json). A task's folder
// is inside Gotong's data folder (data/worktrees/…), so a private folder
// that holds cwd is not denied whole: everything in it is, except the
// path down to cwd (see privateRules).
func ArgsIn(s Settings, cwd string, private ...string) []string {
	allowed := append(append([]string(nil), readTools...), editTools...)
	denied := append([]string(nil), neverTools...)
	if s.AllowShell {
		allowed = append(allowed, shellTools...)
	} else {
		denied = append(denied, shellTools...)
	}
	home, _ := os.UserHomeDir()
	dirs := append([]string(nil), private...)
	for _, d := range privateDirs {
		if home != "" {
			d = filepath.Join(home, strings.TrimPrefix(d, "~/"))
		}
		dirs = append(dirs, d)
	}
	seen := map[string]bool{}
	for _, d := range dirs {
		if d == "" || !filepath.IsAbs(d) {
			continue
		}
		for _, p := range privateRules(filepath.Clean(d), cwd) {
			if !seen[p] {
				seen[p] = true
				denied = append(denied, "Read("+p+")", "Edit("+p+")")
			}
		}
	}
	args := []string{
		"-p",
		"--output-format", "json",
		// Edits in the working folder go ahead; anything not allowed
		// below is refused, since nobody is there to answer a question.
		"--permission-mode", "acceptEdits",
		"--allowedTools", strings.Join(allowed, ","),
		"--disallowedTools", strings.Join(denied, ","),
		// Only the user's own settings (~/.claude), and no MCP servers.
		// Without these, claude -p also uses the folder's
		// .claude/settings.json (hooks: any command; permissions) and
		// .mcp.json (servers it starts). Agents in the task can write
		// those files, so they could run anything on the server, even
		// with shell commands off.
		"--setting-sources", "user",
		"--strict-mcp-config",
		// Jobs are one-off: don't keep their transcripts.
		"--no-session-persistence",
	}
	if s.Model != "" {
		args = append(args, "--model", s.Model)
	}
	return args
}

// privateRules are the path patterns that keep Claude Code out of dir. When
// cwd (the task's folder) is inside dir, each step down to cwd allows only
// that one folder: the files and folders next to it are denied by name, as
// they are when the job starts. Deny rules win over allow rules, so a
// whole-folder deny would also block the task itself.
//
// Links are resolved first (on a Mac /tmp is /private/tmp), so the two paths
// compare as they are on disk. The rules are written for the real path and
// also for dir as it was given.
func privateRules(dir, cwd string) []string {
	rdir := realPath(dir)
	out := rulesIn(rdir, realPath(cwd))
	if given := filepath.Clean(dir); given != rdir {
		real := rulePath(rdir)
		for _, r := range append([]string(nil), out...) {
			out = append(out, rulePath(given)+strings.TrimPrefix(r, real))
		}
	}
	return out
}

// realPath is p with links resolved. A path that is not there yet keeps
// its resolved parent.
func realPath(p string) string {
	p = filepath.Clean(p)
	if p == "." || p == "" {
		return p
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	parent := filepath.Dir(p)
	if parent == p {
		return p
	}
	return filepath.Join(realPath(parent), filepath.Base(p))
}

func rulesIn(dir, cwd string) []string {
	rel, err := filepath.Rel(dir, cwd)
	if cwd == "." || err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return []string{rulePath(dir) + "/**"}
	}
	var out []string
	cur := dir
	for _, step := range strings.Split(filepath.ToSlash(rel), "/") {
		// Each other file and folder here by name. Not "cur/*": Claude
		// Code reads rules like .gitignore, where a denied folder denies
		// everything in it, so "*" would also deny the task's own folder.
		entries, _ := os.ReadDir(cur)
		for _, e := range entries {
			if e.Name() == step {
				continue
			}
			p := rulePath(filepath.Join(cur, e.Name()))
			out = append(out, p)
			if e.IsDir() {
				out = append(out, p+"/**")
			}
		}
		cur = filepath.Join(cur, step)
	}
	return out
}

// rulePath writes an absolute path for Claude Code's rules: "//" starts an
// absolute path there, and the rule list is split on spaces and commas, so
// those (and brackets) become "?", which matches any one character.
func rulePath(p string) string {
	p = "/" + filepath.ToSlash(p)
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(" ,\t\n()[]", r) {
			return '?'
		}
		return r
	}, p)
}

// privateEnv are removed from Claude Code's environment: Gotong's own keys,
// and Anthropic API credentials (with one, Claude Code bills the API, not
// the user's subscription). CLAUDECODE marks a Claude Code session and
// makes a nested claude refuse to start.
var privateEnv = map[string]bool{
	"OPENROUTER_API_KEY":   true,
	"TAVILY_API_KEY":       true,
	"ANTHROPIC_API_KEY":    true,
	"ANTHROPIC_AUTH_TOKEN": true,
	"CLAUDECODE":           true,
}

// Env is the environment for Claude Code, from the server's own.
func Env(parent []string) []string {
	out := make([]string, 0, len(parent))
	for _, kv := range parent {
		k, _, _ := strings.Cut(kv, "=")
		if privateEnv[strings.ToUpper(k)] {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// Result is what one job came to.
type Result struct {
	Answer  string        // Claude Code's last message
	Failed  bool          // Claude Code said it did not finish (is_error)
	Turns   int           // its steps
	Elapsed time.Duration //
}

// output is the part of `claude -p --output-format json` we read.
type output struct {
	Type     string `json:"type"`
	Subtype  string `json:"subtype"`
	IsError  bool   `json:"is_error"`
	Result   string `json:"result"`
	NumTurns int    `json:"num_turns"`
}

// Parse reads claude's JSON answer. Some versions print a JSON array of
// messages ending with the result; others print only the result object.
func Parse(out []byte) (Result, error) {
	out = bytes.TrimSpace(out)
	var one output
	if len(out) > 0 && out[0] == '[' {
		var all []output
		if err := json.Unmarshal(out, &all); err != nil {
			return Result{}, fmt.Errorf("Claude Code's answer is not JSON: %w", err)
		}
		found := false
		for _, m := range all {
			if m.Type == "result" {
				one, found = m, true
			}
		}
		if !found {
			return Result{}, errors.New("Claude Code's answer has no result")
		}
	} else if err := json.Unmarshal(out, &one); err != nil {
		return Result{}, fmt.Errorf("Claude Code's answer is not JSON: %w", err)
	}
	r := Result{Answer: strings.TrimSpace(one.Result), Failed: one.IsError, Turns: one.NumTurns}
	if r.Answer == "" && one.Subtype != "" && one.Subtype != "success" {
		r.Answer = "(stopped: " + one.Subtype + ")"
	}
	return r, nil
}

// jobs limits how many jobs run at once.
var jobs = make(chan struct{}, MaxJobs)

// ErrOff means Claude Code is not turned on in Settings → Projects.
var ErrOff = errors.New("Claude Code is turned off. The user can turn it on in Settings → Projects")

// Run runs one Claude Code job in dir and waits for it (up to the
// settings' time limit or ctx). The caller checks dir is the task's own
// folder. private are folders Claude Code must never read or change, like
// Gotong's data folder (its default place depends on how the server was
// started).
func Run(ctx context.Context, s Settings, dir, job string, private ...string) (Result, error) {
	return Claude.Run(ctx, s, dir, job, private...)
}

// Run runs one job with this provider's program in dir and waits for it.
func (p Provider) Run(ctx context.Context, s Settings, dir, job string, private ...string) (Result, error) {
	if !s.Enabled {
		return Result{}, p.errOff()
	}
	if s.Command == "" {
		s.Command = p.Command
	}
	s, err := s.Normal()
	if err != nil {
		return Result{}, err
	}
	job = strings.TrimSpace(job)
	if job == "" {
		return Result{}, fmt.Errorf("job: say what %s should do", p.Name)
	}
	if len(job) > MaxPrompt {
		return Result{}, fmt.Errorf("job: at most %d characters", MaxPrompt)
	}
	path, err := exec.LookPath(s.Command)
	if err != nil {
		return Result{}, fmt.Errorf("%s program %q not found (Gotong looks in: %s). Set its full path in Settings → Projects", p.Name, s.Command, os.Getenv("PATH"))
	}
	args, err := p.args(s, dir, append(private, os.Getenv("GOTONG_HOME")), job)
	if err != nil {
		return Result{}, err
	}

	select {
	case jobs <- struct{}{}:
		defer func() { <-jobs }()
	case <-ctx.Done():
		return Result{}, ctx.Err()
	}

	ctx, cancel := context.WithTimeout(ctx, s.Timeout())
	defer cancel()
	start := time.Now()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = dir
	cmd.Env = p.env(os.Environ())
	cmd.Stdin = strings.NewReader(job)
	var stdout, stderr limitedBuffer
	stdout.max, stderr.max = 8<<20, 64<<10
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = 10 * time.Second
	ownGroup(cmd)
	runErr := cmd.Run()
	elapsed := time.Since(start)

	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return Result{Elapsed: elapsed}, fmt.Errorf("%s was stopped at the time limit of %d minutes; its edits so far stay in the task", p.Name, s.Minutes)
	}
	if err := ctx.Err(); err != nil {
		return Result{Elapsed: elapsed}, err
	}
	r, perr := p.parse(stdout.Bytes())
	r.Elapsed = elapsed
	if perr != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if runErr != nil {
			return r, fmt.Errorf("%s failed (%v): %s", p.Name, runErr, cut(msg, 2000))
		}
		return r, fmt.Errorf("%v: %s", perr, cut(msg, 2000))
	}
	if runErr != nil && r.Answer == "" {
		// It stopped with an error and said nothing in its answer: its
		// error message (a sign-in problem, say) is the useful part.
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = runErr.Error()
		}
		return r, fmt.Errorf("%s failed (%v): %s", p.Name, runErr, cut(msg, 2000))
	}
	r.Answer = cut(r.Answer, MaxAnswer)
	return r, nil
}

// Version runs `claude --version`, to check the program in Settings.
func Version(ctx context.Context, command string) (string, error) {
	return Claude.Version(ctx, command)
}

// Version runs the program with --version, to check it in Settings.
func (p Provider) Version(ctx context.Context, command string) (string, error) {
	if strings.TrimSpace(command) == "" {
		command = p.Command
	}
	s, err := Settings{Command: command}.Normal()
	if err != nil {
		return "", err
	}
	path, err := exec.LookPath(s.Command)
	if err != nil {
		return "", fmt.Errorf("program %q not found (Gotong looks in: %s); use its full path, e.g. the output of `which %s`", s.Command, os.Getenv("PATH"), p.Command)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version")
	cmd.Env = p.env(os.Environ())
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s --version failed: %v %s", s.Command, err, cut(strings.TrimSpace(string(out)), 500))
	}
	return cut(strings.TrimSpace(string(out)), 200), nil
}

func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "\n…(cut)"
}

// limitedBuffer keeps the first max bytes and drops the rest.
type limitedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if room := b.max - b.buf.Len(); room > 0 {
		if len(p) > room {
			b.buf.Write(p[:room])
		} else {
			b.buf.Write(p)
		}
	}
	return len(p), nil
}

func (b *limitedBuffer) Bytes() []byte  { b.mu.Lock(); defer b.mu.Unlock(); return b.buf.Bytes() }
func (b *limitedBuffer) String() string { return string(b.Bytes()) }
