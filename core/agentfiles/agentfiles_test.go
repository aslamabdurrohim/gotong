package agentfiles

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// write makes a file (and its folders) with a fixed time, so the order is
// sure.
func write(t *testing.T, root, rel, data string, age time.Duration) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	when := time.Now().Add(-age)
	if err := os.Chtimes(p, when, when); err != nil {
		t.Fatal(err)
	}
}

func names(ff FolderFiles) []string {
	var out []string
	for _, f := range ff.Files {
		out = append(out, f.Path)
	}
	return out
}

// symlink makes a link, or skips the test where links can't be made.
func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("no links here: %v", err)
	}
}

func TestListSkipsHiddenAndLinksAndSortsNewestFirst(t *testing.T) {
	work, outside := t.TempDir(), t.TempDir()
	write(t, work, "old.md", "old", 3*time.Hour)
	write(t, work, "notes/plan.md", "plan", time.Hour)
	write(t, work, "out/report.csv", "a,b", time.Minute)
	write(t, work, ".env", "KEY=secret", 0)
	write(t, work, ".git/config", "[core]", 0)
	write(t, work, ".cache/x.txt", "x", 0)
	write(t, work, "node_modules/pkg/index.js", "js", 0)
	write(t, work, "web/node_modules/pkg/a.js", "js", 0)
	write(t, outside, "secret.txt", "outside", 0)
	write(t, outside, "dir/deep.txt", "outside", 0)
	symlink(t, filepath.Join(outside, "secret.txt"), filepath.Join(work, "link.txt"))
	symlink(t, filepath.Join(outside, "dir"), filepath.Join(work, "linkdir"))

	got := List([]Folder{{Kind: KindWorkspace, Label: "work", Path: work}}, "")
	if len(got) != 1 {
		t.Fatalf("folders: %+v", got)
	}
	want := []string{"out/report.csv", "notes/plan.md", "old.md"}
	if strings.Join(names(got[0]), ",") != strings.Join(want, ",") {
		t.Errorf("files = %v, want %v (newest first, nothing hidden, no links)", names(got[0]), want)
	}
	if f := got[0].Files[0]; f.Name != "report.csv" || f.Size != 3 {
		t.Errorf("file: %+v", f)
	}
}

func TestListGroupsFoldersAndFilters(t *testing.T) {
	a, b, empty := t.TempDir(), t.TempDir(), t.TempDir()
	write(t, a, "Plan.md", "a", 2*time.Hour)
	write(t, b, "plan-v2.md", "b", time.Minute)
	write(t, b, "photo.png", "b", 2*time.Minute)
	folders := []Folder{
		{Kind: KindProject, Label: "a", Path: a},
		{Kind: KindTask, Label: "b", Path: b},
		{Kind: KindWorkspace, Label: "empty", Path: empty},
		{Kind: KindWorkspace, Label: "gone", Path: filepath.Join(a, "nope")},
	}
	got := List(folders, "")
	if len(got) != 4 || got[0].Label != "b" || got[1].Label != "a" {
		t.Fatalf("the folder with the newest file comes first: %+v", got)
	}
	var gone FolderFiles
	for _, ff := range got {
		if ff.Label == "gone" {
			gone = ff
		}
	}
	if gone.Error == "" {
		t.Error("a missing folder says so")
	}
	// Search by name, any case: folders with no match are left out (a
	// folder that can't be read stays, with its error).
	got = List(folders, "PLAN")
	if len(got) != 3 || len(got[0].Files) != 1 || got[0].Files[0].Name != "plan-v2.md" || got[1].Files[0].Name != "Plan.md" {
		t.Errorf("search: %+v", got)
	}
}

func TestListLimits(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < MaxPerFolder+5; i++ {
		write(t, dir, fmt.Sprintf("f%03d.txt", i), "x", time.Duration(i)*time.Second)
	}
	got := List([]Folder{{Kind: KindTask, Path: dir}}, "")
	if len(got[0].Files) != MaxPerFolder || got[0].More != 5 || got[0].Files[0].Name != "f000.txt" {
		t.Errorf("only the newest %d files: %d files, more %d, first %s", MaxPerFolder, len(got[0].Files), got[0].More, got[0].Files[0].Name)
	}
}

func TestReadRefusesPathsOutsideTheFolders(t *testing.T) {
	work, outside := t.TempDir(), t.TempDir()
	write(t, work, "notes/plan.md", "the plan", 0)
	write(t, work, ".env", "KEY=secret", 0)
	write(t, work, ".git/config", "[core]", 0)
	write(t, work, "node_modules/x.js", "js", 0)
	write(t, outside, "secret.txt", "outside", 0)
	folders := []Folder{{Kind: KindWorkspace, Path: work}}

	c, err := Read(folders, work, "notes/plan.md")
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := base64.StdEncoding.DecodeString(c.Data); string(data) != "the plan" || c.Type != "text/plain" || c.Name != "plan.md" || c.Folder != work {
		t.Errorf("read: %+v", c)
	}

	// A folder that is not in the list, even one that exists.
	if _, err := Read(folders, outside, "secret.txt"); err == nil || !strings.HasPrefix(err.Error(), "folder:") {
		t.Errorf("another folder: %v", err)
	}
	refused := []string{
		"", "../" + filepath.Base(outside) + "/secret.txt", "notes/../../x", "..", ".",
		filepath.Join(outside, "secret.txt"), "/etc/passwd", `notes\plan.md`,
		".env", ".git/config", "notes/.hidden", "node_modules/x.js",
	}
	for _, p := range refused {
		if _, err := Read(folders, work, p); err == nil || !strings.HasPrefix(err.Error(), "path:") {
			t.Errorf("%q: want a path error, got %v", p, err)
		}
	}
	if _, err := Read(folders, work, "notes/missing.md"); err == nil {
		t.Error("a missing file")
	}
	if _, err := Read(folders, work, "notes"); err == nil {
		t.Error("a folder is not a file")
	}

	// Links are never followed: not to a file outside, not through a
	// folder link, not even to a file inside.
	symlink(t, filepath.Join(outside, "secret.txt"), filepath.Join(work, "link.txt"))
	symlink(t, outside, filepath.Join(work, "linkdir"))
	symlink(t, filepath.Join(work, "notes", "plan.md"), filepath.Join(work, "inner.md"))
	for _, p := range []string{"link.txt", "linkdir/secret.txt", "inner.md"} {
		if _, err := Read(folders, work, p); err == nil || !strings.Contains(err.Error(), "link") {
			t.Errorf("%s: want a link error, got %v", p, err)
		}
	}
}

func TestReadThroughALinkedFolder(t *testing.T) {
	// The folder itself may be reached through a link (on macOS, /tmp).
	real := t.TempDir()
	write(t, real, "a.txt", "hi", 0)
	link := filepath.Join(t.TempDir(), "work")
	symlink(t, real, link)
	folders := []Folder{{Kind: KindProject, Path: link}}
	if got := List(folders, ""); len(got[0].Files) != 1 {
		t.Errorf("list: %+v", got)
	}
	if _, err := Read(folders, link, "a.txt"); err != nil {
		t.Error(err)
	}
}

func TestReadTypesAndSize(t *testing.T) {
	dir := t.TempDir()
	png, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")
	write(t, dir, "pic.png", string(png), 0)
	write(t, dir, "doc.pdf", "%PDF-1.4\n%\xe2\xe3\xcf\xd3\n", 0)
	write(t, dir, "page.html", "<html><script>alert(1)</script></html>", 0)
	write(t, dir, "pic-not-really.png", "just text", 0)
	write(t, dir, "app.bin", "\x00\x01\x02\xff", 0)
	folders := []Folder{{Kind: KindTask, Path: dir}}
	for name, want := range map[string]string{
		"pic.png": "image/png", "doc.pdf": "application/pdf",
		"page.html":          "text/plain", // shown as text, never as a web page
		"pic-not-really.png": "text/plain", // by content, not by name
		"app.bin":            "application/octet-stream",
	} {
		c, err := Read(folders, dir, name)
		if err != nil || c.Type != want {
			t.Errorf("%s: type %q, want %q (%v)", name, c.Type, want, err)
		}
	}

	big := filepath.Join(dir, "big.log")
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(MaxRead + 1); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if _, err := Read(folders, dir, "big.log"); err == nil || !strings.Contains(err.Error(), "too big") {
		t.Errorf("big file: %v", err)
	}
}
