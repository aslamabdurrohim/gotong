package app

import (
	"context"
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

func TestAboutMe(t *testing.T) {
	svc, fn, ctx := builderSvc(t)
	a := &App{dir: t.TempDir()}
	if _, err := a.SetAboutMe(" I am Aslam.\r\nI live in Jakarta. "); err != nil {
		t.Fatal(err)
	}
	if got := a.AboutMe(); got != "I am Aslam.\nI live in Jakarta." {
		t.Fatalf("saved %q", got)
	}
	if s, _ := config.LoadSettings(a.dir); s.AboutMe != a.AboutMe() {
		t.Fatalf("settings.json has %q", s.AboutMe)
	}
	if _, err := a.SetAboutMe(strings.Repeat("x", 4001)); err == nil || !strings.Contains(err.Error(), "4000") {
		t.Fatalf("too long: %v", err)
	}
	if a.AboutMe() != "I am Aslam.\nI live in Jakarta." {
		t.Fatal("a refused text changed it")
	}

	// The card shows the old text; the check refuses an empty suggestion.
	var c llm.ToolCall
	c.Function.Name = agent.ToolUpdateAboutMe
	c.Function.Arguments = string(args(map[string]string{"text": "I am Aslam. I am vegetarian now."}))
	if d := a.describeCall(c); d != "I am Aslam.\nI live in Jakarta." {
		t.Errorf("card detail %q", d)
	}
	if err := a.checkBuilderCall(ctx, fn, c); err != nil {
		t.Errorf("good suggestion refused: %v", err)
	}
	c.Function.Arguments = `{"text":"  "}`
	if err := a.checkBuilderCall(ctx, fn, c); err == nil {
		t.Error("empty suggestion passed the check")
	}

	// After Approve: the tool saves the new text.
	h := tools.NewFuncHost()
	a.addAboutMeTool(h, fn)
	res, err := h.Call(ctx, "update_about_me", args(map[string]string{"text": "I am Aslam. I am vegetarian now."}))
	if err != nil || res.IsError {
		t.Fatalf("update: %+v %v", res, err)
	}
	if a.AboutMe() != "I am Aslam. I am vegetarian now." {
		t.Fatalf("not saved: %q", a.AboutMe())
	}

	// Only agents that read About me get the tool.
	listed := func(ctx context.Context) bool {
		ts, _ := h.List(ctx)
		for _, tl := range ts {
			if tl.Name == "update_about_me" {
				return true
			}
		}
		return false
	}
	if !listed(agent.WithAgent(context.Background(), "writer")) {
		t.Error("writer (reads About me) has no tool")
	}
	w, _ := svc.Agent("writer")
	w.SkipAboutMe = true
	if _, err := svc.SaveAgent(w, false); err != nil {
		t.Fatal(err)
	}
	if listed(agent.WithAgent(context.Background(), "writer")) {
		t.Error("writer with the switch off still has the tool")
	}
}
