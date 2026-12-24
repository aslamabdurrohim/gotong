package app

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/llm"
)

func TestVoiceNotes(t *testing.T) {
	var lastModel, lastLang string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/models" && r.URL.Query().Get("output_modalities") == "transcription":
			w.Write([]byte(`{"data":[{"id":"openai/whisper-large-v3","name":"OpenAI: Whisper Large V3"},{"id":"cohere/transcribe-2","name":"Cohere: Transcribe 2"}]}`))
		case r.URL.Path == "/audio/transcriptions":
			b, _ := io.ReadAll(r.Body)
			s := string(b)
			lastModel, lastLang = between(s, `"model":"`, `"`), between(s, `"language":"`, `"`)
			if strings.Contains(s, base64.StdEncoding.EncodeToString([]byte("silence"))) {
				w.Write([]byte(`{"text":"  "}`))
				return
			}
			w.Write([]byte(`{"text":"buy milk","usage":{"seconds":2,"cost":0.0001}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	a := &App{dir: t.TempDir(), LLM: &llm.Client{BaseURL: srv.URL, APIKey: "k"}}

	if v := a.Voice(); v.Model != llm.DefaultVoiceModel || v.Language != "" || !v.Ready {
		t.Errorf("default = %+v", v)
	}
	ms, err := a.VoiceModels(context.Background())
	if err != nil || len(ms) != 2 || ms[0].ID != "cohere/transcribe-2" {
		t.Fatalf("models = %+v, %v", ms, err)
	}
	b64 := base64.StdEncoding.EncodeToString
	tr, err := a.Transcribe(context.Background(), b64([]byte("audio")), "M4A")
	if err != nil || tr.Text != "buy milk" || lastModel != llm.DefaultVoiceModel || lastLang != "" {
		t.Fatalf("transcribe = %+v, %v (model %s)", tr, err, lastModel)
	}

	v, err := a.SetVoice(" cohere/transcribe-2 ", "ID")
	if err != nil || v.Model != "cohere/transcribe-2" || v.Language != "id" {
		t.Fatalf("set = %+v, %v", v, err)
	}
	if s, _ := config.LoadSettings(a.dir); s.VoiceModel != "cohere/transcribe-2" || s.VoiceLanguage != "id" {
		t.Errorf("saved = %q %q", s.VoiceModel, s.VoiceLanguage)
	}
	a.Transcribe(context.Background(), b64([]byte("audio")), "webm")
	if lastModel != "cohere/transcribe-2" || lastLang != "id" {
		t.Errorf("used %s / %s", lastModel, lastLang)
	}
	// Back to the default: saved as "" so it follows a new default.
	if a.SetVoice(llm.DefaultVoiceModel, ""); a.settings.VoiceModel != "" {
		t.Errorf("default saved as %q", a.settings.VoiceModel)
	}

	for _, c := range []struct{ model, lang, want string }{
		{"local/whisper", "", "not a local one"},
		{"has space", "", "model ID"},
		{"", "english", "short code"},
	} {
		if _, err := a.SetVoice(c.model, c.lang); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v", c, err)
		}
	}
	if _, err := a.Transcribe(context.Background(), "%%%", "ogg"); err == nil || !strings.Contains(err.Error(), "base64") {
		t.Errorf("bad base64: %v", err)
	}
	if _, err := a.Transcribe(context.Background(), b64([]byte("silence")), "ogg"); err == nil || !strings.Contains(err.Error(), "no words") {
		t.Errorf("empty text: %v", err)
	}
	noKey := &App{dir: t.TempDir(), LLM: &llm.Client{BaseURL: srv.URL}}
	if noKey.Voice().Ready {
		t.Error("ready without a key")
	}
}

func between(s, a, b string) string {
	i := strings.Index(s, a)
	if i < 0 {
		return ""
	}
	s = s[i+len(a):]
	if j := strings.Index(s, b); j >= 0 {
		return s[:j]
	}
	return s
}
