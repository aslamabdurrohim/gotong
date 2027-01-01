package service

import (
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// An agent whose reply can reach Telegram is told about its limit; others
// are not.
func TestTelegramHint(t *testing.T) {
	l := &funcLLM{fn: func(llm.Request) *llm.Result { return &llm.Result{Content: "ok"} }}
	ev := newEvents()
	svc, err := New(&agent.Runner{LLM: l}, store.NewMem(),
		[]agent.Agent{{Handle: "phone", Model: "M"}, {Handle: "desk", Model: "M"}}, "phone", ev)
	if err != nil {
		t.Fatal(err)
	}
	prompt := func(handle string) string {
		t.Helper()
		l.mu.Lock()
		l.reqs = nil
		l.mu.Unlock()
		if _, err := svc.Send(MainChannelID, "", "@"+handle+" hi"); err != nil {
			t.Fatal(err)
		}
		ev.waitIdle(t)
		l.mu.Lock()
		defer l.mu.Unlock()
		if len(l.reqs) == 0 || len(l.reqs[0].Messages) == 0 {
			t.Fatal("no request")
		}
		return l.reqs[0].Messages[0].Content
	}
	if strings.Contains(prompt("phone"), "4,096") {
		t.Error("hint without a Telegram check")
	}
	var asked []string
	svc.SetTelegramCheck(func(handle, channelID string) bool {
		asked = append(asked, handle+" "+channelID)
		return handle == "phone"
	})
	if p := prompt("phone"); !strings.Contains(p, "4,096 characters") || !strings.Contains(p, "first lines") {
		t.Errorf("phone's prompt has no Telegram hint:\n%s", p)
	}
	if strings.Contains(prompt("desk"), "4,096") {
		t.Error("desk has no bot but got the hint")
	}
	if len(asked) == 0 || asked[0] != "phone "+MainChannelID {
		t.Errorf("asked = %v", asked)
	}
}
