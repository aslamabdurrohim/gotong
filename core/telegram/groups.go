package telegram

// Telegram groups: one group per Gotong channel. You add an agent's bot to
// a group, make it an admin (so it sees every message, not only commands),
// and send /link CODE there. Your messages in the group go to the channel;
// the agents' replies in the channel come back to the group, sent by that
// bot with the agent's @handle on top. Only the Telegram account linked to
// the bot may write to Gotong from the group; other people are ignored.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
)

type groupCode struct {
	channel, handle string
	at              time.Time
}

// GroupStatus is what a channel's Telegram settings show.
type GroupStatus struct {
	Linked  bool     `json:"linked"`
	Bot     string   `json:"bot,omitempty"`     // the agent whose bot is in the group
	BotName string   `json:"botName,omitempty"` // that bot's username
	Title   string   `json:"title,omitempty"`   // the group's name
	Code    string   `json:"code,omitempty"`    // send "/link CODE" in the group
	Bots    []string `json:"bots"`              // agents whose bots can be used (linked to you)
}

// groupKey keeps a group's Reply ↔ thread map apart from the bots' chats.
func groupKey(channelID string) string { return "#" + channelID }

// GroupStatus reports a channel's Telegram group.
func (b *Bridge) GroupStatus(channelID string) GroupStatus {
	st := GroupStatus{Bots: []string{}}
	links := b.Store.Links()
	b.mu.Lock()
	for h := range b.bots {
		if l, ok := links[h]; ok && l.UserID != 0 {
			st.Bots = append(st.Bots, h)
		}
	}
	for code, gc := range b.groupCodes {
		if gc.channel == channelID && time.Since(gc.at) <= codeLife {
			st.Code, st.Bot = code, gc.handle
		}
	}
	b.mu.Unlock()
	slices.Sort(st.Bots)
	if g, ok := b.Store.Groups()[channelID]; ok {
		st.Linked, st.Bot, st.Title, st.Code = true, g.Bot, g.Title, ""
	}
	if st.Bot != "" {
		st.BotName = links[st.Bot].Bot
	}
	return st
}

// LinkGroup makes a code that links a group to the channel when it is sent
// there through the agent's bot.
func (b *Bridge) LinkGroup(channelID, handle string) (GroupStatus, error) {
	svc := b.service()
	if svc == nil {
		return b.GroupStatus(channelID), errors.New("the agents have not started yet")
	}
	ch, ok := findChannel(svc, channelID)
	if !ok {
		return b.GroupStatus(channelID), errors.New("there is no such channel")
	}
	if ch.Kind == store.KindDM {
		return b.GroupStatus(channelID), errors.New("a direct message already has its agent's bot chat")
	}
	l, linked := b.Store.Links()[handle]
	b.mu.Lock()
	_, running := b.bots[handle]
	b.mu.Unlock()
	if !running || !linked || l.UserID == 0 {
		return b.GroupStatus(channelID), fmt.Errorf("@%s has no Telegram bot linked to you. Set it up in the agent editor first", handle)
	}
	b.mu.Lock()
	for code, gc := range b.groupCodes {
		if gc.channel == channelID || time.Since(gc.at) > codeLife {
			delete(b.groupCodes, code)
		}
	}
	b.groupCodes[newLinkCode()] = groupCode{channel: channelID, handle: handle, at: time.Now()}
	b.mu.Unlock()
	return b.GroupStatus(channelID), nil
}

// UnlinkGroup forgets the channel's group; the bot says goodbye there.
func (b *Bridge) UnlinkGroup(channelID string) (GroupStatus, error) {
	g, ok := b.Store.Groups()[channelID]
	b.mu.Lock()
	for code, gc := range b.groupCodes {
		if gc.channel == channelID {
			delete(b.groupCodes, code)
		}
	}
	b.mu.Unlock()
	if !ok {
		return b.GroupStatus(channelID), nil
	}
	if err := b.Store.SetGroup(channelID, nil); err != nil {
		return b.GroupStatus(channelID), err
	}
	if bt, _, has := b.botFor(g.Bot); has {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		b.reply(ctx, bt, g.ChatID, "This group is no longer linked to Gotong.")
		cancel()
	}
	return b.GroupStatus(channelID), nil
}

// groupFor finds the channel linked to a Telegram group.
func (b *Bridge) groupFor(chatID int64) (string, Group, bool) {
	for ch, g := range b.Store.Groups() {
		if g.ChatID == chatID {
			return ch, g, true
		}
	}
	return "", Group{}, false
}

var commandRe = regexp.MustCompile(`^/([a-z]+)(@[A-Za-z0-9_]+)?(\s|$)`)

// command splits "/link@my_bot CODE" into "link" and "CODE". A command
// meant for another bot ("@other_bot") is "".
func command(text, botName string) (string, string) {
	m := commandRe.FindStringSubmatch(text)
	if m == nil {
		return "", ""
	}
	if m[2] != "" && !strings.EqualFold(m[2][1:], botName) {
		return "", ""
	}
	return m[1], strings.TrimSpace(text[len(m[0]):])
}

func (b *Bridge) handleGroup(ctx context.Context, bt *bot, m *Message) {
	if m.MigrateTo != 0 {
		b.groupMoved(m.Chat.ID, m.MigrateTo)
		return
	}
	if m.From == nil || m.From.IsBot {
		return
	}
	l, ok := b.Store.Links()[bt.handle]
	if !ok || l.UserID == 0 || m.From.ID != l.UserID {
		return // only you; the group may have other people in it
	}
	text := strings.TrimSpace(m.Text)
	cmd, arg := command(text, bt.user.Username)
	channel, g, linked := b.groupFor(m.Chat.ID)
	if cmd == "link" {
		b.linkGroup(ctx, bt, m, arg)
		return
	}
	if !linked || g.Bot != bt.handle {
		return // another bot speaks for this group, or it is not linked
	}
	svc := b.service()
	if svc == nil {
		b.reply(ctx, bt, m.Chat.ID, "Gotong is starting. Send it again in a moment.")
		return
	}
	switch cmd {
	case "help", "start":
		b.reply(ctx, bt, m.Chat.ID, groupHelp(b.where(channel)))
		return
	case "stop":
		n := 0
		for _, r := range svc.ActiveRuns(channel) {
			svc.Cancel(r.RunID)
			n++
		}
		if n == 0 {
			b.reply(ctx, bt, m.Chat.ID, "No agent is working here.")
		} else {
			b.reply(ctx, bt, m.Chat.ID, "Stopped.")
		}
		return
	case "":
	default:
		return // other commands (and ones for other bots)
	}
	m.Caption = b.botMentionsToHandles(m.Caption)
	b.post(ctx, bt, svc, channel, groupKey(channel), m, b.botMentionsToHandles(m.Text))
}

func (b *Bridge) linkGroup(ctx context.Context, bt *bot, m *Message, code string) {
	code = strings.ToUpper(strings.TrimSpace(code))
	b.mu.Lock()
	gc, ok := b.groupCodes[code]
	ok = ok && code != "" && gc.handle == bt.handle && time.Since(gc.at) <= codeLife
	if ok {
		delete(b.groupCodes, code)
	}
	b.mu.Unlock()
	if !ok {
		b.reply(ctx, bt, m.Chat.ID, "That code doesn't work with this bot. Get a new one in Gotong: the channel's settings → Telegram group.")
		return
	}
	// One group per channel, and one channel per group.
	for ch, g := range b.Store.Groups() {
		if ch != gc.channel && g.ChatID == m.Chat.ID {
			_ = b.Store.SetGroup(ch, nil)
		}
	}
	g := &Group{Bot: bt.handle, ChatID: m.Chat.ID, Title: m.Chat.Title}
	if err := b.Store.SetGroup(gc.channel, g); err != nil {
		b.reply(ctx, bt, m.Chat.ID, "Could not save the link: "+err.Error())
		return
	}
	log.Printf("telegram: group %q is linked to channel %s through @%s's bot", m.Chat.Title, gc.channel, bt.handle)
	// The bot's agent speaks in the group, so it is a member of the channel.
	if svc := b.service(); svc != nil {
		if _, err := svc.AddChannelMembers(gc.channel, bt.handle); err != nil {
			log.Printf("telegram: could not add @%s to the channel: %v", bt.handle, err)
		}
	}
	b.reply(ctx, bt, m.Chat.ID, "Linked to"+b.where(gc.channel)+".\n\n"+groupHelp(b.where(gc.channel)))
}

// groupMoved follows a group that Telegram turned into a supergroup.
func (b *Bridge) groupMoved(oldID, newID int64) {
	if ch, g, ok := b.groupFor(oldID); ok {
		g.ChatID = newID
		if err := b.Store.SetGroup(ch, &g); err != nil {
			log.Printf("telegram: could not follow the group to its new ID: %v", err)
		}
	}
}

// botMentionsToHandles turns "@coder_bot" into "@coder" for every agent's
// bot, so Telegram mentions pick the agent in Gotong.
func (b *Bridge) botMentionsToHandles(text string) string {
	if !strings.Contains(text, "@") {
		return text
	}
	for h, l := range b.Store.Links() {
		if l.Bot == "" {
			continue
		}
		re := regexp.MustCompile(`(?i)@` + regexp.QuoteMeta(l.Bot) + `\b`)
		text = re.ReplaceAllString(text, "@"+h)
	}
	return text
}

// toGroup sends an agent's finished reply in a channel to the channel's
// group, if it has one.
func (b *Bridge) toGroup(ctx context.Context, channel string, m *service.Message, end service.RunEnd) {
	g, ok := b.Store.Groups()[channel]
	if !ok {
		return
	}
	b.mu.Lock()
	bt := b.bots[g.Bot]
	b.mu.Unlock()
	if bt == nil {
		return
	}
	text := m.Text
	if end.Status == "failed" && end.Error != "" && text == "(failed)" {
		text = "(failed: " + end.Error + ")"
	}
	if len(m.Files) > 0 {
		var names []string
		for _, f := range m.Files {
			names = append(names, f.Name)
		}
		text += "\n\n(Files in Gotong: " + strings.Join(names, ", ") + ")"
	}
	if m.Limit != "" {
		text += "\n\n(Stopped at its " + m.Limit + " limit. Open Gotong to continue.)"
	}
	root := m.ThreadRootID
	if root == "" {
		root = m.ID
	}
	replyTo := 0
	if m.ThreadRootID != "" {
		replyTo = b.threads.tg(groupKey(channel), m.ThreadRootID)
	}
	for _, id := range b.sendMarkdown(ctx, bt, g.ChatID, "<b>@"+escape(m.Author)+"</b>\n", text, replyTo) {
		b.threads.add(groupKey(channel), id, root)
	}
}

func findChannel(svc *service.Service, id string) (service.Channel, bool) {
	chs, _ := svc.Channels()
	for _, c := range chs {
		if c.ID == id {
			return c, true
		}
	}
	return service.Channel{}, false
}

func groupHelp(where string) string {
	return "Messages here go to Gotong" + where + ". Mention an agent (its bot or @handle) to ask it; replies come back here. Reply to a message to continue its thread. Voice notes, photos and files work too.\n/stop stops the agents working here."
}
