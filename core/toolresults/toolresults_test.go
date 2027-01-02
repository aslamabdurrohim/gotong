package toolresults

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSaveAndRead(t *testing.T) {
	s := New(t.TempDir())
	text := strings.Repeat("héllo ", 10_000) // 60,000 characters, not all ASCII
	name, err := s.Save("assistant", "db__query", text)
	if err != nil {
		t.Fatal(err)
	}
	if !NameRE.MatchString(name) {
		t.Fatalf("name %q", name)
	}
	part, total, err := s.Read(name, 0, 0)
	if err != nil || total != 60_000 || len([]rune(part)) != ReadChars || !strings.HasPrefix(part, "héllo") {
		t.Fatalf("first read: %d of %d, %v", len([]rune(part)), total, err)
	}
	rest, _, _ := s.Read(name, ReadChars, 0)
	if part+rest != text {
		t.Fatal("the two pieces are not the whole result")
	}
	if end, _, _ := s.Read(name, total, 0); end != "" {
		t.Fatal("reading past the end should give nothing")
	}
	for _, bad := range []string{"../x", "tr_../../etc", "tr_0123456789ab.txt", "", "tr_XYZ"} {
		if _, _, err := s.Read(bad, 0, 0); err != ErrNotFound {
			t.Errorf("Read(%q) = %v, want ErrNotFound", bad, err)
		}
	}
}

// A result past MaxFileBytes keeps the start and says the rest was dropped.
func TestSave_CapsOneFile(t *testing.T) {
	s := New(t.TempDir())
	name, err := s.Save("a", "t", strings.Repeat("x", MaxFileBytes+1000))
	if err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(s.path(name))
	if info.Size() > MaxFileBytes+500 {
		t.Fatalf("file is %d bytes", info.Size())
	}
	raw, _ := os.ReadFile(s.path(name))
	if !strings.Contains(string(raw), "was not kept") {
		t.Fatal("no note about the dropped part")
	}
}

// Cleanup: files older than MaxAge go, then the oldest until the rest fit
// MaxTotalBytes; other files in the folder are never touched.
func TestClean(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	now := time.Now() // files get the real time when written, so the clock starts there
	s.Now = func() time.Time { return now }
	old, _ := s.Save("a", "t", "old")
	_ = os.Chtimes(s.path(old), now.Add(-8*24*time.Hour), now.Add(-8*24*time.Hour))
	other := filepath.Join(s.Folder(), "notes.txt")
	_ = os.WriteFile(other, []byte("not ours"), 0o600)
	s.Clean()
	if _, err := os.Stat(s.path(old)); !os.IsNotExist(err) {
		t.Fatal("a result older than 7 days is still there")
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal("cleanup removed a file that is not a saved result")
	}

	// Over the total: the oldest go first. 25 files of 9 MB = 225 MB.
	big := strings.Repeat("y", 9<<20)
	var names []string
	for i := 0; i < 25; i++ {
		n, err := s.Save("a", "t", big)
		if err != nil {
			t.Fatal(err)
		}
		at := now.Add(time.Duration(i-30) * time.Minute)
		_ = os.Chtimes(s.path(n), at, at)
		names = append(names, n)
	}
	s.Clean()
	var total int64
	entries, _ := os.ReadDir(s.Folder())
	for _, e := range entries {
		info, _ := e.Info()
		total += info.Size()
	}
	if total > MaxTotalBytes+int64(len("not ours")) {
		t.Fatalf("folder is %d MB", total>>20)
	}
	if _, err := os.Stat(s.path(names[0])); !os.IsNotExist(err) {
		t.Fatal("the oldest result should go first")
	}
	if _, err := os.Stat(s.path(names[24])); err != nil {
		t.Fatal("the newest result should stay")
	}
}
