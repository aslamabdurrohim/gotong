package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/secrets"
)

func TestAPIKey_EnvWins(t *testing.T) {
	sec := &secrets.Mem{}
	sec.Set(APIKeySecret, "sk-or-keychain")
	t.Setenv("OPENROUTER_API_KEY", "sk-or-env")
	if k, _ := LoadAPIKey(t.TempDir(), sec); k != "sk-or-env" {
		t.Errorf("got %q", k)
	}
}

func TestAPIKey_SaveAndLoadKeychain(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OPENROUTER_API_KEY", "")
	sec := &secrets.Mem{}

	if _, err := LoadAPIKey(dir, sec); !errors.Is(err, ErrNoAPIKey) {
		t.Fatalf("no key: err = %v", err)
	}
	if err := SaveAPIKey(dir, sec, "  sk-or-kc \n"); err != nil {
		t.Fatal(err)
	}
	if k, _ := LoadAPIKey(dir, sec); k != "sk-or-kc" {
		t.Errorf("got %q", k)
	}
	if _, err := os.Stat(filepath.Join(dir, keyFileName)); !os.IsNotExist(err) {
		t.Error("no key file should be written when the keychain works")
	}
}

func TestAPIKey_MigratesOldFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OPENROUTER_API_KEY", "")
	path := filepath.Join(dir, keyFileName)
	os.WriteFile(path, []byte("sk-or-old\n"), 0o600)
	sec := &secrets.Mem{}

	if k, _ := LoadAPIKey(dir, sec); k != "sk-or-old" {
		t.Fatalf("got %q", k)
	}
	if v, _ := sec.Get(APIKeySecret); v != "sk-or-old" {
		t.Errorf("keychain = %q", v)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("old key file should be deleted after migration")
	}
}

func TestAPIKey_FallbackWithoutKeychain(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OPENROUTER_API_KEY", "")
	sec := &secrets.Mem{FailWith: errors.New("no keychain")}

	if err := SaveAPIKey(dir, sec, "sk-or-file"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, keyFileName))
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("key file mode = %o, want 600", perm)
	}
	if k, _ := LoadAPIKey(dir, sec); k != "sk-or-file" {
		t.Errorf("got %q", k)
	}
}

func TestSaveAPIKey_Empty(t *testing.T) {
	if err := SaveAPIKey(t.TempDir(), &secrets.Mem{}, "   "); err == nil {
		t.Error("empty key should fail")
	}
}

// settings.json files from before #141 still have the removed local webhook
// fields: they load, and the other settings in them still count.
func TestSettings_OldWebhookFieldsIgnored(t *testing.T) {
	dir := t.TempDir()
	old := `{"webhookEnabled": true, "webhookPort": 47821, "maxHops": 5}`
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := LoadSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.MaxHops != 5 {
		t.Errorf("maxHops = %d, want 5", s.MaxHops)
	}
}
