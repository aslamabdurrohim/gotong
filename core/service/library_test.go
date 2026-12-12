package service

import (
	"strings"
	"testing"
	"time"
)

func TestListFiles(t *testing.T) {
	svc, rec := newSvc(t)
	send := func(ch string, names ...string) string {
		var ids []string
		for _, n := range names {
			f, err := svc.UploadFile(n, b64([]byte("text of "+n)))
			if err != nil {
				t.Fatal(err)
			}
			ids = append(ids, f.ID)
		}
		res, err := svc.SendFiles(ch, "", "files", ids)
		if err != nil {
			t.Fatal(err)
		}
		wait(t, rec)
		time.Sleep(2 * time.Millisecond) // a different time for each message
		return res.Message.ID
	}
	dm := "dm:writer"
	if c, err := svc.Channels(); err == nil {
		for _, ch := range c {
			if ch.Kind == "dm" && ch.DMAgent == "writer" {
				dm = ch.ID
			}
		}
	}
	first := send(MainChannelID, "Plan.md", "notes.txt")
	send(dm, "plan-v2.md")

	all, err := svc.ListFiles("", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range all.Files {
		names = append(names, f.Name)
	}
	// Newest message first; files in the order they were sent.
	if strings.Join(names, ",") != "plan-v2.md,Plan.md,notes.txt" || all.Next != 0 {
		t.Fatalf("all = %v next %d", names, all.Next)
	}
	if f := all.Files[1]; f.MessageID != first || f.ChannelID != MainChannelID || f.Author != "you" || f.Size == 0 {
		t.Errorf("file = %+v", f)
	}
	if p, _ := svc.ListFiles("PLAN", "", 0); len(p.Files) != 2 {
		t.Errorf("by name (any case): %+v", p.Files)
	}
	if p, _ := svc.ListFiles("", MainChannelID, 0); len(p.Files) != 2 {
		t.Errorf("one channel: %+v", p.Files)
	}
	if p, _ := svc.ListFiles("", "", all.Files[0].CreatedAt.UnixMilli()); len(p.Files) != 2 || p.Files[0].Name != "Plan.md" {
		t.Errorf("older than the newest: %+v", p.Files)
	}
	// A deleted message's files are gone from the library.
	if err := svc.DeleteMessage(first); err != nil {
		t.Fatal(err)
	}
	if p, _ := svc.ListFiles("", "", 0); len(p.Files) != 1 {
		t.Errorf("after delete: %+v", p.Files)
	}
}
