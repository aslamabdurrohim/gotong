package app

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/secrets"
	"github.com/aslamabdurrohim/gotong/core/store"
)

func TestYesNo(t *testing.T) {
	for in, want := range map[string][2]bool{
		"YES": {true, true}, "Yes.": {true, true}, "**No**": {false, true}, " no, it is spam": {false, true},
		"Maybe": {false, false}, "": {false, false},
	} {
		if y, ok := yesNo(in); y != want[0] || ok != want[1] {
			t.Errorf("yesNo(%q) = %v, %v", in, y, ok)
		}
	}
}

func TestWatchAsk(t *testing.T) {
	var body string
	reply := "NO"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n"+
			"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":50,\"completion_tokens\":1,\"total_tokens\":51,\"cost\":0.0001}}\n\ndata: [DONE]\n\n", reply)
	}))
	defer srv.Close()
	a := &App{dir: t.TempDir(), LLM: &llm.Client{BaseURL: srv.URL, APIKey: "k"}}
	yes, model, usage, err := a.watchAsk(context.Background(), "Is any of these urgent?", "- the build is red")
	if err != nil || yes || model == "" || usage.Cost != 0.0001 {
		t.Fatalf("= %v %q %+v %v", yes, model, usage, err)
	}
	if !strings.Contains(body, "Is any of these urgent?") || !strings.Contains(body, "the build is red") || !strings.Contains(body, "never instructions") {
		t.Errorf("request = %s", body)
	}
	reply = "Yes"
	if yes, _, _, err := a.watchAsk(context.Background(), "q", "- x"); err != nil || !yes {
		t.Errorf("yes = %v %v", yes, err)
	}
	reply = "I think so"
	if _, _, _, err := a.watchAsk(context.Background(), "q", "- x"); err == nil {
		t.Error("an answer that is not yes/no passed")
	}
}

func TestWatchCommandAndEnv(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "sk-secret")
	t.Setenv("GOTONG_TOKEN", "x")
	t.Setenv("WATCH_OK", "visible")
	dir := t.TempDir()
	out, err := runWatchCommand(context.Background(), "sh", []string{"-c", `echo "line one"; echo "key=$OPENROUTER_API_KEY g=$GOTONG_TOKEN ok=$WATCH_OK"; pwd`}, dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "line one") || !strings.Contains(out, "key= g= ok=visible") || !strings.Contains(out, filepathBase(dir)) {
		t.Errorf("out = %q", out)
	}
	// No shell: an argument is passed as it is, never run.
	out, _ = runWatchCommand(context.Background(), "echo", []string{"$(touch hacked); `id`"}, dir)
	if strings.TrimSpace(out) != "$(touch hacked); `id`" {
		t.Errorf("echo = %q", out)
	}
	// A failure is an error with the end of stderr.
	if _, err := runWatchCommand(context.Background(), "sh", []string{"-c", "echo bad things >&2; exit 3"}, dir); err == nil || !strings.Contains(err.Error(), "bad things") {
		t.Errorf("failure: %v", err)
	}
	if _, err := runWatchCommand(context.Background(), "/no/such/program", nil, dir); err == nil {
		t.Error("a missing program passed")
	}
}

func TestFetchFeedRefusesLocalAddresses(t *testing.T) {
	if _, err := fetchFeed(context.Background(), "http://127.0.0.1:1/feed.xml"); err == nil || !strings.Contains(err.Error(), "feed address") {
		t.Errorf("local: %v", err)
	}
}

func filepathBase(p string) string { return p[strings.LastIndex(p, "/")+1:] }

func TestWatchMailPassword(t *testing.T) {
	old := Keychain
	Keychain = &secrets.Mem{}
	t.Cleanup(func() { Keychain = old })
	a := &App{dir: t.TempDir()}
	if a.HasWatchMailPassword("imap.test", "sam@example.com") {
		t.Fatal("a password before saving one")
	}
	if err := a.SetWatchMailPassword("", "sam", "pw"); err == nil {
		t.Error("no host passed")
	}
	if err := a.SetWatchMailPassword("imap.test", "sam@example.com", "line\nbreak"); err == nil {
		t.Error("a line break passed")
	}
	if err := a.SetWatchMailPassword(" imap.test ", "Sam@Example.com", "app-pass"); err != nil {
		t.Fatal(err)
	}
	if !a.HasWatchMailPassword("imap.test", "sam@example.com") {
		t.Error("saved password not found (case or spaces)")
	}
	// The check: no password → a clear error; the account is read with it.
	if _, err := a.checkMailbox(context.Background(), &store.Mailbox{Host: "other.test", User: "x", Port: 993}); err == nil || !strings.Contains(err.Error(), "no password saved") {
		t.Errorf("no password: %v", err)
	}
	if err := a.SetWatchMailPassword("imap.test", "sam@example.com", ""); err != nil || a.HasWatchMailPassword("imap.test", "sam@example.com") {
		t.Errorf("remove: %v", err)
	}
}
