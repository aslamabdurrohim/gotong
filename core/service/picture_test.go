package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// picTool is make_picture as the app adds it (builtin__make_picture).
type picTool struct{ png []byte }

func (p picTool) List(context.Context) ([]tools.Tool, error) {
	return []tools.Tool{{Name: "builtin__" + PictureTool, InputSchema: tools.EmptySchema, Source: "builtin"}}, nil
}

func (p picTool) Call(context.Context, string, json.RawMessage) (tools.Result, error) {
	return tools.Result{Text: "Made the picture.", Images: []tools.Image{{MIME: "image/png", Data: p.png}}}, nil
}

// The picture make_picture made is sent with the reply, as a file.
func TestPictureSentWithReply(t *testing.T) {
	l := &funcLLM{fn: func(req llm.Request) *llm.Result {
		if req.Messages[len(req.Messages)-1].Role == llm.RoleTool {
			return &llm.Result{Content: "Here is your cat."}
		}
		return &llm.Result{ToolCalls: []llm.ToolCall{{ID: "c1", Type: "function", Function: llm.FunctionCall{Name: "builtin__" + PictureTool, Arguments: `{"prompt":"a cat"}`}}}}
	}}
	ev := newEvents()
	svc, err := New(&agent.Runner{LLM: l, Tools: picTool{tinyPNG(t)}}, store.NewMem(), []agent.Agent{
		{Handle: "artist", Model: "T", UseTools: true},
	}, "artist", ev)
	if err != nil {
		t.Fatal(err)
	}
	svc.Send(MainChannelID, "", "@artist draw a cat")
	ends := ev.waitIdle(t)
	if len(ends) != 1 {
		t.Fatalf("runs = %d", len(ends))
	}
	m := ends[0].Message
	if m.Text != "Here is your cat." || len(m.Files) != 1 || m.Files[0].Type != "image/png" {
		t.Fatalf("reply = %q files %+v", m.Text, m.Files)
	}
	if len(m.Tools) != 1 || len(m.Tools[0].Files) != 1 || m.Tools[0].Files[0].ID != m.Files[0].ID {
		t.Errorf("steps = %+v", m.Tools)
	}
	if _, err := svc.GetFile(m.Files[0].ID); err != nil {
		t.Errorf("file: %v", err)
	}
	// Saved: the reply carries the file when read back.
	msgs, _ := svc.History(MainChannelID)
	last := msgs[len(msgs)-1]
	if len(last.Files) != 1 {
		t.Errorf("stored reply files = %+v", last.Files)
	}
}
