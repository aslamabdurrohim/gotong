package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
