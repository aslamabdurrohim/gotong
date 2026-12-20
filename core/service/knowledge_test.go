package service

import (
	"strings"
	"testing"
	"time"
)

func TestKnowledge(t *testing.T) {
	now := time.Now()
	svc, ev, l := newClockSvc(t, &now)
	if _, err := svc.AddDocument("writer", "empty.md", "  "); err == nil {
		t.Error("empty file should fail")
	}
	if _, err := svc.AddDocument("writer", "bad.bin", string([]byte{0xff, 0xfe})); err == nil {
		t.Error("binary file should fail")
	}
	d, err := svc.AddDocument("writer", "menu.md", "Coffee: 25000 rupiah\n\nTea: 15000 rupiah")
	if err != nil || d.Chunks != 1 {
		t.Fatalf("doc = %+v, %v", d, err)
	}
	hits, _ := svc.SearchDocuments("writer", "tea")
	if len(hits) != 1 || hits[0].Name != "menu.md" {
		t.Errorf("hits = %+v", hits)
	}
	if hits, _ := svc.SearchDocuments("writer", "what is the price of tea?"); len(hits) != 1 {
		t.Errorf("sentence query: hits = %+v", hits)
	}
	if hits, _ := svc.SearchDocuments("assistant", "tea"); len(hits) != 0 {
		t.Errorf("another agent's files were searched: %+v", hits)
	}
	svc.Send(MainChannelID, "", "@writer price of tea?")
	ev.waitIdle(t)
	if sys := l.reqs[len(l.reqs)-1].Messages[0].Content; !strings.Contains(sys, "knowledge files: menu.md") {
		t.Errorf("no knowledge hint: %q", sys)
	}
}

func TestChunkText(t *testing.T) {
	long := strings.Repeat("word ", 700) // 3500 chars, one paragraph
	chunks := ChunkText("intro\n\n"+long+"\n\noutro", 1200)
	if len(chunks) < 3 {
		t.Fatalf("chunks = %d", len(chunks))
	}
	total := 0
	for _, c := range chunks {
		if len(c) > 1200 {
			t.Errorf("chunk too long: %d", len(c))
		}
		total += strings.Count(c, "word")
	}
	if total != 700 {
		t.Errorf("lost words: %d", total)
	}
	if got := ChunkText("a\n\nb", 1200); len(got) != 1 || got[0] != "a\n\nb" {
		t.Errorf("small text = %q", got)
	}
}
