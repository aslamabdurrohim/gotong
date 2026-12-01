package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestAPIKey_EnvThenFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OPENROUTER_API_KEY", "")

	if _, err := LoadAPIKey(dir); !errors.Is(err, ErrNoAPIKey) {
		t.Fatalf("no key: err = %v", err)
	}
	if err := SaveAPIKey(dir, "  sk-or-file \n"); err != nil {
		t.Fatal(err)
	}
	if k, _ := LoadAPIKey(dir); k != "sk-or-file" {
		t.Errorf("file key = %q", k)
	}
	info, err := os.Stat(filepath.Join(dir, keyFileName))
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("key file mode = %o, want 600", perm)
	}

	t.Setenv("OPENROUTER_API_KEY", "sk-or-env")
	if k, _ := LoadAPIKey(dir); k != "sk-or-env" {
		t.Errorf("env should win, got %q", k)
	}
}

func TestSaveAPIKey_Empty(t *testing.T) {
	if err := SaveAPIKey(t.TempDir(), "   "); err == nil {
		t.Error("empty key should fail")
	}
}
