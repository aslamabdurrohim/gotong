package app

// Voice notes: you record in the app; the server turns the recording into
// text with an OpenRouter speech-to-text model (Settings → Voice notes),
// and the text goes into the message box for you to check and send.

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/llm"
)

// VoiceSettings is Settings → Voice notes as the app shows it.
type VoiceSettings struct {
	Model    string `json:"model"`    // the speech-to-text model in use
	Language string `json:"language"` // "" = the model guesses
	// Ready: the server has an OpenRouter key (speech-to-text needs one).
	Ready bool `json:"ready"`
}

// VoiceModel is one speech-to-text model in the Settings list.
type VoiceModel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

var languageRE = regexp.MustCompile(`^[a-z]{2,3}$`)

// Voice returns the voice note settings.
func (a *App) Voice() VoiceSettings {
	a.settingsMu.Lock()
	model, lang := a.settings.VoiceModel, a.settings.VoiceLanguage
	a.settingsMu.Unlock()
	if model == "" {
		model = llm.DefaultVoiceModel
	}
	return VoiceSettings{Model: model, Language: lang, Ready: a.LLM != nil && a.LLM.HasKey()}
}

// SetVoice changes the speech-to-text model and the language.
func (a *App) SetVoice(model, language string) (VoiceSettings, error) {
	model, language = strings.TrimSpace(model), strings.ToLower(strings.TrimSpace(language))
	switch {
	case strings.ContainsAny(model, " \t\r\n") || len(model) > 200:
		return a.Voice(), errors.New("model: that does not look like a model ID (for example openai/whisper-large-v3)")
	case llm.IsLocal(model):
		return a.Voice(), errors.New("model: voice notes use an OpenRouter speech-to-text model, not a local one")
	case language != "" && !languageRE.MatchString(language):
		return a.Voice(), errors.New(`language: use a short code like "en" or "id", or empty to let the model guess`)
	}
	if model == llm.DefaultVoiceModel {
		model = "" // follow the default if it changes
	}
	a.settingsMu.Lock()
	if fresh, err := config.LoadSettings(a.dir); err == nil {
		a.settings = fresh
	}
	a.settings.VoiceModel, a.settings.VoiceLanguage = model, language
	err := config.SaveSettings(a.dir, a.settings)
	a.settingsMu.Unlock()
	return a.Voice(), err
}

// VoiceModels lists OpenRouter's speech-to-text models, by name.
func (a *App) VoiceModels(ctx context.Context) ([]VoiceModel, error) {
	if a.LLM == nil {
		return nil, errors.New("not ready")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	ms, err := a.LLM.ListVoiceModels(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]VoiceModel, 0, len(ms))
	for _, m := range ms {
		out = append(out, VoiceModel{ID: m.ID, Name: m.Name})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Transcribe turns a voice note (base64) into text. format is the audio
// format ("webm", "m4a", "ogg"…).
func (a *App) Transcribe(ctx context.Context, dataBase64, format string) (llm.Transcript, error) {
	if a.LLM == nil {
		return llm.Transcript{}, errors.New("not ready")
	}
	if len(dataBase64) > base64.StdEncoding.EncodedLen(llm.MaxAudioBytes)+4 {
		return llm.Transcript{}, fmt.Errorf("the recording is too big (at most %d MB)", llm.MaxAudioBytes>>20)
	}
	audio, err := base64.StdEncoding.DecodeString(dataBase64)
	if err != nil {
		return llm.Transcript{}, errors.New("the recording is not valid base64")
	}
	return a.TranscribeAudio(ctx, audio, format)
}

// TranscribeAudio is Transcribe for audio bytes (Telegram voice notes).
func (a *App) TranscribeAudio(ctx context.Context, audio []byte, format string) (llm.Transcript, error) {
	if a.LLM == nil {
		return llm.Transcript{}, errors.New("not ready")
	}
	v := a.Voice()
	tr, err := a.LLM.Transcribe(ctx, v.Model, audio, strings.ToLower(strings.TrimSpace(format)), v.Language)
	if err != nil {
		return tr, err
	}
	if tr.Text == "" {
		return tr, errors.New("no words were heard in the recording")
	}
	return tr, nil
}
