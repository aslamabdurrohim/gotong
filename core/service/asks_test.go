package service

import (
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
)

func TestMentionsYou(t *testing.T) {
	for text, want := range map[string]bool{
		"@you which port should I use?": true,
		"Done. @You please check.":      true,
		"(@you) ok":                     true,
		"@young is not you":             false,
		"mail me at a@you.com":          false,
		"you should decide":             false,
	} {
		if got := mentionsYou(text); got != want {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
}

func TestAsks(t *testing.T) {
	reply := "Which database should I use? @you please decide."
	l := &funcLLM{fn: func(req llm.Request) *llm.Result {
		if !strings.Contains(req.Messages[0].Content, "mention @you") {
			t.Error("system prompt does not explain @you")
		}
		return &llm.Result{Content: reply}
	}}
	ev := newEvents()
	svc, err := New(&agent.Runner{LLM: l}, store.NewMem(), []agent.Agent{{Handle: "dev", Model: "M"}}, "dev", ev)
	if err != nil {
		t.Fatal(err)
	}
	open := func() []Ask {
		t.Helper()
		a, err := svc.NeedsYou()
		if err != nil {
			t.Fatal(err)
		}
		return a
	}

	svc.Send(MainChannelID, "", "start")
	ends := ev.waitIdle(t)
	asks := open()
	if len(asks) != 1 || asks[0].Agent != "dev" || asks[0].ID != ends[0].Message.ID || asks[0].Text != reply {
		t.Fatalf("asks = %+v", asks)
	}
	if ev.count(EvAsks) == 0 {
		t.Error("no chat:asks event")
	}

	// A reply in another channel doesn't answer it; one in its thread does.
	reply = "ok"
	ch, _ := svc.CreateChannel("other", "")
	svc.Send(ch.ID, "", "hi")
	ev.waitIdle(t)
	if len(open()) != 1 {
		t.Fatal("answered from another channel")
	}
	svc.Send(MainChannelID, asks[0].ID, "use sqlite")
	ev.waitIdle(t)
	if n := len(open()); n != 0 {
		t.Fatalf("still %d open after the answer in its thread", n)
	}

	// Dismiss.
	reply = "@you need a key"
	svc.Send(MainChannelID, "", "again")
	ev.waitIdle(t)
	asks = open()
	if len(asks) != 1 {
		t.Fatalf("asks = %+v", asks)
	}
	if err := svc.DismissAsk(asks[0].ID); err != nil || len(open()) != 0 {
		t.Fatalf("dismiss: %v %+v", err, open())
	}
}

func TestYouIsReserved(t *testing.T) {
	svc, err := New(&agent.Runner{}, store.NewMem(), []agent.Agent{{Handle: "dev", Model: "M"}}, "dev", newEvents())
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{"you", "gotong"} {
		if _, err := svc.SaveAgent(agent.Agent{Handle: h, Model: "M"}, true); err == nil {
			t.Errorf("@%s accepted", h)
		}
	}
}
