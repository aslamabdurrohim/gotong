// Package codetools has the safe code tools agents use on a project folder:
// fixed commands with a time limit (no shell), text search and reading
// lines. gotong-server's "gotools" MCP server and Gotong's built-in project
// tools both use it.
package codetools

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
)

const (
	// Timeout is the longest a command may run; Output is how many
	// characters of its output are kept (the end).
	Timeout = 3 * time.Minute
	Output  = 8000
)

// TestFilter is what go test accepts as -run: a test name pattern.
var TestFilter = regexp.MustCompile(`^[A-Za-z0-9_|^$.*+?()\[\]/-]{1,200}$`)

// Dir runs tools in one folder.
type Dir struct {
	Path string
	Now  func() time.Time // tests; default time.Now
}

func (g Dir) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

// Run runs one fixed command in the folder and reports its output
// and exit status. failed is true when the command did not succeed.
func (g Dir) Run(ctx context.Context, argv ...string) (text string, failed bool) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = g.Path
	cmd.Env = RunEnv(os.Environ())
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	start := g.now()
	err := cmd.Run()
	took := g.now().Sub(start).Round(100 * time.Millisecond)

	status := "ok"
	switch {
	case ctx.Err() == context.DeadlineExceeded:
		status, failed = fmt.Sprintf("stopped after %s", Timeout), true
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
	if len(body) > Output {
		body = "…(start cut)\n" + body[len(body)-Output:]
	}
	if body == "" {
		body = "(no output)"
	}
	return fmt.Sprintf("$ %s\n%s (%s)\n\n%s", strings.Join(argv, " "), status, took, body), failed
}

// SearchMax is the most matches search_code returns.
const SearchMax = 100

// CheckPath validates a single path for gofmt: relative, inside the
// project, not a flag. Returns the cleaned path.
func CheckPath(p string) (string, error) {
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

// CheckPackages validates and returns the packages pattern for go commands.
func CheckPackages(pkgs string) (string, error) {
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

// Search finds pattern (a regular expression; plain text works too) in the
// text files under g.Path, like grep -rn. It only reads files.
func (g Dir) Search(ctx context.Context, pattern, files string) (string, error) {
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
	walkErr := filepath.WalkDir(g.Path, func(path string, d os.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil {
			return nil
		}
		if d.IsDir() {
			if path != g.Path && (skipDirs[d.Name()] || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(g.Path, path)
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
			if n == SearchMax {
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
		fmt.Fprintf(&b, "(stopped at %d matches; use a more exact pattern or files)\n", SearchMax)
	case n == 0:
		return "No matches.", nil
	}
	return b.String(), nil
}

var errStop = errors.New("stop")

const (
	ReadMaxLines = 400      // lines per read_lines call
	readMaxChars = 40000    // characters per read_lines call
	readMaxLine  = 1000     // characters kept of one long line
	readMaxFile  = 10 << 20 // bytes: bigger files are refused
)

// ReadLines returns lines from..to (1-based, inclusive) of one text file in
// the project, each with its line number. Hidden files and folders (.git,
// .env) and paths that leave the project (.., links) are refused.
func (g Dir) ReadLines(path string, from, to int) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", errors.New("path: give a file, relative to the project folder")
	}
	rel, err := CheckPath(path)
	if err != nil {
		return "", errors.New("path" + strings.TrimPrefix(err.Error(), "paths"))
	}
	for _, seg := range strings.Split(filepath.ToSlash(rel), "/") {
		if strings.HasPrefix(seg, ".") && seg != "." {
			return "", fmt.Errorf("path: hidden files and folders (%s) can't be read", seg)
		}
	}
	root, err := filepath.EvalSymlinks(g.Path)
	if err != nil {
		return "", err
	}
	full, err := filepath.EvalSymlinks(filepath.Join(g.Path, rel))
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
	if to-from+1 > ReadMaxLines {
		to = from + ReadMaxLines - 1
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

// GitRef is a branch, tag or commit like origin/main or HEAD~3 (never an
// option: it can't start with -).
var GitRef = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/~^-]{0,100}$`)

// CheckGitLog checks a git log ref and count (defaults HEAD and 15, at most 50).
func CheckGitLog(ref string, n int) (string, int, error) {
	if ref == "" {
		ref = "HEAD"
	}
	if !GitRef.MatchString(ref) || strings.Contains(ref, "..") {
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

// PartialTestNote is added to go_test's output when only some tests ran, so
// an agent doesn't report "all tests pass" after a part of them.
func PartialTestNote(pkgs, run string) string {
	if pkgs == "./..." && run == "" {
		return ""
	}
	what := "only " + pkgs
	if run != "" {
		what += " (tests matching " + run + ")"
	}
	return "\n\nNote: this ran " + what + ". Before you say the tests pass, run go_test with no packages and no run filter (all tests)."
}

// runEnvKeys are the variables go, gofmt and git need. Commands get only
// these (and GO*, CGO_*, LC_*), because go test runs code an agent may have
// written: it must not see API keys or other secrets in the server's
// environment.
var runEnvKeys = map[string]bool{
	"PATH": true, "HOME": true, "USER": true, "LOGNAME": true, "SHELL": true,
	"TMPDIR": true, "TMP": true, "TEMP": true, "LANG": true, "TZ": true,
	"XDG_CACHE_HOME": true, "XDG_CONFIG_HOME": true,
	"CC": true, "CXX": true, "PKG_CONFIG_PATH": true,
	// go downloads modules; some networks need a proxy or their own CA.
	"HTTP_PROXY": true, "HTTPS_PROXY": true, "NO_PROXY": true, "ALL_PROXY": true,
	"SSL_CERT_FILE": true, "SSL_CERT_DIR": true,
	// Windows
	"SYSTEMROOT": true, "SYSTEMDRIVE": true, "WINDIR": true, "COMSPEC": true, "PATHEXT": true,
	"USERPROFILE": true, "APPDATA": true, "LOCALAPPDATA": true, "PROGRAMDATA": true,
	"HOMEDRIVE": true, "HOMEPATH": true,
}

// goVar reports whether k is one of Go's own settings (GOPATH, GOFLAGS,
// GO111MODULE…). Their names have no "_", so GOOGLE_API_KEY or
// GOTONG_HOME are not Go settings.
func goVar(k string) bool {
	return strings.HasPrefix(k, "GO") && !strings.Contains(k, "_")
}

// RunEnv is the environment for the commands Run starts: only the
// variables in runEnvKeys, plus Go's settings (goVar), CGO_* and LC_*.
func RunEnv(parent []string) []string {
	out := make([]string, 0, len(runEnvKeys))
	for _, kv := range parent {
		k, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		u := strings.ToUpper(k)
		switch {
		case runEnvKeys[u],
			goVar(u),
			strings.HasPrefix(u, "CGO_"),
			strings.HasPrefix(u, "LC_"):
			out = append(out, kv)
		}
	}
	return out
}
