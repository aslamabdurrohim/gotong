package service

import (
	"context"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// holdLLM streams "hello " and then waits until release is closed.
type holdLLM struct{ release chan struct{} }

func (h holdLLM) StreamChat(ctx context.Context, _ llm.Request, onDelta func(llm.Delta)) (*llm.Result, error) {
	if onDelta != nil {
		onDelta(llm.Delta{Content: "hello "})
	}
	select {
	case <-h.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return &llm.Result{Content: "hello world"}, nil
}

func TestActiveRuns_DuringAndAfterRun(t *testing.T) {
	hold := holdLLM{release: make(chan struct{})}
	rec := &recorder{ends: make(chan RunEnd, 8)}
	svc, err := New(&agent.Runner{LLM: hold}, store.NewMem(), []agent.Agent{{Handle: "assistant", Model: "A"}}, "assistant", rec)
	if err != nil {
		t.Fatal(err)
	}
	if got := svc.ActiveRuns(""); len(got) != 0 {
		t.Fatalf("before: %+v", got)
	}
	if _, err := svc.Send(MainChannelID, "", "hi"); err != nil {
		t.Fatal(err)
	}

	// The streamed text reaches the tracker through the batcher (40 ms).
	var runs []ActiveRun
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		runs = svc.ActiveRuns(MainChannelID)
		if len(runs) == 1 && runs[0].Text == "hello " {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(runs) != 1 || runs[0].Agent != "assistant" || runs[0].Text != "hello " || runs[0].RunID == "" {
		t.Fatalf("during: %+v", runs)
	}
	if other := svc.ActiveRuns(dmID("assistant")); len(other) != 0 {
		t.Errorf("other channel: %+v", other)
	}

	close(hold.release)
	end := wait(t, rec)
	if end.RunID != runs[0].RunID {
		t.Errorf("ended %s, tracked %s", end.RunID, runs[0].RunID)
	}
	if got := svc.ActiveRuns(""); len(got) != 0 {
		t.Errorf("after: %+v", got)
	}
}

func TestRunTracker_ToolsAndApprovals(t *testing.T) {
	tr := newRunTracker()
	var sent []string
	emit := tr.wrap(EmitterFunc(func(ev string, _ any) { sent = append(sent, ev) }))

	emit.Emit(EvRunStart, RunStart{RunID: "r1", ChannelID: "c1", Agent: "dev"})
	emit.Emit(EvRunStart, RunStart{RunID: "r2", ChannelID: "c2", Agent: "qa"})
	emit.Emit(EvRunDelta, RunDelta{RunID: "r1", Text: "a"})
	emit.Emit(EvRunDelta, RunDelta{RunID: "r1", Text: "b"})
	emit.Emit(EvRunDelta, RunDelta{RunID: "nope", Text: "x"}) // unknown run: ignored
	emit.Emit(EvRunTool, RunTool{RunID: "r1", CallID: "t1", Tool: "read", Phase: "start"})
	emit.Emit(EvRunTool, RunTool{RunID: "r1", CallID: "t2", Tool: "write", Phase: "start"})
	emit.Emit(EvRunTool, RunTool{RunID: "r1", CallID: "t1", Tool: "read", Phase: "end", Result: "ok"})
	emit.Emit(EvApproval, ApprovalRequest{ID: "a1", RunID: "r1", Tool: "write"})
	emit.Emit(EvApproval, ApprovalRequest{ID: "a2", RunID: "r1", Tool: "delete"})
	emit.Emit(EvApprovalDone, ApprovalDone{ID: "a1", RunID: "r1", Allowed: true})

	if len(sent) != 11 {
		t.Errorf("events passed on = %d, want 11", len(sent))
	}
	all := tr.list("")
	if len(all) != 2 || all[0].RunID != "r1" || all[1].RunID != "r2" {
		t.Fatalf("list = %+v", all)
	}
	r := tr.list("c1")
	if len(r) != 1 {
		t.Fatalf("c1 = %+v", r)
	}
	got := r[0]
	if got.Text != "ab" {
		t.Errorf("text = %q", got.Text)
	}
	if len(got.Tools) != 2 || got.Tools[0].CallID != "t1" || got.Tools[0].Phase != "end" || got.Tools[1].Phase != "start" {
		t.Errorf("tools = %+v", got.Tools)
	}
	if len(got.Approvals) != 1 || got.Approvals[0].ID != "a2" {
		t.Errorf("approvals = %+v", got.Approvals)
	}

	// Copies: changing the result does not change the tracker.
	got.Tools[0].Phase = "changed"
	if tr.list("c1")[0].Tools[0].Phase != "end" {
		t.Error("list returned shared slices")
	}

	emit.Emit(EvRunEnd, RunEnd{RunID: "r1", Status: "done"})
	if left := tr.list(""); len(left) != 1 || left[0].RunID != "r2" {
		t.Errorf("after end = %+v", left)
	}
}
