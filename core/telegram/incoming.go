package telegram

import (
	"context"
	"encoding/base64"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/service"
)

// poll asks Telegram for new messages until the bot stops. Errors wait a
// little longer each time (up to a minute), so a lost connection costs
// nothing.
func (b *Bridge) poll(ctx context.Context, bt *bot) {
	_ = bt.client.DeleteWebhook(ctx) // getUpdates doesn't work while a webhook is set
	var offset int64
	wait := 2 * time.Second
	for ctx.Err() == nil {
		ups, err := bt.client.GetUpdates(ctx, offset, 50)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			msg := err.Error()
			var api *APIError
			if errors.As(err, &api) {
				switch api.Code {
				case 409:
					msg = "another program is reading this bot's messages. Stop it, or make a new bot for Gotong"
				case 401, 404:
					msg = "Telegram doesn't accept the token any more. Set a new one"
				}
			}
			bt.mu.Lock()
			bt.err, bt.online = msg, false
			bt.mu.Unlock()
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			if wait *= 2; wait > time.Minute {
				wait = time.Minute
			}
			continue
		}
		wait = 2 * time.Second
		bt.mu.Lock()
		bt.err, bt.online = "", true
		bt.mu.Unlock()
		for _, u := range ups {
			offset = u.UpdateID + 1
			b.handleUpdate(ctx, bt, u)
		}
	}
}

func (b *Bridge) handleUpdate(ctx context.Context, bt *bot, u Update) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("telegram: @%s: %v", bt.handle, r)
		}
	}()
	if q := u.CallbackQuery; q != nil {
		b.handleButton(ctx, bt, q)
		return
	}
	m := u.Message
	if m != nil && (m.Chat.Type == "group" || m.Chat.Type == "supergroup") {
		b.handleGroup(ctx, bt, m)
		return
	}
	if m == nil || m.From == nil || m.Chat.Type != "private" || m.From.IsBot {
		return
	}
	l, hasLink := b.Store.Links()[bt.handle]
	if !hasLink || l.UserID == 0 {
		b.tryLink(ctx, bt, m)
		return
	}
	if m.From.ID != l.UserID {
		b.refuse(ctx, bt, m.Chat.ID)
		return
	}
	text := strings.TrimSpace(m.Text)
	switch {
	case text == "/start" || strings.HasPrefix(text, "/start ") || text == "/help":
		b.reply(ctx, bt, m.Chat.ID, helpText(bt.handle))
		return
	case text == "/stop":
		b.stopRuns(ctx, bt, m.Chat.ID)
		return
	}
	svc := b.service()
	if svc == nil {
		b.reply(ctx, bt, m.Chat.ID, "Gotong is starting. Send it again in a moment.")
		return
	}
	b.post(ctx, bt, svc, service.DMChannelID(bt.handle), bt.handle, m, m.Text)
}

// post sends a Telegram message (text, voice note, photo or file) to a
// Gotong channel. threadKey keeps the chat's Reply ↔ thread map.
func (b *Bridge) post(ctx context.Context, bt *bot, svc *service.Service, channel, threadKey string, m *Message, text string) {
	root := ""
	if m.ReplyTo != nil {
		root = b.threads.root(threadKey, m.ReplyTo.MessageID)
	}
	var res service.SendResult
	var err error
	if m.Voice != nil {
		words, verr := b.hear(ctx, bt, m)
		if verr != nil {
			b.reply(ctx, bt, m.Chat.ID, "Voice note not sent: "+verr.Error())
			return
		}
		b.reply(ctx, bt, m.Chat.ID, "🎤 Heard: "+words)
		res, err = svc.Send(channel, root, words)
	} else if m.Photo != nil || m.Document != nil {
		res, err = b.sendFile(ctx, bt, svc, channel, root, m)
	} else if strings.TrimSpace(text) != "" {
		res, err = svc.Send(channel, root, text)
	} else {
		b.reply(ctx, bt, m.Chat.ID, "Gotong takes text, voice notes, photos and files.")
		return
	}
	if err != nil {
		b.reply(ctx, bt, m.Chat.ID, "Not sent: "+err.Error())
		return
	}
	r := res.Message.ThreadRootID
	if r == "" {
		r = res.Message.ID
	}
	b.threads.add(threadKey, m.MessageID, r)
}

func (b *Bridge) sendFile(ctx context.Context, bt *bot, svc *service.Service, channel, root string, m *Message) (service.SendResult, error) {
	var id, name string
	var size int64
	if m.Document != nil {
		id, name, size = m.Document.FileID, m.Document.FileName, m.Document.FileSize
		if name == "" {
			name = "file"
		}
	} else {
		p := m.Photo[len(m.Photo)-1] // the biggest size
		id, size = p.FileID, p.FileSize
		name = "photo-" + time.Unix(m.Date, 0).Format("2006-01-02-150405") + ".jpg"
	}
	if size > MaxDownload {
		return service.SendResult{}, errors.New("the file is bigger than 20 MB, the most a Telegram bot can download")
	}
	data, err := bt.client.Download(ctx, id)
	if err != nil {
		return service.SendResult{}, err
	}
	f, err := svc.UploadFile(name, base64.StdEncoding.EncodeToString(data))
	if err != nil {
		return service.SendResult{}, err
	}
	return svc.SendFiles(channel, root, m.Caption, []string{f.ID})
}

// hear turns a voice note into text with Gotong's speech-to-text model.
func (b *Bridge) hear(ctx context.Context, bt *bot, m *Message) (string, error) {
	if b.Transcribe == nil {
		return "", errors.New("this Gotong can't turn voice into text")
	}
	if m.Voice.FileSize > MaxDownload {
		return "", errors.New("the voice note is bigger than 20 MB, the most a Telegram bot can download")
	}
	_ = bt.client.Typing(ctx, m.Chat.ID)
	data, err := bt.client.Download(ctx, m.Voice.FileID)
	if err != nil {
		return "", err
	}
	words, err := b.Transcribe(ctx, data, voiceFormat(m.Voice.MimeType))
	if err != nil {
		return "", err
	}
	words = strings.TrimSpace(words)
	if words == "" {
		return "", errors.New("no words were heard in the recording")
	}
	return words, nil
}

// voiceFormat is the speech-to-text format name for a voice note's type.
func voiceFormat(mime string) string {
	switch strings.ToLower(strings.TrimSpace(strings.Split(mime, ";")[0])) {
	case "audio/mpeg", "audio/mp3":
		return "mp3"
	case "audio/mp4", "audio/m4a", "audio/x-m4a":
		return "m4a"
	case "audio/wav", "audio/x-wav":
		return "wav"
	default:
		return "ogg" // what Telegram records
	}
}

// tryLink links the account that sends the bot's current code.
func (b *Bridge) tryLink(ctx context.Context, bt *bot, m *Message) {
	code := strings.ToUpper(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(m.Text), "/start")))
	bt.mu.Lock()
	ok := code != "" && bt.code != "" && code == bt.code && time.Since(bt.codeAt) <= codeLife
	if ok {
		bt.code = "" // a code links once
	}
	bt.mu.Unlock()
	if !ok {
		b.refuse(ctx, bt, m.Chat.ID)
		return
	}
	l := &Link{Bot: bt.user.Username, UserID: m.From.ID, ChatID: m.Chat.ID, Name: m.From.Name()}
	if err := b.Store.SetLink(bt.handle, l); err != nil {
		b.reply(ctx, bt, m.Chat.ID, "Could not save the link: "+err.Error())
		return
	}
	log.Printf("telegram: @%s's bot is linked to %s", bt.handle, l.Name)
	b.reply(ctx, bt, m.Chat.ID, "Linked. This chat is your direct message with @"+bt.handle+" in Gotong.\n\n"+helpText(bt.handle))
}

// refuse tells a stranger (or you, before linking) once an hour that the
// bot is private.
func (b *Bridge) refuse(ctx context.Context, bt *bot, chatID int64) {
	bt.mu.Lock()
	last, seen := bt.refused[chatID]
	if seen && time.Since(last) < time.Hour {
		bt.mu.Unlock()
		return
	}
	bt.refused[chatID] = time.Now()
	bt.mu.Unlock()
	b.reply(ctx, bt, chatID, "This is a private Gotong bot. To link it, open Gotong → Agents → @"+bt.handle+" → Telegram, and send the code shown there.")
}

func helpText(handle string) string {
	return "Write here to talk to @" + handle + ". Reply to a message to continue its thread. Voice notes are turned into text; photos and files (up to 20 MB) are sent too.\n/stop stops @" + handle + " when it is working."
}

func (b *Bridge) stopRuns(ctx context.Context, bt *bot, chatID int64) {
	svc := b.service()
	n := 0
	if svc != nil {
		for _, r := range svc.ActiveRuns("") {
			if r.Agent == bt.handle {
				svc.Cancel(r.RunID)
				n++
			}
		}
	}
	if n == 0 {
		b.reply(ctx, bt, chatID, "@"+bt.handle+" is not working on anything.")
		return
	}
	b.reply(ctx, bt, chatID, "Stopped.")
}

func (b *Bridge) handleButton(ctx context.Context, bt *bot, q *CallbackQuery) {
	l, ok := b.Store.Links()[bt.handle]
	if !ok || q.From.ID != l.UserID {
		_ = bt.client.AnswerCallback(ctx, q.ID, "This is not your bot.")
		return
	}
	if runID, ok := strings.CutPrefix(q.Data, "dg:"); ok {
		b.diagnose(ctx, bt, q, runID, l.ChatID)
		return
	}
	id, allow, found := strings.Cut(strings.TrimPrefix(q.Data, "ap:"), ":")
	svc := b.service()
	if !strings.HasPrefix(q.Data, "ap:") || !found || svc == nil {
		_ = bt.client.AnswerCallback(ctx, q.ID, "")
		return
	}
	yes := allow == "1"
	// Take the card first, so the approval-done event doesn't also edit it.
	b.mu.Lock()
	sa, had := b.approvals[id]
	delete(b.approvals, id)
	b.mu.Unlock()
	if err := svc.ResolveApproval(id, yes, false); err != nil {
		_ = bt.client.AnswerCallback(ctx, q.ID, "Already answered.")
		if had {
			_ = bt.client.EditText(ctx, sa.chatID, sa.msgID, sa.text+"\n\n<b>Already answered.</b>")
		}
		return
	}
	note := "Denied"
	if yes {
		note = "Allowed"
	}
	_ = bt.client.AnswerCallback(ctx, q.ID, note+".")
	if had {
		_ = bt.client.EditText(ctx, sa.chatID, sa.msgID, sa.text+"\n\n<b>"+note+".</b>")
	}
}
