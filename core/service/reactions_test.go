package service

import (
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/store"
)

func TestReactAndPin(t *testing.T) {
	svc, rec := newSvc(t)
	res, err := svc.Send(MainChannelID, "", "@writer write the plan")
	if err != nil {
		t.Fatal(err)
	}
	wait(t, rec)
	h, _ := svc.History(MainChannelID)
	reply := h[len(h)-1]
	if reply.AuthorType != "agent" {
		t.Fatalf("last = %+v", reply)
	}

	// Reactions toggle; only the fixed set.
	m, err := svc.React(reply.ID, "👍")
	if err != nil || strings.Join(m.Reactions, "") != "👍" || !rec.has(EvMessageUpdate) {
		t.Fatalf("react = %+v, %v", m.Reactions, err)
	}
	svc.React(reply.ID, "🎉")
	m, _ = svc.React(reply.ID, "👍")
	if strings.Join(m.Reactions, "") != "🎉" {
		t.Errorf("after toggling 👍 off: %v", m.Reactions)
	}
	if _, err := svc.React(reply.ID, "<b>"); err == nil {
		t.Error("any text was accepted as a reaction")
	}

	// Pins: listed oldest first; pinning twice is fine.
	if _, err := svc.Pin(res.Message.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Pin(reply.ID, true); err != nil {
		t.Fatal(err)
	}
	svc.Pin(reply.ID, true)
	pins, _ := svc.Pinned(MainChannelID)
	if len(pins) != 2 || pins[0].ID != res.Message.ID {
		t.Fatalf("pins = %+v", pins)
	}

	// The agent sees the pins and your reaction on its own reply.
	svc.React(reply.ID, "👍")
	a, _ := svc.Agent("writer")
	h, _ = svc.History(MainChannelID)
	msgs := buildContext(a, nil, false, nil, h, store.Summary{}, nil, pins)
	if !strings.Contains(msgs[0].Content, "Pinned in this channel") || !strings.Contains(msgs[0].Content, "write the plan") {
		t.Errorf("instructions: %q", msgs[0].Content)
	}
	last := msgs[len(msgs)-1].Content
	if !strings.Contains(last, "reacted to your message above with 🎉 👍") {
		t.Errorf("last context message: %q", last)
	}

	// Unpin; deleting a message removes its pin and reactions.
	svc.Pin(reply.ID, false)
	if p, _ := svc.Pinned(MainChannelID); len(p) != 1 {
		t.Errorf("after unpin: %d", len(p))
	}
	if err := svc.DeleteMessage(res.Message.ID); err != nil {
		t.Fatal(err)
	}
	if p, _ := svc.Pinned(MainChannelID); len(p) != 0 {
		t.Errorf("a deleted message is still pinned")
	}
	if _, err := svc.React(res.Message.ID, "👍"); err == nil {
		t.Error("reacted to a deleted message")
	}
}
