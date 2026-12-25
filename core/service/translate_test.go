package service

import (
	"context"
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
)

func TestTranslate(t *testing.T) {
	svc, err := New(&agent.Runner{LLM: echoLLM{}}, store.NewMem(), []agent.Agent{{Handle: "a", Model: "m"}}, "a", newEvents())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	ch, _ := svc.CreateChannel("notes", "")
	r, _ := svc.Send(ch.ID, "", "Selamat pagi, apa kabar?")
	calls := 0
	var sys string
	svc.SetHelper(func(_ context.Context, system, user string) (string, string, llm.Usage, error) {
		calls++
		sys = system
		return "Good morning, how are you?", "cheap/m", llm.Usage{}, nil
	})
	if _, err := svc.Translate(ctx, r.Message.ID, "fr"); err == nil {
		t.Error("French passed")
	}
	got, err := svc.Translate(ctx, r.Message.ID, "en")
	if err != nil || got != "Good morning, how are you?" {
		t.Fatalf("translate = %q %v", got, err)
	}
	if !strings.Contains(sys, "into English") {
		t.Errorf("prompt = %q", sys)
	}
	svc.Translate(ctx, r.Message.ID, "en") // kept: no second call
	if calls != 1 {
		t.Errorf("calls = %d", calls)
	}
	// An edit makes a new translation.
	if _, err := svc.EditMessage(r.Message.ID, "Selamat siang"); err != nil {
		t.Fatal(err)
	}
	svc.Translate(ctx, r.Message.ID, "en")
	if calls != 2 {
		t.Errorf("after edit: calls = %d", calls)
	}
}
