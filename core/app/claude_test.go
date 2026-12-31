package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/secrets"
)

func fakeAnthropic(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "sk-ant-good" {
			w.WriteHeader(401)
			fmt.Fprint(w, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`)
			return
		}
		fmt.Fprint(w, `{"data":[{"id":"claude-sonnet-5-6","display_name":"Claude Sonnet 5.6"},{"id":"claude-unknown-1","display_name":"?"}]}`)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("GOTONG_ANTHROPIC_URL", srv.URL)
	old := Keychain
	Keychain = &secrets.Mem{} // never the real keychain
	t.Cleanup(func() { Keychain = old })
	return srv
}

func TestAnthropicKey_SaveListRemove(t *testing.T) {
	srv := fakeAnthropic(t)
	a := &App{dir: t.TempDir(), LLM: &llm.Client{AnthropicURL: srv.URL}}
	ctx := context.Background()

	if st := a.ClaudeStatus(ctx); st.HasKey {
		t.Fatalf("no key yet: %+v", st)
	}
	if _, err := a.SetAnthropicKey(ctx, "sk-or-v1-x"); err == nil || !strings.Contains(err.Error(), "sk-ant-") {
		t.Errorf("an OpenRouter key: err = %v", err)
	}
	if _, err := a.SetAnthropicKey(ctx, "sk-ant-bad"); err == nil || !strings.Contains(err.Error(), "did not accept") {
		t.Errorf("a refused key: err = %v", err)
	}
	if HasAnthropicKey() {
		t.Fatal("a refused key was saved")
	}

	st, err := a.SetAnthropicKey(ctx, " sk-ant-good ")
	if err != nil || !st.HasKey || st.Models != 1 || st.Error != "" {
		t.Fatalf("save: %+v, %v", st, err)
	}
	if k, _ := Keychain.Get(config.AnthropicKeySecret); k != "sk-ant-good" {
		t.Errorf("saved %q", k)
	}
	ms, err := a.claudeOptions(ctx)
	if err != nil || len(ms) != 1 || ms[0].ID != "claude/claude-sonnet-5-6" || ms[0].Name != "Claude Sonnet 5.6" ||
		ms[0].PromptPerM != 2 || ms[0].CompletionPerM != 10 || !ms[0].PDFs || !ms[0].Images {
		t.Errorf("options = %+v, %v", ms, err)
	}
	if !a.readsPDFs("claude/claude-sonnet-5-6") || !a.seesImages("claude/claude-sonnet-5-6") {
		t.Error("Claude models read PDFs and see images")
	}
	if !Keys(t.TempDir()).Claude {
		t.Error("KeyStatus.Claude should be true")
	}

	st, err = a.SetAnthropicKey(ctx, "")
	if err != nil || st.HasKey || HasAnthropicKey() || a.LLM.HasAnthropicKey() {
		t.Fatalf("remove: %+v, %v", st, err)
	}
	if ms, _ := a.claudeOptions(ctx); len(ms) != 0 {
		t.Errorf("after remove: %+v", ms)
	}
	if _, err := a.SetAnthropicKey(ctx, ""); err != nil {
		t.Errorf("removing twice: %v", err)
	}
}

func TestClaudeModelProblem(t *testing.T) {
	srv := fakeAnthropic(t)
	a := &App{dir: t.TempDir(), LLM: &llm.Client{AnthropicURL: srv.URL}}
	if st, _ := a.claudeModelProblem("claude/claude-sonnet-5-6"); st == "" {
		t.Error("no key: want a problem")
	}
	if _, err := a.SetAnthropicKey(context.Background(), "sk-ant-good"); err != nil {
		t.Fatal(err)
	}
	if st, d := a.claudeModelProblem("claude/claude-sonnet-5-6"); st != "" {
		t.Errorf("listed model: %s %s", st, d)
	}
	if st, d := a.claudeModelProblem("claude/claude-gone-1"); st == "" || !strings.Contains(d, "not in the list") {
		t.Errorf("unlisted model: %q %q", st, d)
	}
}
