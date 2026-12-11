package app

import (
	"context"
	"encoding/json"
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

func TestSeveralLocalServersSetting(t *testing.T) {
	serve := func(model string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"data":[{"id":%q}]}`, model)
		}))
	}
	first, pc2 := serve("qwen3:4b"), serve("llama3.1:8b")
	defer first.Close()
	defer pc2.Close()
	dir := t.TempDir()
	a := &App{dir: dir, LLM: &llm.Client{}}
	ctx := context.Background()

	for name, bad := range map[string][]config.LocalServer{
		"no name":   {{URL: first.URL + "/v1"}, {URL: pc2.URL + "/v1"}},
		"bad name":  {{}, {Name: "PC 2!", URL: pc2.URL + "/v1"}},
		"same name": {{}, {Name: "pc2", URL: pc2.URL + "/v1"}, {Name: "pc2", URL: first.URL + "/v1"}},
		"no url":    {{}, {Name: "pc2"}},
		"bad url":   {{}, {Name: "pc2", URL: "ftp://x"}},
	} {
		if _, err := a.SetLocalServers(ctx, bad); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	l, err := a.SetLocalServers(ctx, []config.LocalServer{{Name: "ignored", URL: first.URL + "/v1"}, {Name: " PC2 ", URL: pc2.URL + "/v1/"}})
	if err != nil || len(l.Servers) != 2 {
		t.Fatalf("set: %+v, %v", l, err)
	}
	if l.Servers[0].Name != "" || l.Servers[1].Name != "pc2" || l.Servers[1].Models[0] != "local@pc2/llama3.1:8b" || l.Models[0] != "local/qwen3:4b" {
		t.Errorf("status: %+v", l)
	}
	// Saved for the next start (first server also in the old field).
	s, _ := config.LoadSettings(dir)
	if s.LocalModelsURL != first.URL+"/v1" || len(s.Locals()) != 2 || s.Locals()[1].Name != "pc2" {
		t.Errorf("saved %+v", s)
	}
	opts := a.localOptions(ctx)
	if len(opts) != 2 || opts[1].ID != "local@pc2/llama3.1:8b" || opts[1].Name != "llama3.1:8b (on pc2, free)" {
		t.Errorf("picker: %+v", opts)
	}
	// The setup page changes only the first server.
	if _, err := a.SetLocalModels(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if ss := a.LLM.LocalServers(); len(ss) != 2 || ss[0].URL != "" || ss[1].Name != "pc2" {
		t.Errorf("after turning the first off: %+v", ss)
	}
	// A server that is down doesn't hide the others.
	pc2.Close()
	if l := a.LocalModels(ctx); l.Servers[1].Error == "" {
		t.Error("no error for a stopped server")
	}
}

func TestLocalsFromOldSettings(t *testing.T) {
	s := config.Settings{LocalModelsURL: "http://127.0.0.1:11434/v1"}
	if l := s.Locals(); len(l) != 1 || l[0].URL != s.LocalModelsURL || l[0].Name != "" {
		t.Errorf("old file: %+v", l)
	}
	s.SetLocals([]config.LocalServer{{URL: "http://a/v1"}, {Name: "pc2", URL: "http://b/v1"}})
	// An older version that changes only localModelsUrl still moves the first server.
	s.LocalModelsURL = "http://c/v1"
	if l := s.Locals(); len(l) != 2 || l[0].URL != "http://c/v1" || l[1].URL != "http://b/v1" {
		t.Errorf("mixed: %+v", l)
	}
	if !s.AnyLocal() || (config.Settings{}).AnyLocal() {
		t.Error("AnyLocal")
	}
}

func TestLocalModelsThatSeeImages(t *testing.T) {
	shows := 0
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"gemma3:4b"},{"id":"qwen3:8b"}]}`)
		case "/api/show":
			shows++
			var in struct {
				Model string `json:"model"`
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in.Model == "gemma3:4b" {
				fmt.Fprint(w, `{"capabilities":["completion","vision"]}`)
			} else {
				fmt.Fprint(w, `{"capabilities":["completion","tools"]}`)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer local.Close()
	a := &App{dir: t.TempDir(), LLM: &llm.Client{}}
	ctx := context.Background()
	if _, err := a.SetLocalModels(ctx, local.URL+"/v1"); err != nil {
		t.Fatal(err)
	}
	if !a.seesImages("local/gemma3:4b") || a.seesImages("local/qwen3:8b") || a.seesImages("local@nope/x") {
		t.Error("wrong answer for which local models see images")
	}
	n := shows
	a.seesImages("local/gemma3:4b")
	if shows != n {
		t.Error("the answer was not kept")
	}
	opts := a.localOptions(ctx)
	if len(opts) != 2 || !opts[0].Images || opts[0].Name != "gemma3:4b (local, free, sees images)" ||
		opts[1].Images || opts[1].Name != "qwen3:8b (local, free)" {
		t.Errorf("options: %+v", opts)
	}
}
