package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// A 1×1 PNG.
var onePixel, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")

func TestMakePictureTool(t *testing.T) {
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/models" {
			w.Write([]byte(`{"data":[{"id":"zz/pic","name":"Zed Pic"},{"id":"aa/pic","name":"Alpha Pic"}]}`))
			return
		}
		var m map[string]any
		json.NewDecoder(r.Body).Decode(&m)
		bodies = append(bodies, m)
		w.Write([]byte(`{"created":1,"data":[{"b64_json":"` + base64.StdEncoding.EncodeToString(onePixel) + `","media_type":"image/png"}],"usage":{"cost":0.04}}`))
	}))
	defer srv.Close()
	svc, fn, _ := builderSvc(t)
	a := &App{dir: t.TempDir(), LLM: &llm.Client{BaseURL: srv.URL, APIKey: "k"}, Service: svc}
	h := tools.NewFuncHost()
	a.addPictureTool(h, fn)
	visible := func() bool {
		ts, _ := h.List(context.Background())
		for _, x := range ts {
			if x.Name == service.PictureTool {
				return true
			}
		}
		return false
	}

	// Off until a model is picked.
	if visible() {
		t.Error("make_picture shown with no model")
	}
	if _, err := a.SetPictures("local/sd"); err == nil {
		t.Error("a local model passed")
	}
	if st, err := a.SetPictures(" aa/pic "); err != nil || st.Model != "aa/pic" || !st.Ready {
		t.Fatalf("set = %+v %v", st, err)
	}
	if !visible() {
		t.Error("make_picture hidden with a model")
	}
	ms, err := a.PictureModels(context.Background())
	if err != nil || len(ms) != 2 || ms[0].Name != "Alpha Pic" {
		t.Errorf("models = %+v %v", ms, err)
	}

	// A picture sent in the channel can be the start.
	// (Not #main: there the default agent would answer, and this test has no model.)
	ch, err := svc.CreateChannel("art", "")
	if err != nil {
		t.Fatal(err)
	}
	img, _ := svc.UploadFile("cat.png", base64.StdEncoding.EncodeToString(onePixel))
	if _, err := svc.SendFiles(ch.ID, "", "my cat", []string{img.ID}); err != nil {
		t.Fatal(err)
	}
	ctx, turn := agent.WithTurn(service.WithConversation(agent.WithAgent(context.Background(), "writer"), ch, "", "m"))
	r, _ := h.Call(ctx, service.PictureTool, args(map[string]any{"prompt": "my cat as a pirate", "aspect_ratio": "16:9", "files": []string{img.ID}}))
	if r.IsError || len(r.Images) != 1 || r.Images[0].MIME != "image/png" {
		t.Fatalf("result = %+v", r)
	}
	if u := turn.Usage(); u.Cost != 0.04 {
		t.Errorf("usage = %+v", u)
	}
	b := bodies[0]
	refs, _ := b["input_references"].([]any)
	if b["model"] != "aa/pic" || b["aspect_ratio"] != "16:9" || len(refs) != 1 ||
		!strings.HasPrefix(refs[0].(map[string]any)["image_url"].(map[string]any)["url"].(string), "data:image/png;base64,") {
		t.Errorf("body = %v", b)
	}
	// Not a file of this channel.
	if r, _ := h.Call(ctx, service.PictureTool, args(map[string]any{"prompt": "x", "files": []string{"file_nope"}})); !r.IsError {
		t.Error("a file from nowhere passed")
	}
	// At most 4 per reply (the failed call above counts).
	for i := 0; i < 2; i++ {
		h.Call(ctx, service.PictureTool, args(map[string]any{"prompt": "x"}))
	}
	if r, _ := h.Call(ctx, service.PictureTool, args(map[string]any{"prompt": "x"})); !r.IsError || !strings.Contains(r.Text, "already made") {
		t.Errorf("fifth = %+v", r)
	}
	// Off again.
	a.SetPictures("")
	if visible() {
		t.Error("make_picture shown after turning off")
	}
}
