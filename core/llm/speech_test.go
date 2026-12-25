package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSpeak(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/models" {
			w.Write([]byte(`{"data":[{"id":"mistralai/voxtral-mini-tts-2603","name":"Voxtral","supported_voices":["en_paul_neutral","en_amy"]}]}`))
			return
		}
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &got)
		if got["input"] == "fail" {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":{"message":"bad voice"}}`))
			return
		}
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Write([]byte("ID3fake-mp3"))
	}))
	defer srv.Close()
	c := &Client{APIKey: "k", BaseURL: srv.URL}
	ms, err := c.ListSpeechModels(context.Background())
	if err != nil || len(ms) != 1 || len(ms[0].Voices) != 2 {
		t.Fatalf("models = %+v %v", ms, err)
	}
	audio, err := c.Speak(context.Background(), "mistralai/voxtral-mini-tts-2603", "en_amy", "  Hello there.  ", "mp3")
	if err != nil || string(audio) != "ID3fake-mp3" {
		t.Fatalf("speak = %q %v", audio, err)
	}
	if got["input"] != "Hello there." || got["voice"] != "en_amy" || got["response_format"] != "mp3" {
		t.Errorf("request = %+v", got)
	}
	if _, err := c.Speak(context.Background(), "m", "", "fail", "mp3"); err == nil || !strings.Contains(err.Error(), "bad voice") {
		t.Errorf("error = %v", err)
	}
	for _, bad := range []struct{ model, text, format string }{{"", "x", "mp3"}, {"m", " ", "mp3"}, {"m", "x", "wav"}, {"local/x", "x", "mp3"}} {
		if _, err := c.Speak(context.Background(), bad.model, "", bad.text, bad.format); err == nil {
			t.Errorf("%+v passed", bad)
		}
	}
	if _, err := (&Client{BaseURL: srv.URL}).Speak(context.Background(), "m", "", "x", "mp3"); err == nil {
		t.Error("no key passed")
	}
}

func TestSpeakableText(t *testing.T) {
	md := "## Plan\n**Step one:** read [the docs](https://x.test).\n```go\nfmt.Println(1)\n```\n- `go test` passes"
	got := SpeakableText(md)
	want := "Plan\nStep one: read the docs.\n(code)\ngo test passes"
	if got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}
