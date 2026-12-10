package service

import (
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/store"
)

func TestEditMessage(t *testing.T) {
	svc, rec := newSvc(t)
	res, err := svc.Send(MainChannelID, "", "hello wrold")
	if err != nil {
		t.Fatal(err)
	}
	reply := wait(t, rec).Message // the default agent answered
	m, err := svc.EditMessage(res.Message.ID, "  hello world ")
	if err != nil || m.Text != "hello world" || m.EditedAt == nil {
		t.Fatalf("edit = %+v, %v", m, err)
	}
	h, _ := svc.History(MainChannelID)
	if h[0].Text != "hello world" || h[0].EditedAt == nil {
		t.Errorf("history = %+v", h[0])
	}
	if !rec.has(EvMessageUpdate) {
		t.Error("no update event")
	}
	if _, err := svc.EditMessage(res.Message.ID, "   "); err == nil {
		t.Error("empty text accepted")
	}
	if _, err := svc.EditMessage(reply.ID, "changed"); err == nil || !strings.Contains(err.Error(), "your own") {
		t.Errorf("an agent's reply was edited: %v", err)
	}
	if _, err := svc.EditMessage("msg_missing", "x"); err == nil {
		t.Error("missing message edited")
	}
	// Agents read the new text.
	msgs := BuildContext(agent.Agent{Handle: "writer"}, nil, false, nil, h)
	if !strings.Contains(msgs[1].Content, "hello world") || strings.Contains(msgs[1].Content, "wrold") {
		t.Errorf("context = %q", msgs[1].Content)
	}
}

func TestDeleteMessage(t *testing.T) {
	svc, rec := newSvc(t)
	img, _ := svc.UploadFile("photo.png", b64(pngData))
	res, err := svc.SendFiles(MainChannelID, "", "secret plan", []string{img.ID})
	if err != nil {
		t.Fatal(err)
	}
	wait(t, rec)
	if err := svc.DeleteMessage(res.Message.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetFile(img.ID); err == nil {
		t.Error("the file of a deleted message is still there")
	}
	h, _ := svc.History(MainChannelID)
	if h[0].Status != store.StatusDeleted || h[0].Text != "" || len(h[0].Files) != 0 {
		t.Errorf("deleted message = %+v", h[0])
	}
	if err := svc.DeleteMessage(res.Message.ID); err == nil {
		t.Error("deleted twice")
	}
	if _, err := svc.EditMessage(res.Message.ID, "x"); err == nil {
		t.Error("a deleted message was edited")
	}
	// Agents don't see it; a deleted thread root is shown as deleted.
	msgs := BuildContext(agent.Agent{Handle: "writer"}, nil, false, nil, h)
	for _, m := range msgs {
		if strings.Contains(m.Content, "secret plan") || strings.Contains(m.Content, "photo.png") {
			t.Errorf("deleted text reached the agent: %q", m.Content)
		}
	}
	root := h[0]
	thread := []Message{root, {ID: "r1", ThreadRootID: root.ID, AuthorType: "user", Author: "you", Text: "a reply"}}
	msgs = BuildContext(agent.Agent{Handle: "writer"}, nil, false, nil, thread)
	if !strings.Contains(msgs[1].Content, "(this message was deleted)") {
		t.Errorf("thread root = %q", msgs[1].Content)
	}
}
