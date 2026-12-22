package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLocalModelGoesToLocalServer(t *testing.T) {
	var orCalls int
	or := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		orCalls++
		var req Request
		_ = json.NewDecoder(r.Body).Decode(&req)
		for _, m := range req.Models {
			if IsLocal(m) {
				t.Errorf("local fallback sent to OpenRouter: %v", req.Models)
			}
		}
		fmt.Fprint(w, sse(`{"id":"g","model":"openai/x","choices":[{"delta":{"content":"cloud"},"finish_reason":"stop"}]}`, "[DONE]"))
	}))
	defer or.Close()
	var got Request
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprint(w, `{"object":"list","data":[{"id":"llama3.2","object":"model"},{"id":"qwen3:8b","object":"model"}]}`)
			return
		case "/v1/chat/completions":
		default:
			t.Errorf("path %s", r.URL.Path)
		}
		if a := r.Header.Get("Authorization"); a != "" {
			t.Errorf("OpenRouter key sent to the local server: %q", a)
		}
		if r.Header.Get("X-Title") != "" {
			t.Error("OpenRouter headers sent to the local server")
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		fmt.Fprint(w, sse(`{"id":"l","model":"llama3.2","choices":[{"delta":{"content":"hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":2,"completion_tokens":1,"total_tokens":3}}`, "[DONE]"))
	}))
	defer local.Close()

	c := &Client{BaseURL: or.URL, APIKey: "sk-or-secret", AppTitle: "Gotong"}
	ctx := context.Background()
	msgs := []Message{{Role: RoleUser, Content: "hi"}}

	if _, err := c.StreamChat(ctx, Request{Model: "local/llama3.2", Messages: msgs}, nil); !errors.Is(err, ErrNoLocal) {
		t.Fatalf("no address: err = %v", err)
	}
	c.SetLocalURL(local.URL + "/v1/")
	res, err := c.StreamChat(ctx, Request{Model: "local/llama3.2", Models: []string{"local/llama3.2", "openai/x"}, Messages: msgs}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got.StreamOptions == nil || !got.StreamOptions.IncludeUsage {
		t.Error("local request does not ask for usage (stream_options.include_usage)")
	}
	if got.Model != "llama3.2" || len(got.Models) != 0 {
		t.Errorf("local request: model %q models %v", got.Model, got.Models)
	}
	if res.Content != "hi" || res.Model != "local/llama3.2" || res.Usage.Cost != 0 {
		t.Errorf("result = %+v", res)
	}
	if orCalls != 0 {
		t.Error("OpenRouter was called for a local model")
	}

	// An OpenRouter model with a local fallback: the local one is left out.
	if _, err := c.StreamChat(ctx, Request{Model: "openai/x", Models: []string{"openai/x", "local/llama3.2"}, Messages: msgs}, nil); err != nil {
		t.Fatal(err)
	}
	if orCalls != 1 {
		t.Errorf("OpenRouter calls = %d", orCalls)
	}

	ms, err := c.ListLocalModels(ctx)
	if err != nil || len(ms) != 2 || ms[0].ID != "local/llama3.2" || ms[1].Name != "local/qwen3:8b" {
		t.Fatalf("local models = %+v, %v", ms, err)
	}
}

// Without an OpenRouter key, cloud models fail at once (no network call)
// and local models still work.
func TestNoKeyLocalOnly(t *testing.T) {
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, sse(`{"id":"l","model":"m","choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`, "[DONE]"))
	}))
	defer local.Close()
	or := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("OpenRouter called without a key")
	}))
	defer or.Close()
	c := &Client{BaseURL: or.URL}
	c.SetLocalURL(local.URL + "/v1")
	msgs := []Message{{Role: RoleUser, Content: "hi"}}
	if _, err := c.StreamChat(context.Background(), Request{Model: "openai/x", Messages: msgs}, nil); !errors.Is(err, ErrNoKey) {
		t.Fatalf("cloud model without key: err = %v", err)
	}
	res, err := c.StreamChat(context.Background(), Request{Model: "local/m", Messages: msgs}, nil)
	if err != nil || res.Content != "ok" {
		t.Fatalf("local model: %v %+v", err, res)
	}
}

func TestLocalContexts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/ps" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"models":[{"name":"qwen3:4b","model":"qwen3:4b","context_length":4096},{"name":"old","context_length":0}]}`)
	}))
	defer srv.Close()
	c := &Client{}
	if _, err := c.LocalContexts(context.Background()); !errors.Is(err, ErrNoLocal) {
		t.Errorf("off: %v", err)
	}
	c.SetLocalURL(srv.URL + "/v1")
	m, err := c.LocalContexts(context.Background())
	if err != nil || len(m) != 1 || m["local/qwen3:4b"] != 4096 {
		t.Fatalf("contexts = %v, %v", m, err)
	}
	c.SetLocalURL(srv.URL + "/other/v1") // not Ollama: no /api/ps
	if _, err := c.LocalContexts(context.Background()); err == nil {
		t.Error("no /api/ps should be an error")
	}
}

func TestMessagePartsJSON(t *testing.T) {
	m := Message{Role: RoleUser, Content: "look", Parts: []ContentPart{
		{Type: "image_url", ImageURL: &ImageURL{URL: "data:image/png;base64,AA=="}},
		{Type: "file", File: &FileData{Filename: "a.pdf", FileData: "data:application/pdf;base64,AA=="}},
	}}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"role":"user","content":[{"type":"text","text":"look"},{"type":"image_url","image_url":{"url":"data:image/png;base64,AA=="}},{"type":"file","file":{"filename":"a.pdf","file_data":"data:application/pdf;base64,AA=="}}]}`
	if string(b) != want {
		t.Errorf("got  %s\nwant %s", b, want)
	}
	var back Message
	if err := json.Unmarshal(b, &back); err != nil || back.Content != "look" || len(back.Parts) != 2 || back.Parts[1].File.Filename != "a.pdf" {
		t.Errorf("round trip: %+v %v", back, err)
	}
	b, _ = json.Marshal(Message{Role: RoleUser, Content: "plain"})
	if string(b) != `{"role":"user","content":"plain"}` {
		t.Errorf("plain: %s", b)
	}
	if !HasFileParts([]Message{back}) || HasFileParts([]Message{{Content: "x"}}) {
		t.Error("HasFileParts")
	}
}

func TestPDFPluginOnlyForOpenRouter(t *testing.T) {
	var got Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		fmt.Fprint(w, sse(`{"id":"g","model":"x","choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`, "[DONE]"))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, APIKey: "k"}
	pdf := []Message{{Role: RoleUser, Content: "read", Parts: []ContentPart{{Type: "file", File: &FileData{Filename: "a.pdf", FileData: "data:application/pdf;base64,AA=="}}}}}
	if _, err := c.StreamChat(context.Background(), Request{Model: "openai/x", Messages: pdf}, nil); err != nil {
		t.Fatal(err)
	}
	if len(got.Plugins) != 1 || got.Plugins[0].ID != "file-parser" || got.Plugins[0].PDF.Engine != FreePDFEngine {
		t.Errorf("plugins = %+v", got.Plugins)
	}
	got = Request{}
	if _, err := c.StreamChat(context.Background(), Request{Model: "openai/x", Messages: []Message{{Role: RoleUser, Content: "hi"}}}, nil); err != nil {
		t.Fatal(err)
	}
	if len(got.Plugins) != 0 {
		t.Errorf("plugins without a PDF: %+v", got.Plugins)
	}
}

// A model that reads PDFs itself gets the PDF as it is; others get the
// free text reader.
func TestPDFNativeForModelsThatReadFiles(t *testing.T) {
	var got Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		fmt.Fprint(w, sse(`{"id":"g","model":"x","choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`, "[DONE]"))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, APIKey: "k", ReadsPDFs: func(m string) bool { return m == "anthropic/sonnet" }}
	pdf := []Message{{Role: RoleUser, Content: "read", Parts: []ContentPart{{Type: "file", File: &FileData{Filename: "a.pdf", FileData: "data:application/pdf;base64,AA=="}}}}}
	for model, want := range map[string]string{"anthropic/sonnet": NativePDFEngine, "deepseek/x": FreePDFEngine} {
		got = Request{}
		if _, err := c.StreamChat(context.Background(), Request{Model: model, Messages: pdf}, nil); err != nil {
			t.Fatal(err)
		}
		if len(got.Plugins) != 1 || got.Plugins[0].PDF.Engine != want {
			t.Errorf("%s: plugins = %+v, want engine %s", model, got.Plugins, want)
		}
	}
	// The agent's own model decides, not its backup models.
	got = Request{}
	if _, err := c.StreamChat(context.Background(), Request{Model: "anthropic/sonnet", Models: []string{"anthropic/sonnet", "deepseek/x"}, Messages: pdf}, nil); err != nil {
		t.Fatal(err)
	}
	if len(got.Plugins) != 1 || got.Plugins[0].PDF.Engine != NativePDFEngine {
		t.Errorf("with a backup: plugins = %+v", got.Plugins)
	}
}

func TestSplitLocal(t *testing.T) {
	for id, want := range map[string][3]string{
		"local/qwen3:4b":             {"", "qwen3:4b", "true"},
		"local/hf.co/user/model":     {"", "hf.co/user/model", "true"},
		"local@pc2/llama3.1:8b":      {"pc2", "llama3.1:8b", "true"},
		"local@pc2/hf.co/user/model": {"pc2", "hf.co/user/model", "true"},
		"local@/x":                   {"", "", "false"},
		"local@pc2":                  {"", "", "false"},
		"openai/gpt-4o-mini":         {"", "", "false"},
		"localish/model":             {"", "", "false"},
	} {
		s, n, ok := SplitLocal(id)
		if got := [3]string{s, n, fmt.Sprint(ok)}; got != want {
			t.Errorf("%s: %v, want %v", id, got, want)
		}
		if ok && LocalModelPrefix(s)+n != id {
			t.Errorf("%s: does not round-trip", id)
		}
	}
}

func TestSeveralLocalServers(t *testing.T) {
	serve := func(tag string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/models":
				fmt.Fprintf(w, `{"object":"list","data":[{"id":"%s-model","object":"model"}]}`, tag)
			case "/v1/chat/completions":
				var req Request
				_ = json.NewDecoder(r.Body).Decode(&req)
				fmt.Fprint(w, sse(fmt.Sprintf(`{"id":"g","model":%q,"choices":[{"delta":{"content":"from %s"},"finish_reason":"stop"}]}`, req.Model, tag), "[DONE]"))
			default:
				http.NotFound(w, r)
			}
		}))
	}
	a, b := serve("a"), serve("b")
	defer a.Close()
	defer b.Close()
	c := &Client{}
	c.SetLocalServers([]LocalServer{{URL: a.URL + "/v1/"}, {Name: "pc2", URL: b.URL + "/v1"}})

	ms, err := c.ListLocalModelsOn(context.Background(), "pc2")
	if err != nil || len(ms) != 1 || ms[0].ID != "local@pc2/b-model" {
		t.Fatalf("pc2 models = %+v, %v", ms, err)
	}
	for model, want := range map[string]string{"local/a-model": "from a", "local@pc2/b-model": "from b"} {
		var text string
		res, err := c.StreamChat(context.Background(), Request{Model: model, Messages: []Message{{Role: "user", Content: "hi"}}}, func(d Delta) { text += d.Content })
		if err != nil || text != want || res.Model != model {
			t.Errorf("%s: %q, model %q, %v", model, text, res.Model, err)
		}
	}
	if _, err := c.StreamChat(context.Background(), Request{Model: "local@nope/x"}, func(Delta) {}); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("unknown server: %v", err)
	}
	// SetLocalURL changes the first server and keeps the others.
	c.SetLocalURL("")
	if ss := c.LocalServers(); len(ss) != 2 || ss[0].URL != "" || ss[1].Name != "pc2" {
		t.Errorf("servers = %+v", ss)
	}
	if _, err := c.StreamChat(context.Background(), Request{Model: "local/a-model"}, func(Delta) {}); !errors.Is(err, ErrNoLocal) {
		t.Errorf("first server off: %v", err)
	}
}

func TestLocalCapabilities(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/show" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var in struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		switch in.Model {
		case "gemma3:4b":
			fmt.Fprint(w, `{"template":"x","capabilities":["completion","vision","tools"]}`)
		case "qwen3:8b":
			fmt.Fprint(w, `{"capabilities":["completion","tools"]}`)
		default:
			http.Error(w, `{"error":"model not found"}`, http.StatusNotFound)
		}
	}))
	defer srv.Close()
	c := &Client{}
	c.SetLocalServers([]LocalServer{{URL: srv.URL + "/v1"}, {Name: "pc2", URL: srv.URL + "/v1"}})
	for _, name := range []string{"", "pc2"} {
		caps, err := c.LocalCapabilitiesOn(context.Background(), name, "gemma3:4b")
		if err != nil || strings.Join(caps, ",") != "completion,vision,tools" {
			t.Errorf("%q gemma: %v %v", name, caps, err)
		}
	}
	if caps, err := c.LocalCapabilitiesOn(context.Background(), "", "qwen3:8b"); err != nil || len(caps) != 2 {
		t.Errorf("qwen: %v %v", caps, err)
	}
	if _, err := c.LocalCapabilitiesOn(context.Background(), "", "nope"); err == nil {
		t.Error("unknown model: no error")
	}
	if _, err := c.LocalCapabilitiesOn(context.Background(), "nope", "gemma3:4b"); err == nil {
		t.Error("unknown server: no error")
	}
}
