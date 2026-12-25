package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

var mdLink = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)

// Text to speech with OpenRouter's /audio/speech (OpenAI-compatible):
// spoken replies in the app and as Telegram voice messages.

// MaxSpeechChars is the most text read aloud at once.
const MaxSpeechChars = 4000

// maxSpeechBytes caps the audio OpenRouter sends back.
const maxSpeechBytes = 20 << 20

// SpeechFormats Gotong asks for: mp3 for the app, opus (in Ogg) for
// Telegram voice messages.
var SpeechFormats = map[string]bool{"mp3": true, "opus": true}

// ListSpeechModels lists OpenRouter's text-to-speech models, each with its
// voices (the list is public; no key needed).
func (c *Client) ListSpeechModels(ctx context.Context) ([]Model, error) {
	return c.listModels(ctx, c.openRouter(), "/models?output_modalities=speech")
}

// Speak turns text into audio in format ("mp3" or "opus"). voice is one
// of the model's voices ("" = the model's default).
func (c *Client) Speak(ctx context.Context, model, voice, text, format string) ([]byte, error) {
	text = strings.TrimSpace(text)
	switch {
	case c.apiKey() == "":
		return nil, errors.New("spoken replies need an OpenRouter key on the server")
	case strings.TrimSpace(model) == "":
		return nil, errors.New("pick a speech model in Settings → Spoken replies first")
	case text == "":
		return nil, errors.New("there is no text to read aloud")
	case !SpeechFormats[format]:
		return nil, fmt.Errorf("Gotong can't ask for %q audio", format)
	}
	if _, _, local := SplitLocal(model); local {
		return nil, errors.New("spoken replies use an OpenRouter speech model, not a local one")
	}
	if r := []rune(text); len(r) > MaxSpeechChars {
		text = string(r[:MaxSpeechChars])
	}
	body := map[string]any{"model": model, "input": text, "response_format": format}
	if voice = strings.TrimSpace(voice); voice != "" {
		body["voice"] = voice
	}
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	req, err := c.newRequest(ctx, http.MethodPost, c.openRouter(), "/audio/speech", bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, readHTTPError(resp)
	}
	audio, err := io.ReadAll(io.LimitReader(resp.Body, maxSpeechBytes+1))
	if err != nil {
		return nil, err
	}
	if len(audio) > maxSpeechBytes {
		return nil, errors.New("the audio is too big")
	}
	if len(audio) == 0 || strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		return nil, errors.New("the speech model sent no audio")
	}
	return audio, nil
}

// SpeakableText is a reply as it is read aloud: no code blocks, no
// Markdown marks, links as their text.
func SpeakableText(md string) string {
	var out []string
	inCode := false
	for _, line := range strings.Split(md, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "```") {
			if !inCode {
				out = append(out, "(code)")
			}
			inCode = !inCode
			continue
		}
		if inCode {
			continue
		}
		t = strings.TrimLeft(t, "#>-*+ ")
		out = append(out, t)
	}
	s := strings.Join(out, "\n")
	s = mdLink.ReplaceAllString(s, "$1")
	s = strings.NewReplacer("**", "", "__", "", "`", "", "~~", "").Replace(s)
	return strings.TrimSpace(s)
}
