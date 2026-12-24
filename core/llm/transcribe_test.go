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

func TestTranscribe(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/audio/transcriptions" || r.Header.Get("Authorization") != "Bearer k" {
			http.Error(w, `{"error":{"message":"bad"}}`, 400)
			return
		}
		json.NewDecoder(r.Body).Decode(&got)
		w.Write([]byte(`{"text":"  halo, ini catatan suara  ","usage":{"seconds":3.2,"cost":0.0003}}`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, APIKey: "k"}
	tr, err := c.Transcribe(context.Background(), "", []byte("OggS fake"), "ogg", "id")
	if err != nil {
		t.Fatal(err)
	}
	if tr.Text != "halo, ini catatan suara" || tr.CostUSD != 0.0003 || tr.Seconds != 3.2 {
		t.Errorf("transcript = %+v", tr)
	}
	in := got["input_audio"].(map[string]any)
	if got["model"] != DefaultVoiceModel || got["language"] != "id" || in["format"] != "ogg" ||
		in["data"] != base64.StdEncoding.EncodeToString([]byte("OggS fake")) {
		t.Errorf("request = %v", got)
	}

	for _, c2 := range []struct {
		c             *Client
		model, format string
		audio         []byte
		want          string
	}{
		{&Client{BaseURL: srv.URL}, "", "ogg", []byte("x"), "OpenRouter key"},
		{c, "", "ogg", nil, "empty"},
		{c, "", "exe", []byte("x"), "can't send"},
		{c, "local/whisper", "ogg", []byte("x"), "not a local one"},
		{c, "", "ogg", make([]byte, MaxAudioBytes+1), "too big"},
	} {
		if _, err := c2.c.Transcribe(context.Background(), c2.model, c2.audio, c2.format, ""); err == nil || !strings.Contains(err.Error(), c2.want) {
			t.Errorf("%s/%s: %v", c2.model, c2.format, err)
		}
	}
	// The server's own error comes back.
	bad := &Client{BaseURL: srv.URL, APIKey: "wrong"}
	if _, err := bad.Transcribe(context.Background(), "", []byte("x"), "ogg", ""); err == nil {
		t.Error("an error from OpenRouter was dropped")
	}
}
