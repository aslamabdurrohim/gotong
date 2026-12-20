package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// echoLLM replies "<model> saw N messages" and streams it in two pieces.
type echoLLM struct{}

func (echoLLM) StreamChat(_ context.Context, req llm.Request, onDelta func(llm.Delta)) (*llm.Result, error) {
	text := fmt.Sprintf("%s saw %d", req.Model, len(req.Messages))
	if onDelta != nil {
		onDelta(llm.Delta{Content: text[:2]})
		onDelta(llm.Delta{Content: text[2:]})
	}
	return &llm.Result{Content: text}, nil
}

type recorder struct {
	ends  chan RunEnd
	mu    sync.Mutex
	names []string
}

func (r *recorder) Emit(name string, data any) {
	r.mu.Lock()
	r.names = append(r.names, name)
	r.mu.Unlock()
	if e, ok := data.(RunEnd); ok {
		r.ends <- e
	}
}

// has reports whether an event with this name was emitted.
func (r *recorder) has(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, n := range r.names {
		if n == name {
			return true
		}
	}
	return false
}

func newSvc(t *testing.T) (*Service, *recorder) {
	t.Helper()
	rec := &recorder{ends: make(chan RunEnd, 8)}
	svc, err := New(&agent.Runner{LLM: echoLLM{}}, store.NewMem(), []agent.Agent{
		{Handle: "assistant", Model: "A"},
		{Handle: "@Writer", Model: "W"},
	}, "assistant", rec)
	if err != nil {
		t.Fatal(err)
	}
	return svc, rec
}

func TestNew_CreatesMainAndDMs(t *testing.T) {
	svc, _ := newSvc(t)
	chs, err := svc.Channels()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range chs {
		names = append(names, c.Kind+":"+c.Name)
	}
	if strings.Join(names, ",") != "channel:main,dm:assistant,dm:writer" {
		t.Fatalf("channels = %v", names)
	}
}

func TestSend_MentionsRunInOrder(t *testing.T) {
	svc, rec := newSvc(t)
	res, err := svc.Send(MainChannelID, "", "hey @writer and @assistant, also email@writer.com")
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
	if h, _ := svc.History(MainChannelID); len(h) != 3 {
		t.Errorf("history length = %d", len(h))
	}
}

func TestSend_Fallbacks(t *testing.T) {
	svc, rec := newSvc(t)

	// #main: default agent answers.
	res, _ := svc.Send(MainChannelID, "", "no mention")
	if len(res.Agents) != 1 || res.Agents[0] != "assistant" {
		t.Fatalf("#main agents = %v", res.Agents)
	}
	wait(t, rec)

	// DM: the DM's agent answers.
	res, _ = svc.Send(dmID("writer"), "", "hi")
	if len(res.Agents) != 1 || res.Agents[0] != "writer" {
		t.Fatalf("DM agents = %v", res.Agents)
	}
	wait(t, rec)

	// A channel without a default agent: nobody answers unless mentioned.
	ch, err := svc.CreateChannel("  Daily Report! ", "")
	if err != nil {
		t.Fatal(err)
	}
	if ch.Name != "daily-report" {
		t.Errorf("name = %q", ch.Name)
	}
	res, _ = svc.Send(ch.ID, "", "just a note")
	if len(res.Agents) != 0 {
		t.Errorf("quiet channel agents = %v", res.Agents)
	}
	if _, err := svc.CreateChannel("daily report", ""); err == nil {
		t.Error("duplicate channel name should fail")
	}
}

func TestSend_ThreadContextAndReplies(t *testing.T) {
	svc, rec := newSvc(t)
	// Some channel noise that must not reach the thread.
	svc.Send(MainChannelID, "", "unrelated one")
	wait(t, rec)
	root, _ := svc.Send(MainChannelID, "", "@writer draft")
	wait(t, rec)

	res, err := svc.Send(MainChannelID, root.Message.ID, "@writer shorter please")
	if err != nil {
		t.Fatal(err)
	}
	end := wait(t, rec)
	// The writer's first answer was top-level, so the thread is only
	// root + this reply = 2 messages, + system prompt = 3.
	if end.Message.Text != "W saw 3" || end.Message.ThreadRootID != root.Message.ID {
		t.Errorf("thread reply = %+v", end.Message)
	}
	thread, _ := svc.Thread(root.Message.ID)
	if len(thread) != 3 || thread[1].ID != res.Message.ID {
		t.Fatalf("thread = %+v", thread)
	}
	// Replying to a reply stays in the same thread.
	res2, _ := svc.Send(MainChannelID, res.Message.ID, "@writer ok")
	wait(t, rec)
	if res2.Message.ThreadRootID != root.Message.ID {
		t.Errorf("nested reply root = %q", res2.Message.ThreadRootID)
	}
	// Top-level listing shows reply counts and hides replies.
	h, _ := svc.History(MainChannelID)
	for _, m := range h {
		if m.ThreadRootID != "" {
			t.Errorf("reply in top-level history: %+v", m)
		}
		if m.ID == root.Message.ID && m.ReplyCount != 4 {
			t.Errorf("reply count = %d, want 4", m.ReplyCount)
		}
	}
}

func TestBuildContext_Roles(t *testing.T) {
	a := agent.Agent{Handle: "writer", SystemPrompt: "Write well."}
	msgs := BuildContext(a, []string{"assistant"}, false, nil, []Message{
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

func TestHistory_EmptyIsNotNil(t *testing.T) {
	svc, _ := newSvc(t)
	h, err := svc.History(MainChannelID)
	if err != nil || h == nil {
		t.Fatalf("history = %#v, %v (want empty, non-nil)", h, err)
	}
}

// emptyLLM always answers with no text.
type emptyLLM struct{}

func (emptyLLM) StreamChat(context.Context, llm.Request, func(llm.Delta)) (*llm.Result, error) {
	return &llm.Result{}, nil
}

func TestEmptyAnswerIsShown(t *testing.T) {
	rec := &recorder{ends: make(chan RunEnd, 8)}
	svc, err := New(&agent.Runner{LLM: emptyLLM{}}, store.NewMem(), []agent.Agent{{Handle: "assistant", Model: "local/x"}}, "assistant", rec)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Send(MainChannelID, "", "@assistant hi"); err != nil {
		t.Fatal(err)
	}
	end := wait(t, rec)
	if end.Message == nil || end.Message.Text != EmptyReplyText {
		t.Fatalf("end = %+v", end)
	}
	if h, _ := svc.History(MainChannelID); len(h) != 2 || h[1].Text != EmptyReplyText {
		t.Errorf("history = %+v", h)
	}
}

// The reply keeps a short log of the tool calls behind it.
func TestReplyKeepsToolLog(t *testing.T) {
	host := tools.NewFuncHost(tools.FuncTool{
		Tool: tools.Tool{Name: "builtin__look"},
		Fn:   func(context.Context, json.RawMessage) (string, error) { return strings.Repeat("x", 1000), nil },
	})
	step := 0
	l := &funcLLM{fn: func(req llm.Request) *llm.Result {
		step++
		if step == 1 {
			return &llm.Result{ToolCalls: []llm.ToolCall{{ID: "c1", Type: "function",
				Function: llm.FunctionCall{Name: "builtin__look", Arguments: `{"q":"a"}`}}}}
		}
		return &llm.Result{Content: "looked"}
	}}
	ev := newEvents()
	svc, err := New(&agent.Runner{LLM: l, Tools: host}, store.NewMem(),
		[]agent.Agent{{Handle: "dev", Model: "M", UseTools: true}}, "dev", ev)
	if err != nil {
		t.Fatal(err)
	}
	svc.Send(MainChannelID, "", "look")
	ends := ev.waitIdle(t)
	if len(ends) != 1 || ends[0].Message == nil {
		t.Fatalf("ends = %+v", ends)
	}
	tl := ends[0].Message.Tools
	if len(tl) != 1 || tl[0].Tool != "builtin__look" || tl[0].Args != `{"q":"a"}` || len(tl[0].Result) > 400 {
		t.Errorf("tool log = %+v", tl)
	}
	hist, _ := svc.History(MainChannelID)
	if last := hist[len(hist)-1]; len(last.Tools) != 1 {
		t.Errorf("stored reply tools = %+v", last.Tools)
	}
}

func TestSendAs_ForcesAgentWithoutMention(t *testing.T) {
	now := time.Now()
	svc, ev, _ := newClockSvc(t, &now)
	ch, _ := svc.CreateChannel("quiet", "")
	res, err := svc.SendAs(ch.ID, "", "build failed on main", "webhook", "ci", "writer")
	if err != nil || len(res.Agents) != 1 || res.Agents[0] != "writer" || res.Message.AuthorType != "webhook" {
		t.Fatalf("res = %+v, %v", res, err)
	}
	ev.waitIdle(t)
}
