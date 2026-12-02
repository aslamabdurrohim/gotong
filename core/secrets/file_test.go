package secrets

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestFile(t *testing.T) {
	f := &File{Path: filepath.Join(t.TempDir(), "secrets.json")}
	if _, err := f.Get("k"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if err := f.Set("k", "v1"); err != nil {
		t.Fatal(err)
	}
	if v, _ := f.Get("k"); v != "v1" {
		t.Fatalf("got %q", v)
	}
	if runtime.GOOS != "windows" {
		st, _ := os.Stat(f.Path)
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("mode %v", st.Mode().Perm())
		}
	}
	if err := f.Delete("k"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Get("k"); !errors.Is(err, ErrNotFound) {
		t.Fatal("deleted")
	}
}
