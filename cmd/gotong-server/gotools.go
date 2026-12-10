package main

// gotong-server gotools [-readonly] <folder>: a small MCP server (stdio) that lets
// agents build and test a Go project in one folder. It runs only fixed go
// commands (no shell, no free-form commands), in that folder, with a time
// limit, and returns the output. Add it in Gotong's Tools dialog as a
// program: command = the gotong-server path, arguments = gotools <folder>.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	goToolTimeout = 3 * time.Minute
	goToolOutput  = 8000 // characters of output kept (the end)
)

// testFilter is what go_test accepts as -run: a test name pattern.
var testFilter = regexp.MustCompile(`^[A-Za-z0-9_|^$.*+?()\[\]/-]{1,200}$`)

type goTools struct {
	dir string
	now func() time.Time
}

type noArgs struct{}

type searchArgs struct {
	Pattern string `json:"pattern" jsonschema:"text or Go regular expression to find in the files, e.g. builderHint or func.*Send"`
	Files   string `json:"files,omitempty" jsonschema:"only files whose name matches this pattern, e.g. *.go or *_test.go; a pattern with / matches against the file's path from the project folder, with ** for any folders (default: all text files)"`
}

type readArgs struct {
	Path string `json:"path" jsonschema:"file to read, relative to the project folder, e.g. frontend/src/main.js"`
	From int    `json:"from,omitempty" jsonschema:"first line to show (1 = the first line of the file; default 1)"`
	To   int    `json:"to,omitempty" jsonschema:"last line to show (default from+199; at most 400 lines per call)"`
}

type testArgs struct {
	Run      string `json:"run,omitempty" jsonschema:"only run tests matching this pattern (go test -run), e.g. TestAdd"`
	Packages string `json:"packages,omitempty" jsonschema:"relative package pattern starting with ./, e.g. ./... or ./core/... (default: ./...)"`
}

type fmtArgs struct {
	Fix   bool     `json:"fix,omitempty" jsonschema:"true rewrites the files (gofmt -w); false only lists unformatted files"`
	Paths []string `json:"paths,omitempty" jsonschema:"files or folders to format, relative to the project (only with fix=true)"`
}

type gitLogArgs struct {
	Ref   string `json:"ref,omitempty" jsonschema:"branch or commit, e.g. origin/main, main or HEAD~5 (default: HEAD, the current branch)"`
	Count int    `json:"count,omitempty" jsonschema:"how many commits (default 15, at most 50)"`
	Fetch bool   `json:"fetch,omitempty" jsonschema:"true fetches origin first (needs the network), so origin/main is up to date"`
}

type builderArgs struct {
	Packages string `json:"packages,omitempty" jsonschema:"relative package pattern starting with ./, e.g. ./... or ./core/... (default: ./...)"`
}

type vetArgs struct {
	Packages string `json:"packages,omitempty" jsonschema:"relative package pattern starting with ./, e.g. ./... or ./core/... (default: ./...)"`
}

func goToolsCmd(args []string) {
	readOnly := len(args) > 0 && args[0] == "-readonly"
	if readOnly {
		args = args[1:]
	}
	if len(args) != 1 {
		fatal(errors.New("usage: gotong-server gotools [-readonly] <project folder>"))
	}
	dir, err := checkProjectDir(args[0])
	if err != nil {
		fatal(err)
	}
	s := newGoToolsServer(&goTools{dir: dir, now: time.Now}, readOnly)
	if err := s.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		fmt.Fprintln(os.Stderr, "gotools:", err)
		os.Exit(1)
	}
}

// newGoToolsServer makes the MCP server. readOnly (for reviewer agents)
// leaves out everything that changes the project's files: go_mod_tidy and
// gofmt's fix. go_build never writes into the folder (binaries go to a
// temporary folder), and go builds don't change go.mod (-mod=readonly is
// Go's default).
func newGoToolsServer(g *goTools, readOnly bool) *mcp.Server {
	name := "gotools"
	if readOnly {
		name = "gotools (read-only)"
	}
	s := mcp.NewServer(&mcp.Implementation{Name: name, Version: Version}, nil)
	in := " in " + g.dir
	mcp.AddTool(s, &mcp.Tool{Name: "go_build", Description: "Compile the Go project" + in + " (go build, default ./...). Returns the compiler output."},
		func(ctx context.Context, _ *mcp.CallToolRequest, a builderArgs) (*mcp.CallToolResult, any, error) {
			pkgs, err := checkPackages(a.Packages)
			if err != nil {
				return textResult(err.Error(), true), nil, nil
			}
			out, err := os.MkdirTemp("", "gotools-build-*")
			if err != nil {
				return textResult(err.Error(), true), nil, nil
			}
			defer os.RemoveAll(out)
			return g.result(ctx, "go", "build", "-o", out+string(filepath.Separator), pkgs)
		})
	mcp.AddTool(s, &mcp.Tool{Name: "go_test", Description: "Run the Go tests" + in + " (go test -count=1, default ./...). Returns the test output."},
		func(ctx context.Context, _ *mcp.CallToolRequest, a testArgs) (*mcp.CallToolResult, any, error) {
			cmd := []string{"go", "test", "-count=1"}
			if a.Run != "" {
				if !testFilter.MatchString(a.Run) {
					return textResult("run: use a test name or pattern like TestAdd or TestStore.*", true), nil, nil
				}
				cmd = append(cmd, "-run="+a.Run) // one argument: never read as another flag
			}
			pkgs, err := checkPackages(a.Packages)
			if err != nil {
				return textResult(err.Error(), true), nil, nil
			}
			text, failed := g.run(ctx, append(cmd, pkgs)...)
			return textResult(text+partialTestNote(pkgs, a.Run), failed), nil, nil
		})
	mcp.AddTool(s, &mcp.Tool{Name: "git_status", Description: "Show the git branch" + in + " and which files are changed (git status --short --branch). Read-only."},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ noArgs) (*mcp.CallToolResult, any, error) {
			return g.result(ctx, "git", "status", "--short", "--branch")
		})
	mcp.AddTool(s, &mcp.Tool{Name: "git_log", Description: "List recent commits" + in + " (git log --oneline). With fetch=true it first fetches origin, so ref origin/main shows what was merged on GitHub: check it before you start a task, it may be done already. Read-only for your files."},
		func(ctx context.Context, _ *mcp.CallToolRequest, a gitLogArgs) (*mcp.CallToolResult, any, error) {
			ref, n, err := checkGitLog(a)
			if err != nil {
				return textResult(err.Error(), true), nil, nil
			}
			prefix := ""
			if a.Fetch {
				text, failed := g.run(ctx, "git", "fetch", "--quiet", "origin")
				if failed {
					return textResult(text, true), nil, nil
				}
				prefix = "(fetched origin)\n"
			}
			text, failed := g.run(ctx, "git", "log", "--oneline", "--decorate", "-n", fmt.Sprint(n), ref, "--")
			return textResult(prefix+text, failed), nil, nil
		})
	mcp.AddTool(s, &mcp.Tool{Name: "search_code", Description: "Find text in the files" + in + " (like grep -rn). Returns file:line: text for each match, at most " + fmt.Sprint(searchMax) + "; then read_lines shows the code around a line. Read-only."},
		func(ctx context.Context, _ *mcp.CallToolRequest, a searchArgs) (*mcp.CallToolResult, any, error) {
			out, err := g.search(ctx, a.Pattern, a.Files)
			if err != nil {
				return textResult(err.Error(), true), nil, nil
			}
			return textResult(out, false), nil, nil
		})
	mcp.AddTool(s, &mcp.Tool{Name: "read_lines", Description: "Read lines from..to of one file" + in + ", with line numbers (at most " + fmt.Sprint(readMaxLines) + " lines per call). Use it to read the middle of a big file, for example around a line that search_code found. Read-only."},
		func(ctx context.Context, _ *mcp.CallToolRequest, a readArgs) (*mcp.CallToolResult, any, error) {
			out, err := g.readLines(a.Path, a.From, a.To)
			if err != nil {
				return textResult(err.Error(), true), nil, nil
			}
			return textResult(out, false), nil, nil
		})
	mcp.AddTool(s, &mcp.Tool{Name: "go_vet", Description: "Check the Go code" + in + " for common mistakes (go vet, default ./...)."},
		func(ctx context.Context, _ *mcp.CallToolRequest, a vetArgs) (*mcp.CallToolResult, any, error) {
			pkgs, err := checkPackages(a.Packages)
			if err != nil {
				return textResult(err.Error(), true), nil, nil
			}
			return g.result(ctx, "go", "vet", pkgs)
		})
	if readOnly {
		mcp.AddTool(s, &mcp.Tool{Name: "gofmt", Description: "List Go files" + in + " that are not gofmt-formatted (read-only: never changes files)."},
			func(ctx context.Context, _ *mcp.CallToolRequest, _ noArgs) (*mcp.CallToolResult, any, error) {
				return g.result(ctx, "gofmt", "-l", ".")
			})
		return s
	}
	mcp.AddTool(s, &mcp.Tool{Name: "go_mod_tidy", Description: "Download and tidy the module's dependencies" + in + " (go mod tidy). Run it after changing imports."},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ noArgs) (*mcp.CallToolResult, any, error) {
			return g.result(ctx, "go", "mod", "tidy")
		})
	mcp.AddTool(s, &mcp.Tool{Name: "gofmt", Description: "List Go files" + in + " that are not gofmt-formatted, or format them with fix=true."},
		func(ctx context.Context, _ *mcp.CallToolRequest, a fmtArgs) (*mcp.CallToolResult, any, error) {
			if a.Fix {
				if len(a.Paths) == 0 {
					return textResult("paths: give at least one file or folder to format", true), nil, nil
				}
				args := []string{"gofmt", "-l", "-w"}
				for _, p := range a.Paths {
					cp, err := checkPath(p)
					if err != nil {
						return textResult(err.Error(), true), nil, nil
					}
					args = append(args, cp)
				}
				return g.result(ctx, args...)
			}
			return g.result(ctx, "gofmt", "-l", ".")
		})
	return s
}

// checkProjectDir wants an existing absolute folder.
func checkProjectDir(p string) (string, error) {
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("gotools: %q is not an absolute path", p)
	}
	st, err := os.Stat(p)
	if err != nil {
		return "", fmt.Errorf("gotools: %w", err)
	}
	if !st.IsDir() {
		return "", fmt.Errorf("gotools: %s is not a folder", p)
	}
	return filepath.Clean(p), nil
}

func (g *goTools) result(ctx context.Context, argv ...string) (*mcp.CallToolResult, any, error) {
	text, failed := g.run(ctx, argv...)
	return textResult(text, failed), nil, nil
}

// run runs one fixed command in the project folder and reports its output
// and exit status. failed is true when the command did not succeed.
func (g *goTools) run(ctx context.Context, argv ...string) (text string, failed bool) {
	ctx, cancel := context.WithTimeout(ctx, goToolTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = g.dir
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	start := g.now()
	err := cmd.Run()
	took := g.now().Sub(start).Round(100 * time.Millisecond)

	status := "ok"
	switch {
	case ctx.Err() == context.DeadlineExceeded:
		status, failed = fmt.Sprintf("stopped after %s", goToolTimeout), true
	case err != nil:
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			status = fmt.Sprintf("exit status %d", ee.ExitCode())
		} else {
			status = err.Error()
		}
		failed = true
	}
	body := strings.TrimSpace(out.String())
	if len(body) > goToolOutput {
		body = "…(start cut)\n" + body[len(body)-goToolOutput:]
	}
	if body == "" {
		body = "(no output)"
	}
	return fmt.Sprintf("$ %s\n%s (%s)\n\n%s", strings.Join(argv, " "), status, took, body), failed
}

func textResult(text string, isError bool) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}, IsError: isError}
}

// searchMax is the most matches search_code returns.
const searchMax = 100

// checkPath validates a single path for gofmt: relative, inside the
// project, not a flag. Returns the cleaned path.
func checkPath(p string) (string, error) {
	if p == "" {
		return "", fmt.Errorf("paths: empty path")
	}
	if filepath.IsAbs(p) {
		return "", fmt.Errorf("paths: %q is absolute; use a relative path", p)
	}
	for _, seg := range strings.Split(filepath.ToSlash(p), "/") {
		if seg == ".." {
			return "", fmt.Errorf("paths: .. is not allowed")
		}
	}
	cleaned := filepath.Clean(p)
	// Checked after Clean too: "./-r" becomes "-r", which gofmt reads as a flag.
	if strings.HasPrefix(p, "-") || strings.HasPrefix(cleaned, "-") {
		return "", fmt.Errorf("paths: %q starts with -", p)
	}
	return cleaned, nil
}

// checkPackages validates and returns the packages pattern for go commands.
func checkPackages(pkgs string) (string, error) {
	if pkgs == "" {
		return "./...", nil
	}
	if !strings.HasPrefix(pkgs, "./") {
		return "", fmt.Errorf("packages: use a relative package pattern like ./... or ./core/...")
	}
	if strings.Contains(pkgs, " ") {
		return "", fmt.Errorf("packages: no spaces allowed")
	}
	for _, p := range strings.Split(pkgs, "/") {
		if p == ".." {
			return "", fmt.Errorf("packages: .. is not allowed")
		}
	}
	return pkgs, nil
}

// skipDirs are folders search_code never looks in (built, vendored or
// git files).
var skipDirs = map[string]bool{".git": true, "node_modules": true, "dist": true, "vendor": true, "test-results": true}

// search finds pattern (a regular expression; plain text works too) in the
// text files under g.dir, like grep -rn. It only reads files.
func (g *goTools) search(ctx context.Context, pattern, files string) (string, error) {
	if strings.TrimSpace(pattern) == "" || len(pattern) > 300 {
		return "", errors.New("pattern: give the text to find (at most 300 characters)")
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		re = regexp.MustCompile(regexp.QuoteMeta(pattern)) // not a valid regexp: plain text
	}
	if files != "" {
		if strings.Contains(files, "/") {
			if err := checkPathPattern(files); err != nil {
				return "", err
			}
		} else {
			if strings.Contains(files, "**") {
				return "", fmt.Errorf("files: ** must be its own path element (like frontend/**/*.js)")
			}
			if _, err := filepath.Match(files, "x"); err != nil {
				return "", fmt.Errorf("files: %v (use a pattern like *.go)", err)
			}
		}
	}
	var b strings.Builder
	n := 0
	walkErr := filepath.WalkDir(g.dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil {
			return nil
		}
		if d.IsDir() {
			if path != g.dir && (skipDirs[d.Name()] || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(g.dir, path)
		if !d.Type().IsRegular() || (files != "" && !matchFile(files, d.Name(), rel)) {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() > 2<<20 {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil || bytes.IndexByte(data, 0) >= 0 { // unreadable or binary
			return nil
		}

		for i, line := range strings.Split(string(data), "\n") {
			if !re.MatchString(line) {
				continue
			}
			if n == searchMax {
				return errStop
			}
			n++
			if len(line) > 200 {
				line = line[:200] + "…"
			}
			fmt.Fprintf(&b, "%s:%d: %s\n", filepath.ToSlash(rel), i+1, strings.TrimSpace(line))
		}
		return nil
	})
	switch {
	case walkErr == errStop:
		fmt.Fprintf(&b, "(stopped at %d matches; use a more exact pattern or files)\n", searchMax)
	case n == 0:
		return "No matches.", nil
	}
	return b.String(), nil
}

var errStop = errors.New("stop")

const (
	readMaxLines = 400      // lines per read_lines call
	readMaxChars = 40000    // characters per read_lines call
	readMaxLine  = 1000     // characters kept of one long line
	readMaxFile  = 10 << 20 // bytes: bigger files are refused
)

// readLines returns lines from..to (1-based, inclusive) of one text file in
// the project, each with its line number. Hidden files and folders (.git,
// .env) and paths that leave the project (.., links) are refused.
func (g *goTools) readLines(path string, from, to int) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", errors.New("path: give a file, relative to the project folder")
	}
	rel, err := checkPath(path)
	if err != nil {
		return "", errors.New("path" + strings.TrimPrefix(err.Error(), "paths"))
	}
	for _, seg := range strings.Split(filepath.ToSlash(rel), "/") {
		if strings.HasPrefix(seg, ".") && seg != "." {
			return "", fmt.Errorf("path: hidden files and folders (%s) can't be read", seg)
		}
	}
	root, err := filepath.EvalSymlinks(g.dir)
	if err != nil {
		return "", err
	}
	full, err := filepath.EvalSymlinks(filepath.Join(g.dir, rel))
	if err != nil {
		return "", fmt.Errorf("path: %s not found", filepath.ToSlash(rel))
	}
	if inside, _ := filepath.Rel(root, full); inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) || filepath.IsAbs(inside) {
		return "", fmt.Errorf("path: %s leaves the project folder", filepath.ToSlash(rel))
	}
	info, err := os.Stat(full)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", fmt.Errorf("path: %s is a folder; give a file", filepath.ToSlash(rel))
	}
	if info.Size() > readMaxFile {
		return "", fmt.Errorf("path: %s is too big (%d MB)", filepath.ToSlash(rel), info.Size()>>20)
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return "", err
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return "", fmt.Errorf("path: %s is not a text file", filepath.ToSlash(rel))
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	total := len(lines)
	if len(data) == 0 {
		total = 0
	}
	if from < 1 {
		from = 1
	}
	if to < 1 {
		to = from + 199
	}
	if to < from {
		return "", fmt.Errorf("to (%d) is before from (%d)", to, from)
	}
	if to-from+1 > readMaxLines {
		to = from + readMaxLines - 1
	}
	if from > total {
		return fmt.Sprintf("%s has %d lines; nothing at line %d.", filepath.ToSlash(rel), total, from), nil
	}
	if to > total {
		to = total
	}
	var b strings.Builder
	end := to
	for i := from; i <= to; i++ {
		line := lines[i-1]
		if len(line) > readMaxLine {
			n := readMaxLine
			for n > 0 && !utf8.RuneStart(line[n]) {
				n-- // don't cut a character in half
			}
			line = line[:n] + "…"
		}
		if b.Len()+len(line) > readMaxChars && i > from {
			end = i - 1
			break
		}
		fmt.Fprintf(&b, "%6d| %s\n", i, line)
	}
	head := fmt.Sprintf("%s, lines %d-%d of %d:\n", filepath.ToSlash(rel), from, end, total)
	if end < total {
		b.WriteString(fmt.Sprintf("(more: read from line %d)\n", end+1))
	}
	return head + b.String(), nil
}

func matchName(pattern, name string) bool {
	ok, _ := filepath.Match(pattern, name)
	return ok
}

// checkPathPattern validates a path pattern (contains /).
func checkPathPattern(p string) error {
	if strings.Count(p, "**") > 1 {
		return fmt.Errorf("files: ** may appear only once in the pattern")
	}
	if strings.Contains(p, "**") {
		i := strings.Index(p, "**")
		before, after := p[:i], p[i+2:]
		if (before != "" && !strings.HasSuffix(before, "/")) || (after != "" && !strings.HasPrefix(after, "/")) {
			return fmt.Errorf("files: ** must be its own path element (like frontend/**/*.js)")
		}
	}
	return nil
}

// matchFile checks if a file's name or path matches the given pattern.
// Patterns with / are matched against rel (the file's relative path from
// the project folder, slash-separated). Patterns without / are matched
// against name only (same as matchName).
func matchFile(pattern, name, rel string) bool {
	if !strings.Contains(pattern, "/") {
		return matchName(pattern, name)
	}
	slashRel := filepath.ToSlash(rel)
	if strings.Contains(pattern, "**") {
		parts := strings.SplitN(pattern, "**", 2)
		before := strings.TrimSuffix(parts[0], "/")
		after := strings.TrimPrefix(parts[1], "/")
		if before != "" && !strings.HasPrefix(slashRel, before+"/") {
			return false
		}
		if after == "" {
			return true
		}
		rest := strings.TrimPrefix(slashRel, before)
		rest = strings.TrimPrefix(rest, "/")
		// If after has no /, match against the filename.
		if !strings.Contains(after, "/") {
			return matchName(after, filepath.Base(rest))
		}
		ok, _ := filepath.Match(after, rest)
		return ok
	}
	ok, _ := filepath.Match(pattern, slashRel)
	return ok
}

// gitRef is a branch, tag or commit like origin/main or HEAD~3 (never an
// option: it can't start with -).
var gitRef = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/~^-]{0,100}$`)

func checkGitLog(a gitLogArgs) (ref string, n int, err error) {
	ref, n = a.Ref, a.Count
	if ref == "" {
		ref = "HEAD"
	}
	if !gitRef.MatchString(ref) || strings.Contains(ref, "..") {
		return "", 0, fmt.Errorf("ref: use a branch or commit like origin/main, main or HEAD~5")
	}
	switch {
	case n <= 0:
		n = 15
	case n > 50:
		n = 50
	}
	return ref, n, nil
}

// partialTestNote is added to go_test's output when only some tests ran, so
// an agent doesn't report "all tests pass" after a part of them.
func partialTestNote(pkgs, run string) string {
	if pkgs == "./..." && run == "" {
		return ""
	}
	what := "only " + pkgs
	if run != "" {
		what += " (tests matching " + run + ")"
	}
	return "\n\nNote: this ran " + what + ". Before you say the tests pass, run go_test with no packages and no run filter (all tests)."
}
