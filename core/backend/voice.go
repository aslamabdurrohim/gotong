package backend

import (
	"context"
	"log"

	"github.com/aslamabdurrohim/gotong/core/app"
	"github.com/aslamabdurrohim/gotong/core/llm"
)

// ---- Voice notes ----

// Voice returns Settings → Voice notes.
func (c *Backend) Voice() (app.VoiceSettings, error) {
	a, err := c.appCore()
	if err != nil {
		return app.VoiceSettings{}, err
	}
	return a.Voice(), nil
}

// SetVoice sets the speech-to-text model and the language ("" = guess).
func (c *Backend) SetVoice(model, language string) (app.VoiceSettings, error) {
	a, err := c.appCore()
	if err != nil {
		return app.VoiceSettings{}, err
	}
	return a.SetVoice(model, language)
}

// VoiceModels lists OpenRouter's speech-to-text models.
func (c *Backend) VoiceModels() ([]app.VoiceModel, error) {
	a, err := c.appCore()
	if err != nil {
		return nil, err
	}
	return a.VoiceModels(context.Background())
}

// Transcribe turns a voice note (base64 audio in format "webm", "m4a",
// "ogg"…) into text for the message box.
func (c *Backend) Transcribe(dataBase64, format string) (llm.Transcript, error) {
	a, err := c.appCore()
	if err != nil {
		return llm.Transcript{}, err
	}
	tr, err := a.Transcribe(context.Background(), dataBase64, format)
	if err == nil {
		log.Printf("voice note: %.0f s, $%.5f", tr.Seconds, tr.CostUSD)
	}
	return tr, err
}
