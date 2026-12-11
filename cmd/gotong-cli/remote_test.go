package main

import (
	"bytes"
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/api"
	"github.com/aslamabdurrohim/gotong/core/backend"
	"github.com/aslamabdurrohim/gotong/core/hub"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
)

type echoLLM struct{}

func (echoLLM) StreamChat(_ context.Context, req llm.Request, onDelta func(llm.Delta)) (*llm.Result, error) {
	// No "@" in answers: an echoed @mention would start the agent again.
	text := req.Model + " saw: " + strings.ReplaceAll(req.Messages[len(req.Messages)-1].Content, "@", "")
	if onDelta != nil {
		onDelta(llm.Delta{Content: text})
	}
	return &llm.Result{Content: text}, nil
}

// target is the part of the backend the CLI uses.
type target struct{ s *service.Service }

func (t *target) Svc() (*service.Service, error) { return t.s, nil }
func (t *target) Status() backend.Status {
	chs, _ := t.s.Channels()
	return backend.Status{Ready: true, Agents: t.s.Agents(), Channels: chs}
}
func (t *target) Send(ch, thread, text string) (service.SendResult, error) {
	return t.s.Send(ch, thread, text)
}
func (t *target) History(ch string) ([]service.Message, error) { return t.s.History(ch) }

func TestPairSendAndList(t *testing.T) {
	h := &hub.Hub{}
	svc, err := service.New(&agent.Runner{LLM: echoLLM{}}, store.NewMem(), []agent.Agent{
		{Handle: "assistant", Model: "A"}, {Handle: "writer", Name: "Writer", Model: "W"},
	}, "assistant", h)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.WaitBackground()
	tokens := &api.Tokens{Path: filepath.Join(t.TempDir(), "devices.json")}
	pairing := &api.Pairing{Tokens: tokens}
	srv := &api.Server{Target: &target{svc}, Hub: h, Tokens: tokens, Pairing: pairing, Version: "test", Ping: 50 * time.Millisecond}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	t.Setenv("GOTONG_SERVER", "")
	t.Setenv("GOTONG_TOKEN", "")
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "gotong", "cli.json")

	if _, err := client(path); err == nil || !strings.Contains(err.Error(), "pair") {
		t.Errorf("not paired: %v", err)
	}
	if err := pair(ctx, path, ts.URL, "WRONG-CODE", "term"); err == nil {
		t.Error("wrong code accepted")
	}
	code, err := pairing.New("")
	if err != nil {
		t.Fatal(err)
	}
	if err := pair(ctx, path, ts.URL+"/", code.Code, "term"); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("config file: %v %v", fi, err)
	}
	c, err := client(path)
	if err != nil || c.URL != ts.URL || c.Token == "" {
		t.Fatalf("client: %+v %v", c, err)
	}

	st, err := status(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	printChannels(&b, st.Channels)
	printAgents(&b, st)
	for _, want := range []string{"#main (answered by @assistant)", "@writer (direct messages)", "@writer Writer · W"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("lists miss %q:\n%s", want, b.String())
		}
	}
	if _, err := resolve(st.Channels, "@nobody"); err == nil {
		t.Error("unknown DM resolved")
	}

	// send: a mention hands over to a second agent; both answers come back.
	replies, err := sendAndWait(ctx, c, "#main", "", "hi @assistant and @writer", 20*time.Second)
	if err != nil || len(replies) != 2 || replies[0].Author != "assistant" || replies[1].Author != "writer" {
		t.Fatalf("replies = %+v, %v", replies, err)
	}
	replies, err = sendAndWait(ctx, c, "@writer", "", "a DM", 20*time.Second)
	if err != nil || len(replies) != 1 || !strings.HasPrefix(replies[0].Text, "W saw") {
		t.Fatalf("dm replies = %+v, %v", replies, err)
	}

	b.Reset()
	if err := printHistory(ctx, c, &b, "main", 2); err != nil || !strings.Contains(b.String(), "@writer>") {
		t.Errorf("history: %v\n%s", err, b.String())
	}
}

func TestCleanServer(t *testing.T) {
	for in, want := range map[string]string{
		"mac.tail1234.ts.net":         "https://mac.tail1234.ts.net",
		"100.64.0.5:8787":             "http://100.64.0.5:8787",
		"http://127.0.0.1:8787/":      "http://127.0.0.1:8787",
		" https://mac.tail.ts.net/x/": "https://mac.tail.ts.net/x",
	} {
		if got, err := cleanServer(in); err != nil || got != want {
			t.Errorf("%q = %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "ftp://x", "http://user:pw@host", "http://"} {
		if _, err := cleanServer(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
