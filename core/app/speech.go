package app

// Spoken replies: an OpenRouter text-to-speech model (Settings → Spoken
// replies) reads agents' replies aloud: a Listen button in the app, and,
// if you want, a voice message after each reply in Telegram.

import (
	"context"
	"encoding/base64"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/llm"
)

// SpeechSettings is Settings → Spoken replies as the app shows it.
type SpeechSettings struct {
	Model    string `json:"model"` // "" = off
	Voice    string `json:"voice"` // "" = the model's default voice
	Telegram bool   `json:"telegram"`
	Ready    bool   `json:"ready"` // the server has an OpenRouter key
}

// SpeechModel is one text-to-speech model, with its voices.
type SpeechModel struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Voices []string `json:"voices"`
}

// SpokenReply is a reply read aloud (base64 audio).
type SpokenReply struct {
	Audio  string `json:"audio"`
	Format string `json:"format"` // "mp3"
}

// Speech returns the spoken reply settings.
func (a *App) Speech() SpeechSettings {
	a.settingsMu.Lock()
	s := SpeechSettings{Model: a.settings.SpeechModel, Voice: a.settings.SpeechVoice, Telegram: a.settings.SpeechTelegram}
	a.settingsMu.Unlock()
	s.Ready = a.LLM != nil && a.LLM.HasKey()
	return s
}

// SetSpeech changes the speech model ("" turns spoken replies off), the
// voice, and whether Telegram gets voice messages.
func (a *App) SetSpeech(model, voice string, telegram bool) (SpeechSettings, error) {
	model, voice = strings.TrimSpace(model), strings.TrimSpace(voice)
	switch {
	case strings.ContainsAny(model, " \t\r\n") || len(model) > 200:
		return a.Speech(), errors.New("model: that does not look like a model ID (for example mistralai/voxtral-mini-tts-2603)")
	case llm.IsLocal(model):
		return a.Speech(), errors.New("model: spoken replies use an OpenRouter speech model, not a local one")
	case strings.ContainsAny(voice, "\r\n") || len(voice) > 100:
		return a.Speech(), errors.New("voice: pick one from the list")
	case model == "" && telegram:
		telegram = false // nothing to send
	}
	a.settingsMu.Lock()
	if fresh, err := config.LoadSettings(a.dir); err == nil {
		a.settings = fresh
	}
	a.settings.SpeechModel, a.settings.SpeechVoice, a.settings.SpeechTelegram = model, voice, telegram
	err := config.SaveSettings(a.dir, a.settings)
	a.settingsMu.Unlock()
	a.speechCache.clear()
	return a.Speech(), err
}

// SpeechModels lists OpenRouter's text-to-speech models with their voices.
func (a *App) SpeechModels(ctx context.Context) ([]SpeechModel, error) {
	if a.LLM == nil {
		return nil, errors.New("not ready")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	ms, err := a.LLM.ListSpeechModels(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]SpeechModel, 0, len(ms))
	for _, m := range ms {
		v := m.Voices
		if v == nil {
			v = []string{}
		}
		out = append(out, SpeechModel{ID: m.ID, Name: m.Name, Voices: v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// SpeakMessage reads an agent's reply aloud (mp3). The last few are kept
// in memory, so listening again costs nothing.
func (a *App) SpeakMessage(ctx context.Context, messageID string) (SpokenReply, error) {
	if a.Service == nil || a.LLM == nil {
		return SpokenReply{}, errors.New("not ready")
	}
	m, err := a.Service.Message(messageID)
	if err != nil {
		return SpokenReply{}, err
	}
	if m.AuthorType != "agent" {
		return SpokenReply{}, errors.New("only agents' replies are read aloud")
	}
	if b, ok := a.speechCache.get(messageID); ok {
		return SpokenReply{Audio: base64.StdEncoding.EncodeToString(b), Format: "mp3"}, nil
	}
	audio, err := a.speak(ctx, m.Text, "mp3")
	if err != nil {
		return SpokenReply{}, err
	}
	a.speechCache.put(messageID, audio)
	return SpokenReply{Audio: base64.StdEncoding.EncodeToString(audio), Format: "mp3"}, nil
}

// speak reads Markdown text aloud with the Settings model and voice.
func (a *App) speak(ctx context.Context, markdown, format string) ([]byte, error) {
	s := a.Speech()
	if s.Model == "" {
		return nil, errors.New("spoken replies are off: pick a speech model in Settings → Spoken replies")
	}
	return a.LLM.Speak(ctx, s.Model, s.Voice, llm.SpeakableText(markdown), format)
}

// speechCache keeps the last few spoken replies (mp3).
type speechCache struct {
	mu    sync.Mutex
	order []string
	audio map[string][]byte
}

const speechCacheSize = 10

func (c *speechCache) get(id string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b, ok := c.audio[id]
	return b, ok
}

func (c *speechCache) put(id string, b []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.audio == nil {
		c.audio = map[string][]byte{}
	}
	if _, ok := c.audio[id]; !ok {
		c.order = append(c.order, id)
	}
	c.audio[id] = b
	for len(c.order) > speechCacheSize {
		delete(c.audio, c.order[0])
		c.order = c.order[1:]
	}
}

func (c *speechCache) clear() {
	c.mu.Lock()
	c.order, c.audio = nil, nil
	c.mu.Unlock()
}
