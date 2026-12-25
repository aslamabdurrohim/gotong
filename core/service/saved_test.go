package service

import (
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/store"
)

func TestSavedMessages(t *testing.T) {
	ev := newEvents()
	svc, err := New(&agent.Runner{LLM: echoLLM{}}, store.NewMem(), []agent.Agent{{Handle: "assistant", Model: "A"}}, "assistant", ev)
	if err != nil {
		t.Fatal(err)
	}
	ch, _ := svc.CreateChannel("notes", "")
	r1, err := svc.Send(ch.ID, "", "first idea") // no agent in #notes answers
	if err != nil {
		t.Fatal(err)
	}
	r2, _ := svc.Send(ch.ID, "", "second idea")
	if l, _ := svc.Saved(); len(l) != 0 {
		t.Fatalf("saved at start = %d", len(l))
	}
	m, err := svc.Save(r1.Message.ID, true)
	if err != nil || m.SavedAt == nil {
		t.Fatalf("save = %+v %v", m, err)
	}
	svc.Save(r2.Message.ID, true)
	svc.Save(r2.Message.ID, true) // again: no change
	l, _ := svc.Saved()
	if len(l) != 2 || l[0].ID != r2.Message.ID {
		t.Fatalf("saved = %+v", l)
	}
	if ev.count(EvMessageUpdate) != 2 {
		t.Errorf("updates = %d", ev.count(EvMessageUpdate))
	}
	if m, _ := svc.Save(r2.Message.ID, false); m.SavedAt != nil {
		t.Error("still saved")
	}
	// A deleted message leaves the list.
	if err := svc.DeleteMessage(r1.Message.ID); err != nil {
		t.Fatal(err)
	}
	if l, _ := svc.Saved(); len(l) != 0 {
		t.Errorf("saved after delete = %+v", l)
	}
	if _, err := svc.Save("msg_nope", true); err == nil {
		t.Error("saved a missing message")
	}
}
