package codetools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteEditDelete(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	g := Dir{Path: root}

	if msg, err := g.WriteFile("pkg/a/notes.md", "one\ntwo\n"); err != nil || !strings.Contains(msg, "new file") {
		t.Fatalf("write: %q %v", msg, err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "pkg/a/notes.md")); string(b) != "one\ntwo\n" {
		t.Errorf("content %q", b)
	}
	if msg, _ := g.WriteFile("pkg/a/notes.md", "one\ntwo\nthree"); !strings.Contains(msg, "3 lines, changed") {
		t.Errorf("rewrite: %q", msg)
	}

	if _, err := g.EditFile("pkg/a/notes.md", "two", "TWO", false); err != nil {
		t.Fatal(err)
	}
	if _, err := g.EditFile("pkg/a/notes.md", "missing", "x", false); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("missing text: %v", err)
	}
	g.WriteFile("dup.txt", "x x x")
	if _, err := g.EditFile("dup.txt", "x", "y", false); err == nil || !strings.Contains(err.Error(), "3 times") {
		t.Errorf("not unique: %v", err)
	}
	if _, err := g.EditFile("dup.txt", "x", "y", true); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "dup.txt")); string(b) != "y y y" {
		t.Errorf("replace all: %q", b)
	}
	if _, err := g.DeleteFile("dup.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := g.DeleteFile("pkg"); err == nil {
		t.Error("deleted a folder")
	}

	// Never outside the folder, never in .git.
	os.Symlink(outside, filepath.Join(root, "out"))
	os.WriteFile(filepath.Join(outside, "secret"), []byte("s"), 0o644)
	os.Symlink(filepath.Join(outside, "secret"), filepath.Join(root, "link"))
	for _, bad := range []string{"../x", "/etc/passwd", "out/new.txt", "out/secret", "link", ".git/config", "a/.git/x", ".GIT/config", "a/.Git/hooks/x", "-rf", ""} {
		if _, err := g.WriteFile(bad, "x"); err == nil {
			t.Errorf("write %q accepted", bad)
		}
		if _, err := g.EditFile(bad, "s", "x", false); err == nil {
			t.Errorf("edit %q accepted", bad)
		}
		if _, err := g.DeleteFile(bad); err == nil && bad != "" {
			t.Errorf("delete %q accepted", bad)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(outside, "secret")); string(b) != "s" {
		t.Error("the file outside was changed")
	}
	if _, err := g.WriteFile("big.txt", strings.Repeat("x", MaxWrite+1)); err == nil {
		t.Error("too big accepted")
	}
}

func TestListFiles(t *testing.T) {
	root := t.TempDir()
	g := Dir{Path: root}
	g.WriteFile("main.go", "package main\n")
	g.WriteFile("core/a.go", "package core\n")
	g.WriteFile("core/a_test.go", "package core\n")
	g.WriteFile("node_modules/x/index.js", "x")
	os.MkdirAll(filepath.Join(root, ".git"), 0o755)
	os.WriteFile(filepath.Join(root, ".git", "HEAD"), []byte("x"), 0o644)

	out, err := g.ListFiles("", "")
	if err != nil || !strings.Contains(out, "core/a.go") || !strings.Contains(out, "main.go") ||
		strings.Contains(out, "node_modules") || strings.Contains(out, ".git") {
		t.Fatalf("list:\n%s %v", out, err)
	}
	if out, _ := g.ListFiles("core", "*_test.go"); strings.TrimSpace(out) != "core/a_test.go  13 B" {
		t.Errorf("filtered: %q", out)
	}
	if _, err := g.ListFiles("../", ""); err == nil {
		t.Error("listed outside")
	}
	if _, err := g.ListFiles(".git", ""); err == nil {
		t.Error("listed .git")
	}
}
