package service

// Telegram shows at most 4,096 characters in one message. Gotong's bridge
// splits a longer reply into parts, but on a phone a short reply, or one
// with the main point first, reads much better. So an agent whose reply can
// reach Telegram is told about it.

// TelegramCheck reports whether an agent's reply in a channel can be read
// in Telegram: its bot's chat (its DM, scheduled tasks, replies that
// mention @you) or the channel's linked group.
type TelegramCheck func(handle, channelID string) bool

// SetTelegramCheck sets how the service learns which replies can reach
// Telegram (nil = none).
func (s *Service) SetTelegramCheck(f TelegramCheck) {
	s.mu.Lock()
	s.telegramCheck = f
	s.mu.Unlock()
}

func (s *Service) telegramHint(handle, channelID string) string {
	s.mu.Lock()
	f := s.telegramCheck
	s.mu.Unlock()
	if f == nil || !f(handle, channelID) {
		return ""
	}
	return telegramHintText
}

const telegramHintText = "\n\nThe user may read your reply here in Telegram on their phone (in your Telegram chat, " +
	"or in the Telegram group linked to this channel; replies that mention @you are sent there too). Telegram shows at " +
	"most 4,096 characters in one message, so Gotong splits a longer reply into several messages at line breaks " +
	"(about 3,300 characters each). Keep replies short when you can. When a reply must be long, put the main point, " +
	"or your question for the user, in the first lines, and use short paragraphs or headings so each part reads well " +
	"on its own."
