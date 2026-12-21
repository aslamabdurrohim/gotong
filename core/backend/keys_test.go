package backend

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/app"
	"github.com/aslamabdurrohim/gotong/core/secrets"
)

// A paired device can set the server's keys, never read them; setting the
// OpenRouter key starts agents that were waiting for it.
func TestKeysFromApps(t *testing.T) {
	t.Setenv("GOTONG_HOME", t.TempDir())
	t.Setenv("OPENROUTER_API_KEY", "")
	t.Setenv("TAVILY_API_KEY", "")
	old := app.Keychain
	app.Keychain = &secrets.Mem{}
	t.Cleanup(func() { app.Keychain = old })

	b := &Backend{}
	b.Start(context.Background(), nil)
	defer b.Close()
	if st := b.Status(); st.Ready || !st.NeedsKey {
		t.Fatalf("without a key: %+v", st)
	}
	if k := b.Keys(); k.OpenRouter || k.Tavily {
		t.Fatalf("keys before: %+v", k)
	}

	// Tavily works before the agents have started.
	if _, err := b.SaveTavilyKey("tvly one"); err == nil {
		t.Fatal("a key with a space was saved")
	}
	if k, err := b.SaveTavilyKey(" tvly-secret-1 "); err != nil || !k.Tavily {
		t.Fatalf("tavily: %+v %v", k, err)
	}

	if _, err := b.SaveOpenRouterKey("  "); err == nil {
		t.Fatal("an empty OpenRouter key was saved")
	}
	st, err := b.SaveOpenRouterKey("sk-or-v1-secret-2")
	if err != nil || !st.Ready {
		t.Fatalf("openrouter: ready=%v err=%v (%s)", st.Ready, err, st.Error)
	}
	// Replacing it while the agents run, and the Tavily key too.
	if _, err := b.SaveOpenRouterKey("sk-or-v1-secret-3"); err != nil {
		t.Fatal(err)
	}
	if k, err := b.SaveTavilyKey(""); err != nil || k.Tavily {
		t.Fatalf("remove tavily: %+v %v", k, err)
	}
	if _, err := b.SaveTavilyKey("tvly-secret-4"); err != nil {
		t.Fatal(err)
	}

	k := b.Keys()
	if !k.OpenRouter || !k.Tavily || k.OpenRouterFromEnv || k.TavilyFromEnv {
		t.Fatalf("keys after: %+v", k)
	}
	out, _ := json.Marshal(struct {
		K app.KeyStatus
		S Status
	}{k, b.Status()})
	if strings.Contains(string(out), "secret") {
		t.Fatalf("a key came back: %s", out)
	}

	// A key from the environment wins on the server, so the apps can't
	// change it there.
	t.Setenv("OPENROUTER_API_KEY", "sk-or-v1-from-env")
	t.Setenv("TAVILY_API_KEY", "tvly-from-env")
	if _, err := b.SaveOpenRouterKey("sk-or-v1-other"); err == nil || !strings.Contains(err.Error(), "OPENROUTER_API_KEY") {
		t.Fatalf("env openrouter: %v", err)
	}
	if _, err := b.SaveTavilyKey("tvly-other"); err == nil || !strings.Contains(err.Error(), "TAVILY_API_KEY") {
		t.Fatalf("env tavily: %v", err)
	}
	if k := b.Keys(); !k.OpenRouterFromEnv || !k.TavilyFromEnv {
		t.Fatalf("env flags: %+v", k)
	}
}

// A new server without an OpenRouter key can start with only local models,
// set from a paired app.
func TestLocalModelsFromApp(t *testing.T) {
	t.Setenv("GOTONG_HOME", t.TempDir())
	t.Setenv("OPENROUTER_API_KEY", "")
	old := app.Keychain
	app.Keychain = &secrets.Mem{}
	t.Cleanup(func() { app.Keychain = old })

	b := &Backend{}
	b.Start(context.Background(), nil)
	defer b.Close()
	if st := b.Status(); st.Ready || !st.NeedsKey {
		t.Fatalf("without a key: %+v", st)
	}
	if _, err := b.SaveLocalModelsURL("ftp://127.0.0.1/v1"); err == nil {
		t.Fatal("a non-http address was taken")
	}
	if st := b.Status(); st.Ready {
		t.Fatalf("started after a bad address: %+v", st)
	}
	st, err := b.SaveLocalModelsURL("http://127.0.0.1:1/v1")
	if err != nil {
		t.Fatal(err)
	}
	if !st.Ready {
		t.Fatalf("not started with local models: %+v", st)
	}
	if k := b.Keys(); k.OpenRouter {
		t.Fatalf("an OpenRouter key appeared: %+v", k)
	}
}
