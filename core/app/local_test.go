package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/llm"
)

func TestLocalModelsSetting(t *testing.T) {
	or := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[{"id":"openai/gpt-4o-mini","name":"GPT-4o mini","supported_parameters":["tools"],"pricing":{"prompt":"0.00000015","completion":"0.0000006"}}]}`)
	}))
	defer or.Close()
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[{"id":"qwen3:8b"}]}`)
	}))
	defer local.Close()

	dir := t.TempDir()
	a := &App{dir: dir, LLM: &llm.Client{BaseURL: or.URL, APIKey: "k"}}
	ctx := context.Background()
	for _, bad := range []string{"ftp://x", "127.0.0.1:11434", "http://user:pw@host/v1", "http://"} {
		if _, err := a.SetLocalModels(ctx, bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	l, err := a.SetLocalModels(ctx, local.URL+"/v1/")
	if err != nil || l.Error != "" || len(l.Models) != 1 || l.Models[0] != "local/qwen3:8b" {
		t.Fatalf("set: %+v, %v", l, err)
	}
	if s, _ := config.LoadSettings(dir); s.LocalModelsURL != local.URL+"/v1" {
		t.Errorf("saved %q", s.LocalModelsURL)
	}
	ms, err := a.Models(ctx)
	if err != nil || len(ms) != 2 || ms[0].ID != "openai/gpt-4o-mini" || ms[1].ID != "local/qwen3:8b" || ms[1].PromptPerM != 0 {
		t.Fatalf("models: %+v, %v", ms, err)
	}
	// A server that is down: Settings says why, the model list just leaves it out.
	local.Close()
	start := time.Now()
	if l := a.LocalModels(ctx); l.Error == "" {
		t.Error("no error for a stopped server")
	}
	if ms, _ := a.Models(ctx); len(ms) != 1 || time.Since(start) > 10*time.Second {
		t.Errorf("models with the local server down: %d", len(ms))
	}
	if l, err := a.SetLocalModels(ctx, ""); err != nil || l.URL != "" || a.LLM.LocalURL() != "" {
		t.Errorf("turning off: %+v %v", l, err)
	}
}
