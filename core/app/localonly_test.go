package app

import (
	"context"
	"errors"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/secrets"
)

// Without an OpenRouter key the core waits, unless a local model server
// is set: then it starts with local models only.
func TestStartLocalOnly(t *testing.T) {
	t.Setenv("GOTONG_HOME", t.TempDir())
	t.Setenv("OPENROUTER_API_KEY", "")
	old := Keychain
	Keychain = &secrets.Mem{}
	t.Cleanup(func() { Keychain = old })
	dir, err := config.Dir()
	if err != nil {
		t.Fatal(err)
	}

	if _, err := Start(context.Background(), nil); !errors.Is(err, config.ErrNoAPIKey) {
		t.Fatalf("no key, no local: err = %v", err)
	}
	if _, err := SaveLocalURL(dir, "ftp://x"); err == nil {
		t.Fatal("bad address accepted")
	}
	if got, err := SaveLocalURL(dir, " http://127.0.0.1:11434/v1/ "); err != nil || got != "http://127.0.0.1:11434/v1" {
		t.Fatalf("save: %q %v", got, err)
	}
	a, err := Start(context.Background(), nil)
	if err != nil {
		t.Fatalf("local only: %v", err)
	}
	defer a.Close()
	if a.LLM.LocalURL() != "http://127.0.0.1:11434/v1" {
		t.Errorf("local url = %q", a.LLM.LocalURL())
	}
}
