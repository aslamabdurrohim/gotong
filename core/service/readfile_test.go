package service

import (
	"context"
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
)

func TestReadFile(t *testing.T) {
	svc, _ := newSvc(t)
	txt, _ := svc.UploadFile("notes.md", b64([]byte("the secret word is mango")))
	if _, err := svc.SendFiles(MainChannelID, "", "here", []string{txt.ID}); err != nil {
		t.Fatal(err)
	}
	other, _ := svc.CreateChannel("other", "")
	hidden, _ := svc.UploadFile("hidden.md", b64([]byte("not for main")))
	if _, err := svc.SendFiles(other.ID, "", "there", []string{hidden.ID}); err != nil {
		t.Fatal(err)
	}

	// Outside a reply it does nothing.
	if _, err := svc.ReadFile(context.Background(), txt.ID); err == nil {
		t.Error("read_file worked outside a reply")
	}

	ctx, turn := agent.WithTurn(withConversation(context.Background(), Channel{ID: MainChannelID}, "", "openai/gpt-4o-mini"))
	out, err := svc.ReadFile(ctx, txt.ID)
	if err != nil || !strings.Contains(out, "notes.md") {
		t.Fatalf("read = %q, %v", out, err)
	}
	att := turn.TakeAttachedForTest()
	if len(att) != 1 || len(att[0].Parts) != 1 || !strings.Contains(att[0].Parts[0].Text, "mango") {
		t.Fatalf("attached = %+v", att)
	}

	// A file from another channel, or one that doesn't exist, is refused.
	for _, id := range []string{hidden.ID, "file_missing", ""} {
		if _, err := svc.ReadFile(ctx, id); err == nil {
			t.Errorf("%q: opened", id)
		}
	}
	if len(turn.TakeAttachedForTest()) != 0 {
		t.Error("a refused file was attached")
	}

	// At most MaxFileReads per reply (the refused ones above count too).
	ctx, _ = agent.WithTurn(withConversation(context.Background(), Channel{ID: MainChannelID}, "", "openai/gpt-4o-mini"))
	for i := 0; i < MaxFileReads; i++ {
		if _, err := svc.ReadFile(ctx, txt.ID); err != nil {
			t.Fatalf("read %d: %v", i+1, err)
		}
	}
	if _, err := svc.ReadFile(ctx, txt.ID); err == nil || !strings.Contains(err.Error(), "already opened") {
		t.Errorf("read %d: %v", MaxFileReads+1, err)
	}
}

func TestFilesNoteHasIDs(t *testing.T) {
	svc, _ := newSvc(t)
	txt, _ := svc.UploadFile("notes.md", b64([]byte("x")))
	res, _ := svc.SendFiles(MainChannelID, "", "", []string{txt.ID})
	if note := filesNote(res.Message.Files); !strings.Contains(note, "id "+txt.ID) {
		t.Errorf("note = %q", note)
	}
}
