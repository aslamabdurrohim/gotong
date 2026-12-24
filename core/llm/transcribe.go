package llm

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Speech to text with OpenRouter's /audio/transcriptions (Whisper and
// similar models). Voice notes from the app (and later Telegram) become
// text this way.

// DefaultVoiceModel is used when no voice model is set.
const DefaultVoiceModel = "openai/whisper-large-v3"

// MaxAudioBytes is OpenRouter's limit for one recording (25 MB).
const MaxAudioBytes = 25 << 20

// AudioFormats are the formats a recording may have (OpenRouter's list;
// support varies by model).
var AudioFormats = map[string]bool{"wav": true, "mp3": true, "flac": true, "m4a": true, "ogg": true, "webm": true, "aac": true}

// ListVoiceModels lists OpenRouter's speech-to-text models (the list is
// public; no key needed).
func (c *Client) ListVoiceModels(ctx context.Context) ([]Model, error) {
	return c.listModels(ctx, c.openRouter(), "/models?output_modalities=transcription")
}

// Transcript is the text of a recording and what it cost.
type Transcript struct {
	Text    string  `json:"text"`
	CostUSD float64 `json:"costUsd"`
	Seconds float64 `json:"seconds"`
}

// Transcribe turns a recording into text. format is one of AudioFormats;
// language ("en", "id"…) may be empty (the model guesses).
func (c *Client) Transcribe(ctx context.Context, model string, audio []byte, format, language string) (Transcript, error) {
	switch {
	case c.apiKey() == "":
		return Transcript{}, errors.New("voice notes need an OpenRouter key on the server (they use OpenRouter's speech-to-text)")
	case len(audio) == 0:
		return Transcript{}, errors.New("the recording is empty")
	case len(audio) > MaxAudioBytes:
		return Transcript{}, fmt.Errorf("the recording is too big (at most %d MB)", MaxAudioBytes>>20)
	case !AudioFormats[format]:
		return Transcript{}, fmt.Errorf("Gotong can't send %q audio to speech-to-text", format)
	}
	if strings.TrimSpace(model) == "" {
		model = DefaultVoiceModel
	}
	if _, _, local := SplitLocal(model); local {
		return Transcript{}, errors.New("voice notes use an OpenRouter speech-to-text model, not a local one")
	}
	body := map[string]any{
		"model":       model,
		"input_audio": map[string]string{"data": base64.StdEncoding.EncodeToString(audio), "format": format},
	}
	if language = strings.TrimSpace(language); language != "" {
		body["language"] = language
	}
	b, err := json.Marshal(body)
	if err != nil {
		return Transcript{}, err
	}
	// Providers stop after about 60 seconds per request.
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	req, err := c.newRequest(ctx, http.MethodPost, c.openRouter(), "/audio/transcriptions", bytes.NewReader(b))
	if err != nil {
		return Transcript{}, err
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return Transcript{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Transcript{}, readHTTPError(resp)
	}
	var out struct {
		Text  string `json:"text"`
		Usage struct {
			Seconds float64 `json:"seconds"`
			Cost    float64 `json:"cost"`
		} `json:"usage"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return Transcript{}, fmt.Errorf("decode transcript: %w", err)
	}
	return Transcript{Text: strings.TrimSpace(out.Text), CostUSD: out.Usage.Cost, Seconds: out.Usage.Seconds}, nil
}
