package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/secrets"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/web"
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

// Without an OpenRouter key, helper jobs (conversation summaries, reading
// long pages) use the agent's own local model instead of the cloud read
// model, which can't run.
func TestHelperModelWithoutKey(t *testing.T) {
	var asked []string
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		asked = append(asked, req.Model)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"short answer\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer local.Close()

	t.Setenv("GOTONG_HOME", t.TempDir())
	t.Setenv("OPENROUTER_API_KEY", "")
	old := Keychain
	Keychain = &secrets.Mem{}
	t.Cleanup(func() { Keychain = old })
	dir, err := config.Dir()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SaveLocalURL(dir, local.URL+"/v1"); err != nil {
		t.Fatal(err)
	}
	a, err := Start(context.Background(), service.EmitterFunc(func(string, any) {}))
	if err != nil {
		t.Fatalf("local only: %v", err)
	}
	defer a.Close()
	for _, ag := range []agent.Agent{{Handle: "near", Model: "local/qwen3:8b"}, {Handle: "far", Model: "openai/gpt-4o-mini"}} {
		if _, err := a.Service.SaveAgent(ag, true); err != nil {
			t.Fatal(err)
		}
	}

	ctx := agent.WithAgent(context.Background(), "near")
	text, model, _, err := a.summarizeConversation(ctx, "", []string{"[@you]: hello"})
	if err != nil || text != "short answer" || model != "local/qwen3:8b" {
		t.Fatalf("summary: %q %q %v", text, model, err)
	}
	if got, err := a.askPage(ctx, web.Page{URL: "https://example.com", Markdown: "long page"}, "what?"); err != nil || !strings.Contains(got, "read by local/qwen3:8b") {
		t.Fatalf("read page: %q %v", got, err)
	}
	if len(asked) != 2 || asked[0] != "qwen3:8b" {
		t.Errorf("local server asked for %v", asked)
	}

	// An agent on a cloud model, or no agent: the cloud read model is
	// kept and fails with the clear no-key error.
	for _, h := range []string{"far", ""} {
		_, _, _, err := a.summarizeConversation(agent.WithAgent(context.Background(), h), "", []string{"[@you]: hi"})
		if !errors.Is(err, llm.ErrNoKey) {
			t.Errorf("agent %q: err = %v", h, err)
		}
	}

	// With a key, the read model from Settings is used as before.
	a.LLM.SetAPIKey("k")
	if m := a.helperModel(ctx); m != config.DefaultWebReadModel {
		t.Errorf("with a key: %q", m)
	}
}
