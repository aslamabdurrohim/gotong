package service

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
)

// echoLLM replies "<model> saw N messages" and streams it in two pieces.
type echoLLM struct{}

func (echoLLM) StreamChat(_ context.Context, req llm.Request, onDelta func(llm.Delta)) (*llm.Result, error) {
	text := req.Model + " saw " + string(rune('0'+len(req.Messages)))
	if onDelta != nil {
		onDelta(llm.Delta{Content: text[:2]})
		onDelta(llm.Delta{Content: text[2:]})
	}
	return &llm.Result{Content: text}, nil
}

type recorder struct {
	mu     sync.Mutex
	events []string
	ends   chan RunEnd
}

func (r *recorder) Emit(ev string, data any) {
	r.mu.Lock()
	r.events = append(r.events, ev)
	r.mu.Unlock()
	if e, ok := data.(RunEnd); ok {
		r.ends <- e
	}
}

func TestSend_MentionsRunInOrder(t *testing.T) {
	rec := &recorder{ends: make(chan RunEnd, 4)}
	svc, err := New(&agent.Runner{LLM: echoLLM{}}, []agent.Agent{
		{Handle: "assistant", Model: "A"},
		{Handle: "@Writer", Model: "W"},
	}, "assistant", rec)
	if err != nil {
		t.Fatal(err)
	}

	res, err := svc.Send("c1", "hey @writer and @assistant, also email@writer.com")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res.Agents, ",") != "writer,assistant" {
		t.Fatalf("agents = %v", res.Agents)
	}
	first, second := wait(t, rec), wait(t, rec)
	// writer sees system + user = 2; assistant then sees system + user + writer reply = 3.
	if first.Message.Author != "writer" || first.Message.Text != "W saw 2" {
		t.Errorf("first = %+v", first.Message)
	}
	if second.Message.Author != "assistant" || second.Message.Text != "A saw 3" {
		t.Errorf("second = %+v", second.Message)
	}
	if n := len(svc.History("c1")); n != 3 {
		t.Errorf("history length = %d", n)
	}
}

func TestSend_DefaultAgent(t *testing.T) {
	rec := &recorder{ends: make(chan RunEnd, 1)}
	svc, _ := New(&agent.Runner{LLM: echoLLM{}}, []agent.Agent{{Handle: "a", Model: "A"}, {Handle: "b", Model: "B"}}, "b", rec)
	res, _ := svc.Send("", "no mention")
	if len(res.Agents) != 1 || res.Agents[0] != "b" {
		t.Fatalf("agents = %v", res.Agents)
	}
	if e := wait(t, rec); e.Status != "done" {
		t.Errorf("status = %s", e.Status)
	}
}

func TestBuildContext_Roles(t *testing.T) {
	a := agent.Agent{Handle: "writer", SystemPrompt: "Write well."}
	msgs := BuildContext(a, []string{"assistant"}, []Message{
		{AuthorType: "user", Author: "you", Text: "hi"},
		{AuthorType: "agent", Author: "assistant", Text: "facts"},
		{AuthorType: "agent", Author: "writer", Text: "my draft"},
	})
	if len(msgs) != 4 || msgs[0].Role != llm.RoleSystem || !strings.Contains(msgs[0].Content, "@assistant") {
		t.Fatalf("msgs = %+v", msgs)
	}
	if msgs[1].Content != "[@user]: hi" || msgs[2].Content != "[@assistant]: facts" || msgs[2].Role != llm.RoleUser {
		t.Errorf("others = %+v %+v", msgs[1], msgs[2])
	}
	if msgs[3].Role != llm.RoleAssistant || msgs[3].Content != "my draft" {
		t.Errorf("own = %+v", msgs[3])
	}
}

func wait(t *testing.T, r *recorder) RunEnd {
	t.Helper()
	select {
	case e := <-r.ends:
		return e
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for run:end")
		return RunEnd{}
	}
}
