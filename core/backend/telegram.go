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

// TelegramGroup reports the Telegram group linked to a channel, or the
// bots that can link one.
func (c *Backend) TelegramGroup(channelID string) (telegram.GroupStatus, error) {
	a, err := c.appCore()
	if err != nil {
		return telegram.GroupStatus{}, err
	}
	return a.TelegramGroup(channelID), nil
}

// LinkTelegramGroup makes a code: send "/link CODE" in a Telegram group
// that has the agent's bot, and the group is linked to the channel.
func (c *Backend) LinkTelegramGroup(channelID, handle string) (telegram.GroupStatus, error) {
	a, err := c.appCore()
	if err != nil {
		return telegram.GroupStatus{}, err
	}
	return a.LinkTelegramGroup(channelID, handle)
}

// UnlinkTelegramGroup forgets a channel's Telegram group.
func (c *Backend) UnlinkTelegramGroup(channelID string) (telegram.GroupStatus, error) {
	a, err := c.appCore()
	if err != nil {
		return telegram.GroupStatus{}, err
	}
	return a.UnlinkTelegramGroup(channelID)
}
