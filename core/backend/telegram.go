package backend

import "github.com/aslamabdurrohim/gotong/core/telegram"

// TelegramStatus reports an agent's Telegram bot: its name, the linked
// account or the code to link one, and the last problem. Never the token.
func (c *Backend) TelegramStatus(handle string) (telegram.Status, error) {
	a, err := c.appCore()
	if err != nil {
		return telegram.Status{}, err
	}
	return a.TelegramStatus(handle), nil
}

// SetTelegramBot gives an agent a Telegram bot (a token from BotFather).
// The token is checked with Telegram, kept as a secret and never sent back.
func (c *Backend) SetTelegramBot(handle, token string) (telegram.Status, error) {
	a, err := c.appCore()
	if err != nil {
		return telegram.Status{}, err
	}
	return a.SetTelegramBot(handle, token)
}

// RemoveTelegramBot stops an agent's bot and forgets its token and link.
func (c *Backend) RemoveTelegramBot(handle string) (telegram.Status, error) {
	a, err := c.appCore()
	if err != nil {
		return telegram.Status{}, err
	}
	return a.RemoveTelegramBot(handle)
}

// UnlinkTelegram forgets the Telegram account linked to an agent's bot.
func (c *Backend) UnlinkTelegram(handle string) (telegram.Status, error) {
	a, err := c.appCore()
	if err != nil {
		return telegram.Status{}, err
	}
	return a.UnlinkTelegram(handle)
}
