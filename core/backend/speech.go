package backend

import (
	"context"
	"time"

	"github.com/aslamabdurrohim/gotong/core/app"
)

// ---- Spoken replies ----

// Speech returns Settings → Spoken replies.
func (c *Backend) Speech() (app.SpeechSettings, error) {
	a, err := c.appCore()
	if err != nil {
		return app.SpeechSettings{}, err
	}
	return a.Speech(), nil
}

// SetSpeech sets the text-to-speech model ("" = off), the voice, and
// whether Telegram gets each reply as a voice message too.
func (c *Backend) SetSpeech(model, voice string, telegram bool) (app.SpeechSettings, error) {
	a, err := c.appCore()
	if err != nil {
		return app.SpeechSettings{}, err
	}
	return a.SetSpeech(model, voice, telegram)
}

// SpeechModels lists OpenRouter's text-to-speech models with their voices.
func (c *Backend) SpeechModels() ([]app.SpeechModel, error) {
	a, err := c.appCore()
	if err != nil {
		return nil, err
	}
	return a.SpeechModels(context.Background())
}

// SpeakMessage reads an agent's reply aloud (base64 mp3).
func (c *Backend) SpeakMessage(messageID string) (app.SpokenReply, error) {
	a, err := c.appCore()
	if err != nil {
		return app.SpokenReply{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return a.SpeakMessage(ctx, messageID)
}
