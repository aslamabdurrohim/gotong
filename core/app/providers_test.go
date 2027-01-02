package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/secrets"
)

// fakeOpenRouterKeys is a fake OpenRouter: keys with "bad" are refused,
// /models has two models.
func fakeOpenRouterKeys(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.Header.Get("Authorization"), "bad") {
			w.WriteHeader(401)
			fmt.Fprint(w, `{"error":{"message":"invalid key"}}`)
			return
		}
		switch r.URL.Path {
		case "/key":
			fmt.Fprint(w, `{"data":{"usage":1}}`)
		case "/credits":
			fmt.Fprint(w, `{"data":{"total_credits":10,"total_usage":4}}`)
		case "/models":
			fmt.Fprint(w, `{"data":[{"id":"openai/gpt-5.6","name":"GPT-5.6","pricing":{"prompt":"0.000001","completion":"0.000002"}},`+
				`{"id":"google/gemini","name":"Gemini","pricing":{"prompt":"0","completion":"0"}}]}`)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func providerApp(t *testing.T) *App {
	t.Setenv("OPENROUTER_API_KEY", "")
	or := fakeOpenRouterKeys(t)
	an := fakeAnthropic(t) // also gives a fresh in-memory keychain
	return &App{dir: t.TempDir(), LLM: &llm.Client{BaseURL: or.URL, AnthropicURL: an.URL}}
}

func TestProviders_AddSeveralOfOneProvider(t *testing.T) {
	a := providerApp(t)
	ctx := context.Background()

	if _, err := a.AddProvider(ctx, "openrouter", "OpenRouter Work", "sk-or-bad", ""); err == nil || !strings.Contains(err.Error(), "did not accept") {
		t.Errorf("a refused key: %v", err)
	}
	work, err := a.AddProvider(ctx, "openrouter", " OpenRouter   Work ", "sk-or-work", "")
	if err != nil || work.ID != "openrouter" || work.Name != "OpenRouter Work" {
		t.Fatalf("the first OpenRouter connection gets the short ID: %+v %v", work, err)
	}
	if _, err := a.AddProvider(ctx, "openrouter", "openrouter work", "sk-or-x", ""); err == nil || !strings.Contains(err.Error(), "is taken") {
		t.Errorf("a name in use: %v", err)
	}
	private, err := a.AddProvider(ctx, "openrouter", "OpenRouter Private", "sk-or-private", "")
	if err != nil || private.ID != "openrouter-private" {
		t.Fatalf("second: %+v %v", private, err)
	}
	if _, err := a.AddProvider(ctx, "anthropic", "Claude", "sk-or-nope", ""); err == nil || !strings.Contains(err.Error(), "starts with sk-ant-") {
		t.Errorf("wrong key form: %v", err)
	}
	if _, err := a.AddProvider(ctx, "anthropic", "Claude", "sk-ant-good", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := a.AddProvider(ctx, "nobody", "X", "k", ""); err == nil {
		t.Error("an unknown provider must be refused")
	}

	// Keys are kept apart; the first ones keep the older key names.
	if k, _ := Keychain.Get(config.APIKeySecret); k != "sk-or-work" {
		t.Errorf("first OpenRouter key = %q", k)
	}
	if k, _ := Keychain.Get("provider-key-openrouter-private"); k != "sk-or-private" {
		t.Errorf("second key = %q", k)
	}
	s, _ := config.LoadSettings(a.dir)
	if len(s.Providers) != 3 {
		t.Errorf("settings.json providers = %+v", s.Providers)
	}

	ms, err := a.Models(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]ModelOption{}
	for _, m := range ms {
		ids[m.ID] = m
	}
	if m := ids["openai/gpt-5.6"]; m.Conn != "openrouter" || m.ConnName != "OpenRouter Work" {
		t.Errorf("first connection's model: %+v", m)
	}
	if m := ids["openrouter@openrouter-private/openai/gpt-5.6"]; m.ConnName != "OpenRouter Private" || m.PromptPerM != 1 {
		t.Errorf("second connection's model: %+v (all: %v)", m, len(ms))
	}
	if m := ids["claude/claude-sonnet-5-6"]; m.ConnName != "Claude" {
		t.Errorf("Anthropic model: %+v", m)
	}
	if !a.readsPDFs("anthropic@x/claude-sonnet-5-6") || a.readsPDFs("openrouter@openrouter-private/google/gemini") {
		t.Error("readsPDFs: Claude always; OpenRouter models from the list")
	}

	vs := a.Providers(ctx)
	if len(vs) != 3 || vs[1].Name != "OpenRouter Private" || vs[1].Models != 2 || !vs[1].HasKey || vs[2].Models != 1 {
		t.Errorf("providers = %+v", vs)
	}
	u, err := a.ProviderUsage(ctx, "openrouter-private")
	if err != nil || u.CreditsTotal == nil || *u.CreditsTotal != 10 {
		t.Errorf("usage = %+v %v", u, err)
	}

	if err := a.RenameProvider("openrouter-private", "Private"); err != nil {
		t.Fatal(err)
	}
	if err := a.RenameProvider("openrouter-private", "OpenRouter Work"); err == nil {
		t.Error("rename to a name in use")
	}
	if err := a.SetProviderKey(ctx, "openrouter-private", "sk-or-bad2"); err == nil {
		t.Error("a refused new key must not be saved")
	}
	if err := a.SetProviderKey(ctx, "openrouter-private", "sk-or-private2"); err != nil {
		t.Fatal(err)
	}

	// Removing the first OpenRouter connection: short IDs now use the next one.
	if err := a.RemoveProvider("openrouter"); err != nil {
		t.Fatal(err)
	}
	if _, err := config.LoadAPIKey(a.dir, Keychain); err == nil {
		t.Error("the first OpenRouter key should be gone")
	}
	conns := providerConns(a.dir)
	if c, _ := defaultConn(conns, llm.ProviderOpenRouter); c.ID != "openrouter-private" {
		t.Errorf("default after remove = %+v", c)
	}
	if got := a.connOfModel(conns, "openai/gpt-5.6"); got != "openrouter-private" {
		t.Errorf("short IDs now go to %q", got)
	}
	// A new first OpenRouter connection gets the short ID back.
	again, err := a.AddProvider(ctx, "openrouter", "OpenRouter Home", "sk-or-home", "")
	if err != nil || again.ID != "openrouter" {
		t.Errorf("re-added: %+v %v", again, err)
	}
}

func TestProviders_OlderKeysShowAsProviders(t *testing.T) {
	a := providerApp(t)
	if err := config.SaveAPIKey(a.dir, Keychain, "sk-or-old"); err != nil {
		t.Fatal(err)
	}
	if err := Keychain.Set(config.AnthropicKeySecret, "sk-ant-good"); err != nil {
		t.Fatal(err)
	}
	conns := providerConns(a.dir)
	if len(conns) != 2 || conns[0].ID != "openrouter" || conns[1].ID != "anthropic" {
		t.Fatalf("conns = %+v", conns)
	}
	if !AnyProviderKey(a.dir) {
		t.Error("AnyProviderKey")
	}
	a.applyProviders()
	if !a.LLM.HasKey() || !a.LLM.HasAnthropicKey() {
		t.Error("the older keys must be in use")
	}
	// Renaming writes the list; the keys stay where they were.
	if err := a.RenameProvider("openrouter", "OpenRouter Work"); err != nil {
		t.Fatal(err)
	}
	if k, _ := config.LoadAPIKey(a.dir, Keychain); k != "sk-or-old" {
		t.Errorf("key = %q", k)
	}
	if conns := providerConns(a.dir); conns[0].Name != "OpenRouter Work" || len(conns) != 2 {
		t.Errorf("after rename: %+v", conns)
	}
	// With every key removed, no OpenRouter key is left in the client.
	_ = a.RemoveProvider("openrouter")
	_ = a.RemoveProvider("anthropic")
	if a.LLM.HasKey() || a.LLM.HasAnthropicKey() || AnyProviderKey(a.dir) {
		t.Error("removed keys must not stay in use")
	}
	var _ secrets.Store = Keychain
}

func TestConnModelProblem(t *testing.T) {
	a := providerApp(t)
	ctx := context.Background()
	if _, err := a.AddProvider(ctx, "openrouter", "OpenRouter", "sk-or-1", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := a.AddProvider(ctx, "openrouter", "OpenRouter Work", "sk-or-2", ""); err != nil {
		t.Fatal(err)
	}
	known := map[string]bool{"openai/gpt-5.6": true}
	if st, d := a.connModelProblem("openrouter", "openrouter-work", "openai/gpt-5.6", "openrouter@openrouter-work/openai/gpt-5.6", known, nil); st != "" {
		t.Errorf("fine model: %s %s", st, d)
	}
	if st, d := a.connModelProblem("openrouter", "openrouter-work", "x/gone", "openrouter@openrouter-work/x/gone", known, nil); st == "" || !strings.Contains(d, "not on OpenRouter") {
		t.Errorf("gone model: %q", d)
	}
	if st, d := a.connModelProblem("openrouter", "nope", "openai/gpt-5.6", "openrouter@nope/openai/gpt-5.6", known, nil); st == "" || !strings.Contains(d, "not added here") {
		t.Errorf("missing connection: %q", d)
	}
}

func TestNewConnID(t *testing.T) {
	conns := []config.ProviderConn{{ID: "openrouter", Provider: "openrouter"}, {ID: "work", Provider: "openrouter"}}
	for name, want := range map[string]string{"Work": "work-2", "Anthropic!": "anthropic-2", "  ": "openrouter-2", "Kerja Ümit": "kerja-mit", "local": "openrouter-2"} {
		if got := newConnID(conns, "openrouter", name); got != want {
			t.Errorf("newConnID(%q) = %q, want %q", name, got, want)
		}
	}
	if got := newConnID(nil, "anthropic", "My Claude"); got != "anthropic" {
		t.Errorf("first Anthropic: %q", got)
	}
}

func TestProviders_ChatProviderWithModelsDev(t *testing.T) {
	a := providerApp(t)
	oai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-good" {
			w.WriteHeader(401)
			fmt.Fprint(w, `{"error":{"message":"Incorrect API key provided"}}`)
			return
		}
		fmt.Fprint(w, `{"data":[{"id":"gpt-5.6"},{"id":"gpt-image-2"},{"id":"gpt-new","context_length":64000},{"id":"text-embedding-3"}]}`)
	}))
	t.Cleanup(oai.Close)
	dev := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"openai":{"models":{
			"gpt-5.6":{"name":"GPT-5.6","tool_call":true,"reasoning":true,"attachment":true,"cost":{"input":2,"output":10,"cache_read":0.2},
				"limit":{"context":400000,"input":272000},"modalities":{"input":["text","image","pdf"],"output":["text"]}},
			"gpt-image-2":{"name":"GPT Image 2","tool_call":false,"modalities":{"input":["text"],"output":["image"]}},
			"text-embedding-3":{"name":"Embedding","tool_call":false,"modalities":{"input":["text"],"output":["text"]}}}}}`)
	}))
	t.Cleanup(dev.Close)
	t.Setenv("GOTONG_PROVIDER_URL_OPENAI", oai.URL)
	t.Setenv("GOTONG_MODELSDEV_URL", dev.URL)
	ctx := context.Background()

	if _, err := a.AddProvider(ctx, "openai", "OpenAI", "sk-bad", ""); err == nil || !strings.Contains(err.Error(), "OpenAI did not accept the key") {
		t.Errorf("refused key: %v", err)
	}
	if _, err := a.AddProvider(ctx, "openai", "OpenAI", "xai-wrong", ""); err == nil || !strings.Contains(err.Error(), "starts with sk-") {
		t.Errorf("wrong form: %v", err)
	}
	if _, err := a.AddProvider(ctx, "openai", "OpenAI Work", "sk-good", ""); err != nil {
		t.Fatal(err)
	}
	ms, err := a.Models(ctx)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]ModelOption{}
	for _, m := range ms {
		byID[m.ID] = m
	}
	if m := byID["openai@openai/gpt-5.6"]; m.Name != "GPT-5.6" || m.PromptPerM != 2 || m.ContextLength != 272000 || !m.Images || !m.PDFs || !m.Thinks || m.PriceUnknown || m.ConnName != "OpenAI Work" {
		t.Errorf("gpt-5.6 = %+v", m)
	}
	if _, ok := byID["openai@openai/gpt-image-2"]; ok {
		t.Error("a model that can't chat or use tools must be left out")
	}
	if m := byID["openai@openai/gpt-new"]; !m.PriceUnknown || m.ContextLength != 64000 {
		t.Errorf("a model models.dev doesn't know has no price, but the provider's own size: %+v", m)
	}
	// The runner reads the same sizes.
	if n := a.contextOf("openai@openai/gpt-new"); n != 64000 {
		t.Errorf("contextOf = %d", n)
	}
	if n := a.contextOf("openai@openai/unknown"); n != 0 {
		t.Errorf("unknown model: %d", n)
	}
	if p, ok := a.chatPrice("openai", "gpt-5.6"); !ok || p.Output != 10 {
		t.Errorf("price %+v %v", p, ok)
	}
	if !a.readsPDFs("openai@openai/gpt-5.6") || !a.seesImages("openai@openai/gpt-5.6") || a.seesImages("openai@openai/gpt-new") {
		t.Error("abilities come from models.dev")
	}
	// models.dev is kept in the data folder and read from there next time.
	if _, err := os.Stat(filepath.Join(a.dir, "models-dev.json")); err != nil {
		t.Errorf("not kept: %v", err)
	}
	if st, d := a.connModelProblem("openai", "openai", "gpt-gone", "openai@openai/gpt-gone", nil, nil); st == "" || !strings.Contains(d, "not in the list") {
		t.Errorf("gone model: %q", d)
	}
}

func TestCheckProviderAddress(t *testing.T) {
	other, _ := llm.ProviderByID("other")
	for raw, ok := range map[string]bool{"https://api.example.com/v1/": true, "http://127.0.0.1:8080/v1": true,
		"": false, "ftp://x": false, "https://user:pw@example.com/v1": false, "example.com": false} {
		got, err := checkProviderAddress(other, raw)
		if (err == nil) != ok {
			t.Errorf("%q: %v", raw, err)
		}
		if ok && strings.HasSuffix(got, "/") {
			t.Errorf("%q: keep no trailing slash: %q", raw, got)
		}
	}
	openai, _ := llm.ProviderByID("openai")
	if got, err := checkProviderAddress(openai, "https://evil.example/v1"); err != nil || got != "" {
		t.Errorf("only Other takes an address: %q %v", got, err)
	}
}

func TestProviders_OwnMonthlyLimit(t *testing.T) {
	a := providerApp(t)
	if _, err := a.AddProvider(context.Background(), "openrouter", "OpenRouter", "sk-or-1", ""); err != nil {
		t.Fatal(err)
	}
	if err := a.SetProviderLimit("openrouter", -1); err == nil {
		t.Error("a negative limit must be refused")
	}
	if err := a.SetProviderLimit("nope", 5); err == nil {
		t.Error("unknown provider")
	}
	if err := a.SetProviderLimit("openrouter", 5); err != nil {
		t.Fatal(err)
	}
	if conns := providerConns(a.dir); conns[0].MonthlyCapUSD != 5 {
		t.Errorf("conns = %+v", conns)
	}
	if v := a.Providers(context.Background()); v[0].MonthlyCapUSD != 5 {
		t.Errorf("view = %+v", v[0])
	}
}
