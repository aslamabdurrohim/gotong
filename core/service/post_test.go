package service

import (
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/store"
)

func TestPostAs(t *testing.T) {
	ev := newEvents()
	svc, err := New(&agent.Runner{}, store.NewMem(), []agent.Agent{{Handle: "a", Model: "m"}, {Handle: "b", Model: "m"}}, "a", ev)
	if err != nil {
		t.Fatal(err)
	}
	m, err := svc.PostAs("a", MainChannelID, "", "Hello @b, look")
	if err != nil || m.AuthorType != "agent" || m.Author != "a" {
		t.Fatalf("post = %+v, %v", m, err)
	}
	if ev.sent(EvRunStart) {
		t.Error("an @mention in a post started an agent")
	}
	// A thread reply goes to the thread's root.
	r, err := svc.PostAs("a", MainChannelID, m.ID, "more")
	if err != nil || r.ThreadRootID != m.ID {
		t.Fatalf("thread post = %+v, %v", r, err)
	}
	r2, _ := svc.PostAs("a", MainChannelID, r.ID, "even more")
	if r2.ThreadRootID != m.ID {
		t.Errorf("reply to a reply: root %q", r2.ThreadRootID)
	}
	for _, c := range []struct{ handle, ch, thread, text, want string }{
		{"a", MainChannelID, "", " ", "empty"},
		{"a", MainChannelID, "", strings.Repeat("x", MaxPostLength+1), "too long"},
		{"a", dmID("b"), "", "hi", "private chat with @b"},
		{"a", MainChannelID, "msg_none", "hi", "no message"},
		{"a", "ch_none", "", "hi", "ch_none"},
	} {
		if _, err := svc.PostAs(c.handle, c.ch, c.thread, c.text); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v", c, err)
		}
	}
	// Its own DM (with the user) is fine.
	if _, err := svc.PostAs("b", dmID("b"), "", "a note for you"); err != nil {
		t.Errorf("own DM: %v", err)
	}
}
