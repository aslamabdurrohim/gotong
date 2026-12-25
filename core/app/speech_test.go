package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/llm"
)

func TestSpokenReplies(t *testing.T) {
	var calls []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/models" {
			w.Write([]byte(`{"data":[{"id":"mistralai/voxtral-mini-tts-2603","name":"Voxtral Mini TTS","supported_voices":["en_paul_neutral"]}]}`))
			return
		}
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		json.Unmarshal(b, &m)
		calls = append(calls, m)
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Write([]byte("ID3-" + m["response_format"].(string)))
	}))
	defer srv.Close()
	svc, _, _ := builderSvc(t)
	a := &App{dir: t.TempDir(), LLM: &llm.Client{BaseURL: srv.URL, APIKey: "k"}, Service: svc}

	// Off at first: no Listen, a clear error.
	if s := a.Speech(); s.Model != "" || !s.Ready {
		t.Fatalf("speech = %+v", s)
	}
	if _, err := a.SetSpeech("local/fake", "", false); err == nil {
		t.Error("a local model passed")
	}
	// Telegram can't be on without a model.
	if s, _ := a.SetSpeech("", "", true); s.Telegram {
		t.Error("telegram on without a model")
	}
	ms, err := a.SpeechModels(context.Background())
	if err != nil || len(ms) != 1 || ms[0].Voices[0] != "en_paul_neutral" {
		t.Fatalf("models = %+v %v", ms, err)
	}
	if _, err := a.SetSpeech("mistralai/voxtral-mini-tts-2603", "en_paul_neutral", true); err != nil {
		t.Fatal(err)
	}

	msg, err := svc.PostAs("writer", "main", "", "## Done\n**All** tests pass. See [the log](https://x.test).")
	if err != nil {
		t.Fatal(err)
	}
	r, err := a.SpeakMessage(context.Background(), msg.ID)
	if err != nil {
		t.Fatal(err)
	}
	audio, _ := base64.StdEncoding.DecodeString(r.Audio)
	if string(audio) != "ID3-mp3" || r.Format != "mp3" {
		t.Errorf("reply = %q %s", audio, r.Format)
	}
	if len(calls) != 1 || calls[0]["input"] != "Done\nAll tests pass. See the log." || calls[0]["voice"] != "en_paul_neutral" {
		t.Errorf("calls = %+v", calls)
	}
	// Listening again uses the kept audio (no second call).
	if _, err := a.SpeakMessage(context.Background(), msg.ID); err != nil || len(calls) != 1 {
		t.Errorf("again: %v, calls %d", err, len(calls))
	}
	// Only agents' replies.
	mine, _ := svc.Send("main", "", "a note of mine")
	if _, err := a.SpeakMessage(context.Background(), mine.Message.ID); err == nil || !strings.Contains(err.Error(), "only agents") {
		t.Errorf("user message: %v", err)
	}
	// Telegram gets Ogg/Opus.
	if b, err := a.speak(context.Background(), "hi", "opus"); err != nil || string(b) != "ID3-opus" {
		t.Errorf("opus = %q %v", b, err)
	}
}
