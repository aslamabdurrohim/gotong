package service

import (
	"strings"
	"testing"
)

func TestArchiveChannel(t *testing.T) {
	svc, rec := newSvc(t)
	ch, err := svc.CreateChannel("work", "writer")
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.Send(ch.ID, "", "draft the plan")
	if err != nil {
		t.Fatal(err)
	}
	wait(t, rec)

	a, err := svc.ArchiveChannel(ch.ID)
	if err != nil || !a.Archived || !rec.has(EvChannelUpdate) {
		t.Fatalf("archive = %+v, %v", a, err)
	}
	if _, err := svc.Send(ch.ID, "", "more"); err == nil || !strings.Contains(err.Error(), "archived") {
		t.Errorf("sent into an archived channel: %v", err)
	}
	if _, err := svc.EditMessage(res.Message.ID, "changed"); err == nil {
		t.Error("edited a message in an archived channel")
	}
	if h, _ := svc.History(ch.ID); len(h) != 2 {
		t.Errorf("history after archive = %d messages, want 2", len(h))
	}
	if _, err := svc.CreateChannel("work", ""); err == nil || !strings.Contains(err.Error(), "archived") {
		t.Errorf("same name: %v", err)
	}
	if _, err := svc.SaveRoutine(Routine{Name: "r", Agent: "writer", Prompt: "p", Schedule: "daily 08:00", ChannelID: ch.ID}); err == nil {
		t.Error("routine saved into an archived channel")
	}

	u, err := svc.UnarchiveChannel(ch.ID)
	if err != nil || u.Archived {
		t.Fatalf("unarchive = %+v, %v", u, err)
	}
	if _, err := svc.Send(ch.ID, "", "back"); err != nil {
		t.Errorf("send after unarchive: %v", err)
	}
	wait(t, rec)

	for _, id := range []string{MainChannelID, dmID("assistant")} {
		if _, err := svc.ArchiveChannel(id); err == nil {
			t.Errorf("%s archived", id)
		}
	}
}

func TestChannelWithRoutineStays(t *testing.T) {
	svc, _ := newSvc(t)
	ch, _ := svc.CreateChannel("reports", "")
	if _, err := svc.SaveRoutine(Routine{Name: "Daily report", Agent: "writer", Prompt: "p", Schedule: "daily 08:00", ChannelID: ch.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ArchiveChannel(ch.ID); err == nil || !strings.Contains(err.Error(), "Daily report") {
		t.Errorf("archive: %v", err)
	}
	if err := svc.DeleteChannel(ch.ID); err == nil || !strings.Contains(err.Error(), "Daily report") {
		t.Errorf("delete: %v", err)
	}
}

func TestDeleteChannel(t *testing.T) {
	svc, rec := newSvc(t)
	ch, _ := svc.CreateChannel("secret", "writer")
	img, _ := svc.UploadFile("photo.png", b64(pngData))
	res, err := svc.SendFiles(ch.ID, "", "plan", []string{img.ID})
	if err != nil {
		t.Fatal(err)
	}
	wait(t, rec)
	if _, err := svc.Send(ch.ID, res.Message.ID, "a reply"); err != nil {
		t.Fatal(err)
	}
	wait(t, rec)
	// Another channel is untouched.
	if _, err := svc.Send(MainChannelID, "", "keep me"); err != nil {
		t.Fatal(err)
	}
	wait(t, rec)

	if err := svc.DeleteChannel(ch.ID); err != nil {
		t.Fatal(err)
	}
	if !rec.has(EvChannelDelete) {
		t.Error("no delete event")
	}
	chs, _ := svc.Channels()
	for _, c := range chs {
		if c.ID == ch.ID {
			t.Error("channel still listed")
		}
	}
	if _, err := svc.GetFile(img.ID); err == nil {
		t.Error("file of a deleted channel is still there")
	}
	if th, _ := svc.Thread(res.Message.ID); len(th) > 0 {
		t.Error("thread of a deleted channel is still there")
	}
	if found, _ := svc.Search("plan"); len(found) != 0 {
		t.Errorf("search still finds %d messages", len(found))
	}
	if h, _ := svc.History(MainChannelID); len(h) != 2 {
		t.Errorf("#main has %d messages, want 2", len(h))
	}
	if err := svc.DeleteChannel(MainChannelID); err == nil {
		t.Error("#main deleted")
	}
	if err := svc.DeleteChannel(ch.ID); err == nil {
		t.Error("deleted twice")
	}
}
