package service

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"strings"
	"sync"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// shotTool is one tool, "shot", that returns a small PNG, like a browser
// screenshot.
type shotTool struct{ png []byte }

func (s shotTool) List(context.Context) ([]tools.Tool, error) {
	return []tools.Tool{{Name: "shot", InputSchema: tools.EmptySchema, Source: "test"}}, nil
}

func (s shotTool) Call(context.Context, string, json.RawMessage) (tools.Result, error) {
	return tools.Result{Text: "[picture 1: image/png]", Images: []tools.Image{{MIME: "image/png", Data: s.png}}}, nil
}

func tinyPNG(t *testing.T) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 3))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestToolPictures(t *testing.T) {
	pic := tinyPNG(t)
	l := &funcLLM{fn: func(req llm.Request) *llm.Result {
		last := req.Messages[len(req.Messages)-1]
		switch {
		case last.Role == llm.RoleUser && strings.HasPrefix(last.Content, agent.ToolPicturesPrefix):
			if len(last.Parts) == 1 && strings.HasPrefix(last.Parts[0].ImageURL.URL, "data:image/png;base64,") {
				return &llm.Result{Content: "I see the picture"}
			}
			return &llm.Result{Content: "bad picture message"}
		case last.Role == llm.RoleTool:
			return &llm.Result{Content: "text only: " + last.Content}
		}
		return &llm.Result{ToolCalls: []llm.ToolCall{{ID: "c1", Type: "function", Function: llm.FunctionCall{Name: "shot", Arguments: "{}"}}}}
	}}
	ev := newEvents()
	var mu sync.Mutex
	cardFiles := 0
	ev.on = func(name string, data any) {
		if rt, ok := data.(RunTool); ok && rt.Phase == "end" {
			mu.Lock()
			cardFiles += len(rt.Files)
			mu.Unlock()
		}
	}
	pol := map[string]string{"shot": agent.PolicyAuto}
	svc, err := New(&agent.Runner{LLM: l, Tools: shotTool{pic}}, store.NewMem(), []agent.Agent{
		{Handle: "eyes", Model: "V", UseTools: true, ToolPolicy: pol},
		{Handle: "blind", Model: "T", UseTools: true, ToolPolicy: pol},
	}, "eyes", ev)
	if err != nil {
		t.Fatal(err)
	}
	svc.SetImageCheck(func(m string) bool { return m == "V" })

	svc.Send(MainChannelID, "", "@eyes look")
	svc.Send(MainChannelID, "", "@blind look")
	ends := ev.waitIdle(t)
	if len(ends) != 2 {
		t.Fatalf("runs = %d", len(ends))
	}
	for _, e := range ends {
		m := e.Message
		switch m.Author {
		case "eyes":
			if m.Text != "I see the picture" {
				t.Errorf("@eyes: %q", m.Text)
			}
		case "blind":
			if !strings.Contains(m.Text, "can't see pictures") {
				t.Errorf("@blind: %q", m.Text)
			}
		}
		// Either way the card keeps the picture.
		if len(m.Tools) != 1 || len(m.Tools[0].Files) != 1 {
			t.Fatalf("@%s steps = %+v", m.Author, m.Tools)
		}
		ref := m.Tools[0].Files[0]
		f, err := svc.GetFile(ref.ID)
		if err != nil || f.Type != "image/png" || !bytes.Equal(f.Data, pic) || ref.Name != "shot-1.png" {
			t.Errorf("@%s file %+v: %v", m.Author, ref, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if cardFiles != 2 {
		t.Errorf("live tool cards got %d pictures, want 2", cardFiles)
	}
}

func TestSaveToolImages_SkipsWhatIsNotAPicture(t *testing.T) {
	svc, _ := newSvc(t)
	got := svc.saveToolImages("browser__browser_take_screenshot", []tools.Image{
		{MIME: "image/png", Data: []byte("not really a png")},
		{MIME: "image/jpeg", Data: tinyPNG(t)}, // sniffed: it is a PNG
	})
	if len(got) != 1 || got[0].Type != "image/png" || got[0].Name != "browser_take_screenshot-2.jpg" {
		t.Fatalf("saved = %+v", got)
	}
}
