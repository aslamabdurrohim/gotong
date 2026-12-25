package app

import (
	"context"
	"errors"
	"log"
	"os"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/secrets"
	"github.com/aslamabdurrohim/gotong/core/telegram"
)

// telegramStore keeps bot tokens in the keychain and links in settings.json.
type telegramStore struct{ a *App }

func (s telegramStore) Token(handle string) (string, error) {
	t, err := Keychain.Get(config.TelegramTokenSecret(handle))
	if errors.Is(err, secrets.ErrNotFound) {
		return "", nil
	}
	return t, err
}

func (s telegramStore) SetToken(handle, token string) error {
	if token == "" {
		return Keychain.Delete(config.TelegramTokenSecret(handle))
	}
	return Keychain.Set(config.TelegramTokenSecret(handle), token)
}

func (s telegramStore) Links() map[string]telegram.Link {
	s.a.settingsMu.Lock()
	defer s.a.settingsMu.Unlock()
	out := map[string]telegram.Link{}
	for h, l := range s.a.settings.Telegram {
		out[h] = telegram.Link(l)
	}
	return out
}

func (s telegramStore) SetLink(handle string, l *telegram.Link) error {
	a := s.a
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	if fresh, err := config.LoadSettings(a.dir); err == nil {
		a.settings = fresh
	}
	if l == nil {
		delete(a.settings.Telegram, handle)
	} else {
		if a.settings.Telegram == nil {
			a.settings.Telegram = map[string]config.TelegramLink{}
		}
		a.settings.Telegram[handle] = config.TelegramLink(*l)
	}
	return config.SaveSettings(a.dir, a.settings)
}

func (s telegramStore) Groups() map[string]telegram.Group {
	s.a.settingsMu.Lock()
	defer s.a.settingsMu.Unlock()
	out := map[string]telegram.Group{}
	for ch, g := range s.a.settings.TelegramGroups {
		out[ch] = telegram.Group(g)
	}
	return out
}

func (s telegramStore) SetGroup(channelID string, g *telegram.Group) error {
	a := s.a
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	if fresh, err := config.LoadSettings(a.dir); err == nil {
		a.settings = fresh
	}
	if g == nil {
		delete(a.settings.TelegramGroups, channelID)
	} else {
		if a.settings.TelegramGroups == nil {
			a.settings.TelegramGroups = map[string]config.TelegramGroup{}
		}
		a.settings.TelegramGroups[channelID] = config.TelegramGroup(*g)
	}
	return config.SaveSettings(a.dir, a.settings)
}

func newTelegram(a *App) *telegram.Bridge {
	// GOTONG_TELEGRAM_API points the bots at a fake Telegram in tests.
	return &telegram.Bridge{Store: telegramStore{a}, BaseURL: strings.TrimSpace(os.Getenv("GOTONG_TELEGRAM_API")), Dir: a.dir,
		Transcribe: func(ctx context.Context, audio []byte, format string) (string, error) {
			tr, err := a.TranscribeAudio(ctx, audio, format)
			if err == nil {
				log.Printf("telegram: voice note, %.1f s of audio, $%.5f", tr.Seconds, tr.CostUSD)
			}
			return tr.Text, err
		},
		Speak: func(ctx context.Context, markdown string) ([]byte, error) {
			if s := a.Speech(); s.Model == "" || !s.Telegram {
				return nil, nil
			}
			return a.speak(ctx, markdown, "opus") // Ogg/Opus: Telegram's voice message format
		}}
}

// TelegramStatus reports an agent's Telegram bot (never its token).
func (a *App) TelegramStatus(handle string) telegram.Status {
	return a.tg.Status(normHandle(handle))
}

// SetTelegramBot checks a BotFather token and starts the agent's bot.
func (a *App) SetTelegramBot(handle, token string) (telegram.Status, error) {
	return a.tg.SetToken(normHandle(handle), token)
}

// RemoveTelegramBot stops the agent's bot and forgets its token.
func (a *App) RemoveTelegramBot(handle string) (telegram.Status, error) {
	return a.tg.Remove(normHandle(handle))
}

// UnlinkTelegram forgets the Telegram account linked to the agent's bot.
func (a *App) UnlinkTelegram(handle string) (telegram.Status, error) {
	return a.tg.Unlink(normHandle(handle))
}

// TelegramGroup reports the Telegram group linked to a channel.
func (a *App) TelegramGroup(channelID string) telegram.GroupStatus {
	return a.tg.GroupStatus(channelID)
}

// LinkTelegramGroup makes a code that links a group to the channel through
// the agent's bot.
func (a *App) LinkTelegramGroup(channelID, handle string) (telegram.GroupStatus, error) {
	return a.tg.LinkGroup(channelID, normHandle(handle))
}

// UnlinkTelegramGroup forgets the channel's Telegram group.
func (a *App) UnlinkTelegramGroup(channelID string) (telegram.GroupStatus, error) {
	return a.tg.UnlinkGroup(channelID)
}

func normHandle(h string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(h), "@"))
}
