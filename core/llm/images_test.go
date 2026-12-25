package llm

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMakePicture(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\nfake")
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/models":
			if r.URL.Query().Get("output_modalities") != "image" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			w.Write([]byte(`{"data":[{"id":"acme/pic-1","name":"Acme Pic"}]}`))
		case "/images":
			if r.Header.Get("Authorization") != "Bearer k" {
				t.Errorf("auth = %q", r.Header.Get("Authorization"))
			}
			json.NewDecoder(r.Body).Decode(&got)
			if strings.Contains(got["prompt"].(string), "REFUSE") {
				w.Write([]byte(`{"created":1,"data":[]}`))
				return
			}
			w.Write([]byte(`{"created":1,"data":[{"b64_json":"` + base64.StdEncoding.EncodeToString(png) + `"}],"usage":{"prompt_tokens":5,"completion_tokens":1290,"total_tokens":1295,"cost":0.039}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, APIKey: "k"}
	ms, err := c.ListPictureModels(context.Background())
	if err != nil || len(ms) != 1 || ms[0].ID != "acme/pic-1" {
		t.Fatalf("models = %+v %v", ms, err)
	}
	pics, u, err := c.MakePicture(context.Background(), PictureRequest{Model: "acme/pic-1", Prompt: " a red cat ", Aspect: "16:9",
		References: []string{"data:image/png;base64,AAAA"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(pics) != 1 || pics[0].MIME != "image/png" || string(pics[0].Data) != string(png) || u.Cost != 0.039 {
		t.Errorf("pics = %+v usage = %+v", pics, u)
	}
	if got["prompt"] != "a red cat" || got["aspect_ratio"] != "16:9" || got["n"] != float64(1) {
		t.Errorf("body = %v", got)
	}
	refs := got["input_references"].([]any)
	if len(refs) != 1 || refs[0].(map[string]any)["image_url"].(map[string]any)["url"] != "data:image/png;base64,AAAA" {
		t.Errorf("refs = %v", refs)
	}
	if _, _, err := c.MakePicture(context.Background(), PictureRequest{Model: "acme/pic-1", Prompt: "REFUSE"}); err == nil || !strings.Contains(err.Error(), "no picture") {
		t.Errorf("refused: %v", err)
	}
	for _, r := range []PictureRequest{
		{Model: "", Prompt: "x"}, {Model: "a/b", Prompt: " "}, {Model: "a/b", Prompt: "x", Aspect: "7:1"},
		{Model: "local/llava", Prompt: "x"}, {Model: "a/b", Prompt: "x", References: make([]string, 5)},
	} {
		if _, _, err := c.MakePicture(context.Background(), r); err == nil {
			t.Errorf("%+v passed", r)
		}
	}
	if _, _, err := (&Client{BaseURL: srv.URL}).MakePicture(context.Background(), PictureRequest{Model: "a/b", Prompt: "x"}); err == nil {
		t.Error("no key passed")
	}
}
