package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/store"
)

func TestSendAndWait(t *testing.T) {
	svc, _ := newSvc(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// In the agent's DM: it answers, and the reply comes back.
	res, err := svc.SendAndWait(ctx, DMChannelID("@Writer"), "", "hello", "webhook", "mcp-test", "")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Done || len(res.Replies) != 1 || res.Replies[0].Author != "writer" || !strings.HasPrefix(res.Replies[0].Text, "W saw") {
		t.Fatalf("dm = %+v", res)
	}
	if res.Message.AuthorType != "webhook" || res.Message.Author != "mcp-test" {
		t.Errorf("sent as %s %s", res.Message.AuthorType, res.Message.Author)
	}

	// In a channel, naming the agent; in a thread, only the thread's replies.
	res, err = svc.SendAndWait(ctx, MainChannelID, "", "a question", "webhook", "mcp-test", "assistant")
	if err != nil || !res.Done || len(res.Replies) != 1 || res.Replies[0].Author != "assistant" {
		t.Fatalf("channel = %+v, %v", res, err)
	}
	root := res.Message.ID
	res, err = svc.SendAndWait(ctx, MainChannelID, root, "more", "webhook", "mcp-test", "writer")
	if err != nil || !res.Done || len(res.Replies) != 1 || res.Replies[0].ThreadRootID != root || res.Replies[0].Author != "writer" {
		t.Fatalf("thread = %+v, %v", res, err)
	}

	// Nobody answers: done at once, no replies.
	other, _ := svc.CreateChannel("quiet", "")
	res, err = svc.SendAndWait(ctx, other.ID, "", "just a note", "webhook", "mcp-test", "")
	if err != nil || !res.Done || len(res.Replies) != 0 || len(res.Agents) != 0 {
		t.Fatalf("quiet = %+v, %v", res, err)
	}
	if _, err := svc.SendAndWait(ctx, "nope", "", "x", "webhook", "mcp-test", ""); err == nil {
		t.Error("unknown channel accepted")
	}
}

func TestSendAndWait_TimeOut(t *testing.T) {
	hold := holdLLM{release: make(chan struct{})}
	rec := &recorder{ends: make(chan RunEnd, 8)}
	svc, err := New(&agent.Runner{LLM: hold}, store.NewMem(), []agent.Agent{{Handle: "assistant", Model: "A"}}, "assistant", rec)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	res, err := svc.SendAndWait(ctx, MainChannelID, "", "slow one", "webhook", "mcp-test", "")
	if err != nil || res.Done || len(res.Replies) != 0 || len(res.Agents) != 1 {
		t.Fatalf("res = %+v, %v", res, err)
	}
	close(hold.release)
	<-rec.ends
	svc.WaitBackground()
}
