package service

import (
	"fmt"
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
)

func TestBuildContextKeepsThreadRoot(t *testing.T) {
	root := Message{ID: "root", AuthorType: "user", Text: "Plan the Bali trip"}
	hist := []Message{root}
	for i := 0; i < MaxContextMessages+10; i++ {
		hist = append(hist, Message{ID: fmt.Sprint("r", i), ThreadRootID: "root", AuthorType: "user", Text: fmt.Sprint("reply ", i)})
	}
	msgs := BuildContext(agent.Agent{Handle: "a"}, nil, false, nil, hist)
	if !strings.Contains(msgs[1].Content, "Plan the Bali trip") {
		t.Fatalf("thread root dropped: %q", msgs[1].Content)
	}
	if !strings.Contains(msgs[2].Content, "11 earlier messages are not shown") {
		t.Fatalf("no note about skipped replies: %q", msgs[2].Content)
	}
	if last := msgs[len(msgs)-1].Content; !strings.Contains(last, fmt.Sprint("reply ", MaxContextMessages+9)) {
		t.Fatalf("newest reply missing: %q", last)
	}
	if got := len(msgs) - 1; got != MaxContextMessages+1 { // root + note + 39 replies
		t.Fatalf("%d context messages", got)
	}
	// A long channel (not a thread) keeps the newest messages, after a note
	// about the older ones.
	var ch []Message
	for i := 0; i < MaxContextMessages+5; i++ {
		ch = append(ch, Message{ID: fmt.Sprint("m", i), AuthorType: "user", Text: fmt.Sprint("m", i)})
	}
	msgs = BuildContext(agent.Agent{Handle: "a"}, nil, false, nil, ch)
	if len(msgs)-1 != MaxContextMessages+1 || !strings.Contains(msgs[1].Content, "5 earlier messages") {
		t.Fatalf("channel context = %d, first = %q", len(msgs)-1, msgs[1].Content)
	}
}
