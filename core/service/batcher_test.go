package service

import (
	"sync"
	"testing"
	"time"
)

// The tool call being written is sent once per flush with its latest size,
// and not again while the size stays the same.
func TestBatcher_ToolProgress(t *testing.T) {
	var mu sync.Mutex
	var got []RunDelta
	b := newBatcher(time.Hour, func(text, reasoning, tool string, n int) {
		mu.Lock()
		got = append(got, RunDelta{Text: text, Reasoning: reasoning, Writing: tool, WritingBytes: n})
		mu.Unlock()
	})
	b.add("", "thinking ")
	b.writing("gh__write", 10)
	b.writing("gh__write", 250)
	b.flush()
	b.flush() // nothing new
	b.add("done", "")
	b.stop()
	if len(got) != 2 || got[0].Reasoning != "thinking " || got[0].Writing != "gh__write" || got[0].WritingBytes != 250 ||
		got[1].Text != "done" || got[1].Writing != "" {
		t.Errorf("deltas = %+v", got)
	}
}
