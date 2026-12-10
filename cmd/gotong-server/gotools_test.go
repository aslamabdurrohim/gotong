package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestGoToolsRun(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not installed")
	}
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module demo\n\ngo 1.21\n")
	write("a.go", "package demo\n\nfunc Add(a, b int) int { return a + b }\n")
	write("a_test.go", "package demo\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(1, 2) != 3 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n")
	g := &goTools{dir: dir, now: time.Now}
	ctx := context.Background()

	if out, failed := g.run(ctx, "go", "test", "-count=1", "./..."); failed || !strings.Contains(out, "ok") {
		t.Fatalf("passing test: failed=%v\n%s", failed, out)
	}
	write("a.go", "package demo\n\nfunc Add(a, b int) int { return a - b }\n")
	out, failed := g.run(ctx, "go", "test", "-count=1", "./...")
	if !failed || !strings.Contains(out, "exit status 1") || !strings.Contains(out, "FAIL") {
		t.Fatalf("failing test: failed=%v\n%s", failed, out)
	}
	if !strings.HasPrefix(out, "$ go test -count=1 ./...") {
		t.Errorf("output should start with the command:\n%s", out)
	}
	write("b.go", "package demo\nfunc  Sub(a,b int) int {return a-b}\n")
	if out, _ := g.run(ctx, "gofmt", "-l", "."); !strings.Contains(out, "b.go") {
		t.Errorf("gofmt -l should list b.go:\n%s", out)
	}
}

func TestCheckProjectDir(t *testing.T) {
	dir := t.TempDir()
	if _, err := checkProjectDir(dir); err != nil {
		t.Errorf("temp dir: %v", err)
	}
	for _, bad := range []string{"relative/dir", filepath.Join(dir, "missing")} {
		if _, err := checkProjectDir(bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	f := filepath.Join(dir, "file")
	os.WriteFile(f, nil, 0o644)
	if _, err := checkProjectDir(f); err == nil {
		t.Error("file accepted as folder")
	}
}

func TestTestFilter(t *testing.T) {
	for _, ok := range []string{"TestAdd", "TestStore.*", "^TestA$|TestB", "TestX/sub_case"} {
		if !testFilter.MatchString(ok) {
			t.Errorf("%q refused", ok)
		}
	}
	for _, bad := range []string{"", "x; rm -rf /", "a b", strings.Repeat("a", 201)} {
		if testFilter.MatchString(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

// The read-only server (for reviewers) has no tool that changes files.
func TestGoToolsReadOnly(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not installed")
	}
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module demo\n\ngo 1.21\n")
	write("main.go", "package main\nfunc  main() {}\n") // unformatted, and a main package
	ctx := context.Background()
	for _, ro := range []bool{true, false} {
		ct, st := mcp.NewInMemoryTransports()
		srv := newGoToolsServer(&goTools{dir: dir, now: time.Now}, ro)
		ss, err := srv.Connect(ctx, st, nil)
		if err != nil {
			t.Fatal(err)
		}
		cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil)
		if err != nil {
			t.Fatal(err)
		}
		lt, err := cs.ListTools(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		fixable := false
		for _, tl := range lt.Tools {
			names = append(names, tl.Name)
			if tl.Name == "gofmt" {
				b, _ := json.Marshal(tl.InputSchema)
				fixable = strings.Contains(string(b), `"fix"`)
			}
		}
		if !strings.Contains(strings.Join(names, ","), "read_lines") {
			t.Errorf("readOnly=%v: no read_lines in %v", ro, names)
		}
		hasTidy := strings.Contains(strings.Join(names, ","), "go_mod_tidy")
		if ro && (hasTidy || fixable) || !ro && (!hasTidy || !fixable) {
			t.Errorf("readOnly=%v: tools %v, gofmt fix=%v", ro, names, fixable)
		}
		if _, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "go_build", Arguments: map[string]any{}}); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, "demo")); err == nil {
			t.Errorf("go_build wrote a binary into the project")
		}
		cs.Close()
		ss.Close()
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "main.go")); !strings.Contains(string(b), "func  main") {
		t.Error("a file was changed")
	}
}

func TestGoToolsSearch(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("core/a.go", "package core\n\nfunc (s *Service) Send() {}\n// dm-assistant here\n")
	write("core/a_test.go", "package core\n// Send in a test\n")
	write(".git/config", "Send secret\n")
	write("node_modules/x.js", "Send\n")
	write("bin/tool", "Send\x00binary")
	g := &goTools{dir: dir, now: time.Now}
	ctx := context.Background()

	out, err := g.search(ctx, "Send", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "core/a.go:3: func (s *Service) Send() {}") || !strings.Contains(out, "core/a_test.go:2:") {
		t.Errorf("missing matches:\n%s", out)
	}
	for _, never := range []string{".git", "node_modules", "bin/tool"} {
		if strings.Contains(out, never) {
			t.Errorf("searched %s:\n%s", never, out)
		}
	}
	if out, _ := g.search(ctx, "Send", "*_test.go"); strings.Contains(out, "core/a.go:") || !strings.Contains(out, "a_test.go") {
		t.Errorf("files filter:\n%s", out)
	}
	// Not a valid regexp: searched as plain text.
	if out, _ := g.search(ctx, "(s *Service", ""); !strings.Contains(out, "core/a.go:3") {
		t.Errorf("plain text search:\n%s", out)
	}
	if out, _ := g.search(ctx, `"dm-`, ""); out != "No matches." {
		t.Errorf("want no matches, got:\n%s", out)
	}
	if _, err := g.search(ctx, " ", ""); err == nil {
		t.Error("empty pattern accepted")
	}
}

// Test search_code path patterns (with /).
func TestGoToolsSearchPath(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("core/a.go", "// Send here\n")
	write("frontend/src/main.js", "// Send here\n")
	write("frontend/lib/b.js", "// b\n")
	write("frontendx/a.js", "// Send here too\n")
	g := &goTools{dir: dir, now: time.Now}
	ctx := context.Background()

	// core/service/*.go: should not match core/a.go.
	out, _ := g.search(ctx, "Send", "core/service/*.go")
	if strings.Contains(out, "core/a.go") {
		t.Errorf("core/service/*.go should not match core/a.go:\n%s", out)
	}

	out, _ = g.search(ctx, "Send", "core/*.go")
	if !strings.Contains(out, "core/a.go:1") {
		t.Errorf("core/*.go:\n%s", out)
	}

	// frontend/**/*.js: matches at any depth, but not frontendx.
	out, _ = g.search(ctx, "Send", "frontend/**/*.js")
	if !strings.Contains(out, "frontend/src/main.js:1") || strings.Contains(out, "frontend/lib/b.js") {
		t.Errorf("frontend/**/*.js:\n%s", out)
	}
	if strings.Contains(out, "frontendx/") {
		t.Errorf("frontend/**/*.js matched frontendx:\n%s", out)
	}

	// **/*_test.go: matches at any depth (none here).
	out, _ = g.search(ctx, "Send", "**/*_test.go")
	if out != "No matches." {
		t.Errorf("**/*_test.go:\n%s", out)
	}

	// Invalid ** usage.
	if _, err := g.search(ctx, "Send", "a**b"); err == nil {
		t.Error("a**b accepted")
	}
	if _, err := g.search(ctx, "Send", "**a"); err == nil {
		t.Error("**a accepted")
	}
}

// Test checkPackages.
func TestCheckPackages(t *testing.T) {
	for _, ok := range []string{"", "./...", "./core/...", "./cmd/gotong-server/..."} {
		p, err := checkPackages(ok)
		if err != nil {
			t.Errorf("%q: %v", ok, err)
		}
		if ok != "" && p != ok {
			t.Errorf("%q: got %q", ok, p)
		}
		if ok == "" && p != "./..." {
			t.Errorf("empty: got %q", p)
		}
	}
	for _, bad := range []string{"...", "core/...", "-v", "a b", "./a/../b", "../x"} {
		if _, err := checkPackages(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// Test checkPath.
func TestCheckPath(t *testing.T) {
	for _, ok := range []string{"a.go", "cmd/server/main.go", "frontend/src/"} {
		p, err := checkPath(ok)
		if err != nil {
			t.Errorf("%q: %v", ok, err)
		}
		if p != filepath.Clean(ok) {
			t.Errorf("%q: got %q", ok, p)
		}
	}
	for _, bad := range []string{"", "/etc/x", "../outside", "-r", "./-flag", "a/../outside"} {
		if _, err := checkPath(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// Test gofmt with paths.
func TestGoToolsFmtPaths(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not installed")
	}
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module demo\n\ngo 1.21\n")
	write("a.go", "package demo\nfunc  Add(a,b int) int {return a+b}\n")
	write("b.go", "package demo\nfunc  Sub(a,b int) int {return a-b}\n")
	g := &goTools{dir: dir, now: time.Now}
	ctx := context.Background()

	// With paths: formats only that file.
	out, failed := g.run(ctx, "gofmt", "-l", "-w", "a.go")
	if failed {
		t.Fatalf("gofmt -l -w a.go: %s", out)
	}
	// Only b.go should still show as unformatted.
	out, _ = g.run(ctx, "gofmt", "-l", ".")
	if !strings.Contains(out, "b.go") || strings.Contains(out, "a.go") {
		t.Errorf("after fmt a.go only, b.go still shows:\n%s", out)
	}

	// fix with no paths: error.
	ct, st := mcp.NewInMemoryTransports()
	srv := newGoToolsServer(&goTools{dir: dir, now: time.Now}, false)
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "gofmt", Arguments: map[string]any{"fix": true}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, "paths:") {
		t.Errorf("fix without paths: got isError=%v, text=%v", res.IsError, res.Content[0].(*mcp.TextContent).Text)
	}
	cs.Close()
	ss.Close()
}

// Test go_build and go_test with packages.
func TestGoToolsPackages(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not installed")
	}
	dir := t.TempDir()
	write := func(name, body string) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module demo\n\ngo 1.21\n")
	write("a/a.go", "package a\n\nfunc Add(a, b int) int { return a + b }\n")
	write("a/a_test.go", "package a\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(1, 2) != 3 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n")
	write("b/b.go", "package b\n\nfunc Sub(a, b int) int { return a - b }\n")
	g := &goTools{dir: dir, now: time.Now}
	ctx := context.Background()

	// go_test with packages=./a/...
	out, failed := g.run(ctx, "go", "test", "-count=1", "./a/...")
	if failed || !strings.Contains(out, "ok") {
		t.Fatalf("go test ./a/...: failed=%v\n%s", failed, out)
	}
	// go_test with packages=./... (default)
	out, failed = g.run(ctx, "go", "test", "-count=1", "./...")
	if failed || !strings.Contains(out, "ok") {
		t.Fatalf("go test ./...: failed=%v\n%s", failed, out)
	}
	// go_build with packages=./a/...
	out, failed = g.run(ctx, "go", "build", "-o", os.DevNull, "./a/...")
	if failed {
		t.Fatalf("go build ./a/...: %s", out)
	}

	// Invalid packages via tool.
	ct, st := mcp.NewInMemoryTransports()
	srv := newGoToolsServer(&goTools{dir: dir, now: time.Now}, false)
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "go_test", Arguments: map[string]any{"packages": "../x"}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, "packages:") {
		t.Errorf("bad packages: got isError=%v, text=%v", res.IsError, res.Content[0].(*mcp.TextContent).Text)
	}
	cs.Close()
	ss.Close()
}

func TestReadLines(t *testing.T) {
	dir := t.TempDir()
	var b strings.Builder
	for i := 1; i <= 1000; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	os.MkdirAll(filepath.Join(dir, "src"), 0o755)
	os.WriteFile(filepath.Join(dir, "src", "big.js"), []byte(b.String()), 0o644)
	os.WriteFile(filepath.Join(dir, ".env"), []byte("SECRET=x\n"), 0o644)
	os.MkdirAll(filepath.Join(dir, ".git"), 0o755)
	os.WriteFile(filepath.Join(dir, ".git", "config"), []byte("x\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "bin.dat"), []byte{1, 0, 2}, 0o644)
	os.WriteFile(filepath.Join(dir, "empty.txt"), nil, 0o644)
	os.WriteFile(filepath.Join(dir, "long.txt"), []byte(strings.Repeat("é", 2000)+"\n"), 0o644)
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret\n"), 0o644)
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(dir, "link.txt")); err != nil {
		t.Fatal(err)
	}
	g := &goTools{dir: dir, now: time.Now}

	out, err := g.readLines("src/big.js", 500, 502)
	if err != nil || !strings.Contains(out, "src/big.js, lines 500-502 of 1000") ||
		!strings.Contains(out, "   500| line 500\n") || !strings.Contains(out, "   502| line 502\n") ||
		strings.Contains(out, "| line 503") || !strings.Contains(out, "(more: read from line 503)") {
		t.Fatalf("middle of the file: %v\n%s", err, out)
	}
	out, _ = g.readLines("src/big.js", 0, 0) // defaults: 1..200
	if !strings.Contains(out, "lines 1-200 of 1000") || !strings.Contains(out, "     1| line 1\n") {
		t.Errorf("defaults:\n%.200s", out)
	}
	out, _ = g.readLines("./src/big.js", 1, 5000) // at most readMaxLines
	if !strings.Contains(out, fmt.Sprintf("lines 1-%d of 1000", readMaxLines)) {
		t.Errorf("line limit:\n%.200s", out)
	}
	out, _ = g.readLines("src/big.js", 990, 2000) // to past the end
	if !strings.Contains(out, "lines 990-1000 of 1000") || strings.Contains(out, "(more") {
		t.Errorf("end of file:\n%s", out)
	}
	if out, _ = g.readLines("src/big.js", 1001, 0); !strings.Contains(out, "has 1000 lines") {
		t.Errorf("past the end: %s", out)
	}
	if out, _ = g.readLines("empty.txt", 1, 0); !strings.Contains(out, "has 0 lines") {
		t.Errorf("empty file: %s", out)
	}
	out, _ = g.readLines("long.txt", 1, 1)
	if !utf8.ValidString(out) || !strings.Contains(out, "…") {
		t.Errorf("long line cut badly: %q", out[len(out)-20:])
	}
	for _, bad := range []string{"", "../x", "/etc/passwd", "-r", "src/../../x", ".env", ".git/config", "src", "bin.dat", "link.txt", "missing.go"} {
		if out, err := g.readLines(bad, 1, 10); err == nil {
			t.Errorf("%q allowed:\n%s", bad, out)
		}
	}
	if _, err := g.readLines("src/big.js", 10, 5); err == nil {
		t.Error("to before from allowed")
	}
}

func TestGitTools(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	git := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644)
	git("add", ".")
	git("commit", "-q", "-m", "First commit")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("two\n"), 0o644)

	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()
	srv := newGoToolsServer(&goTools{dir: dir, now: time.Now}, true) // read-only has them too
	ss, _ := srv.Connect(ctx, st, nil)
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	call := func(name string, args map[string]any) (string, bool) {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		return res.Content[0].(*mcp.TextContent).Text, res.IsError
	}
	if out, bad := call("git_status", map[string]any{}); bad || !strings.Contains(out, "## main") || !strings.Contains(out, "M a.txt") {
		t.Errorf("git_status: %v\n%s", bad, out)
	}
	if out, bad := call("git_log", map[string]any{}); bad || !strings.Contains(out, "First commit") {
		t.Errorf("git_log: %v\n%s", bad, out)
	}
	for _, ref := range []string{"--output=/tmp/x", "-p", "main..evil", "a b", "$(id)"} {
		if out, bad := call("git_log", map[string]any{"ref": ref}); !bad || !strings.Contains(out, "ref:") {
			t.Errorf("ref %q allowed: %s", ref, out)
		}
	}
	if out, bad := call("git_log", map[string]any{"fetch": true}); !bad || out == "" {
		t.Errorf("fetch without an origin should fail: %s", out)
	}
}

func TestPartialTestNote(t *testing.T) {
	if partialTestNote("./...", "") != "" {
		t.Error("note for a full run")
	}
	if n := partialTestNote("./core/...", ""); !strings.Contains(n, "only ./core/...") || !strings.Contains(n, "all tests") {
		t.Errorf("note = %q", n)
	}
	if n := partialTestNote("./...", "TestAdd"); !strings.Contains(n, "matching TestAdd") {
		t.Errorf("note = %q", n)
	}
	if _, n, _ := checkGitLog(gitLogArgs{Count: 500}); n != 50 {
		t.Errorf("count = %d", n)
	}
	if r, n, err := checkGitLog(gitLogArgs{Ref: "origin/main"}); err != nil || r != "origin/main" || n != 15 {
		t.Errorf("origin/main: %q %d %v", r, n, err)
	}
}
