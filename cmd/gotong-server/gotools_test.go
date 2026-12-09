package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
