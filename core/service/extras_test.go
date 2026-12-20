package service

import (
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
)

func TestUsageSearchNotesImport(t *testing.T) {
	l := &funcLLM{fn: func(req llm.Request) *llm.Result {
		return &llm.Result{Content: "budget is fine", Model: "real/model", Usage: llm.Usage{PromptTokens: 7, CompletionTokens: 3, Cost: 0.01}}
	}}
	ev := newEvents()
	svc, err := New(&agent.Runner{LLM: l}, store.NewMem(), []agent.Agent{{Handle: "a", Model: "M"}}, "a", ev)
	if err != nil {
		t.Fatal(err)
	}
	svc.Send(MainChannelID, "", "check the Budget please")
	ev.waitIdle(t)

	rep, err := svc.Usage(time.Now())
	if err != nil || rep.Today.Runs != 1 || rep.Month.Tokens != 10 || rep.ByModel[0].Model != "real/model" || rep.ByAgent[0].Agent != "a" {
		t.Fatalf("usage = %+v, %v", rep, err)
	}
	if hits, _ := svc.Search("budget"); len(hits) != 2 { // the question and the reply
		t.Errorf("search hits = %d", len(hits))
	}

	n, err := svc.AddNote("@A", "  likes short answers ")
	if err != nil || n.Text != "likes short answers" {
		t.Fatalf("note = %+v, %v", n, err)
	}
	if _, err := svc.AddNote("nobody", "x"); err == nil {
		t.Error("note for unknown agent should fail")
	}
	svc.Send(MainChannelID, "", "hi")
	ev.waitIdle(t)
	sys := l.reqs[len(l.reqs)-1].Messages[0].Content
	if !strings.Contains(sys, "["+n.ID+"] likes short answers") {
		t.Errorf("note not in instructions: %q", sys)
	}
	if err := svc.DeleteNote("a", n.ID); err != nil {
		t.Fatal(err)
	}

	js, _ := svc.ExportAgents()
	js = strings.Replace(js, `"handle": "a"`, `"handle": "b"`, 1)
	if c, err := svc.ImportAgents(js); err != nil || c != 1 {
		t.Fatalf("import = %d, %v", c, err)
	}
	if len(svc.Agents()) != 2 {
		t.Errorf("agents after import = %d", len(svc.Agents()))
	}
	if _, err := svc.ImportAgents("not json"); err == nil {
		t.Error("bad JSON should fail")
	}
}
