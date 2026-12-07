package service

import (
	"testing"
)

func TestNoteHistoryAndUndo(t *testing.T) {
	svc, _ := newSvc(t)
	h := svc.Agents()[0].Handle
	a, err := svc.AddNoteBy(h, "Aslam likes short answers", "agent")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := svc.AddNote(h, "Use Go for scripts")
	if err := svc.DeleteNoteBy(h, a.ID, "agent"); err != nil {
		t.Fatal(err)
	}
	hist, err := svc.NoteHistory(h, 0)
	if err != nil || len(hist) != 3 {
		t.Fatalf("history = %+v, %v", hist, err)
	}
	// Newest first: delete(a) by agent, add(b) by you, add(a) by agent.
	if hist[0].Action != "delete" || hist[0].NoteID != a.ID || hist[0].By != "agent" ||
		hist[1].By != "you" || hist[2].Action != "add" || hist[2].Text != "Aslam likes short answers" {
		t.Fatalf("history order/content = %+v", hist)
	}

	// Undo the delete: the note is back with its ID and date.
	if _, err := svc.UndoNoteChange(h, hist[0].ID); err != nil {
		t.Fatal(err)
	}
	notes, _ := svc.Notes(h)
	back := false
	for _, n := range notes {
		if n.ID == a.ID && n.Text == a.Text && n.CreatedAt.Equal(a.CreatedAt) {
			back = true
		}
	}
	if !back {
		t.Fatalf("deleted note not restored: %+v", notes)
	}
	// Undo adding b: it is gone.
	if _, err := svc.UndoNoteChange(h, hist[1].ID); err != nil {
		t.Fatal(err)
	}
	notes, _ = svc.Notes(h)
	for _, n := range notes {
		if n.ID == b.ID {
			t.Fatal("undone note still there")
		}
	}
	// History shows the undos; originals are marked; no double undo.
	hist, _ = svc.NoteHistory(h, 0)
	if len(hist) != 5 || hist[0].By != "undo" || hist[1].By != "undo" {
		t.Fatalf("history after undo = %+v", hist)
	}
	if _, err := svc.UndoNoteChange(h, hist[2].ID); err == nil { // the delete, already undone
		t.Error("undid the same change twice")
	}
	if _, err := svc.UndoNoteChange(h, hist[0].ID); err == nil {
		t.Error("undid an undo")
	}
	if _, err := svc.UndoNoteChange(h, "nc_nope"); err == nil {
		t.Error("unknown change accepted")
	}
}
