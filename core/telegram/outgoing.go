package telegram

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"
)

// reply sends plain text (it is escaped).
func (b *Bridge) reply(ctx context.Context, bt *bot, chatID int64, text string) {
	if _, err := bt.client.SendMessage(ctx, Send{ChatID: chatID, Text: escape(text)}); err != nil {
		log.Printf("telegram: @%s: %v", bt.handle, err)
	}
}

func escape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

// sendMarkdown sends an agent's text in as many messages as it needs; the
// first one answers replyTo. It returns the IDs of the messages sent.
func (b *Bridge) sendMarkdown(ctx context.Context, bt *bot, chatID int64, prefix, md string, replyTo int) []int {
	var ids []int
	for i, part := range Split(md) {
		text := ToHTML(part)
		if i == 0 && prefix != "" {
			text = prefix + text
		}
		if strings.TrimSpace(text) == "" {
			continue
		}
		s := Send{ChatID: chatID, Text: text}
		if i == 0 {
			s.ReplyTo = replyTo
		}
		m, err := b.sendWithRetry(ctx, bt, s)
		if err != nil {
			log.Printf("telegram: @%s: %v", bt.handle, err)
			continue
		}
		ids = append(ids, m.MessageID)
	}
	return ids
}

// sendWithRetry waits once when Telegram asks to slow down.
func (b *Bridge) sendWithRetry(ctx context.Context, bt *bot, s Send) (Message, error) {
	m, err := bt.client.SendMessage(ctx, s)
	var api *APIError
	if errors.As(err, &api) && api.Code == 429 && api.RetryAfter > 0 && api.RetryAfter <= 30 {
		select {
		case <-ctx.Done():
			return m, ctx.Err()
		case <-time.After(time.Duration(api.RetryAfter) * time.Second):
		}
		m, err = bt.client.SendMessage(ctx, s)
	}
	return m, err
}

func quote(s string) string { return "“" + s + "”" }
