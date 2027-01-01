package telegram

import (
	"context"
	"log"
	"strings"
	"time"
	"unicode"

	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// Emitter passes every event on to next, and sends the ones a linked bot
// should tell you about to Telegram (in the background, in order).
func (b *Bridge) Emitter(next service.Emitter) service.Emitter {
	b.mu.Lock()
	b.init()
	b.mu.Unlock()
	return service.EmitterFunc(func(name string, data any) {
		next.Emit(name, data)
		switch name {
		case service.EvRunStart, service.EvRunEnd, service.EvAsks, service.EvApproval,
			service.EvApprovalDone, service.EvMessage, service.EvAgents, service.EvNotice:
			select {
			case b.events <- event{name, data}:
			default:
				log.Printf("telegram: too many events at once; %s was not sent", name)
			}
		}
	})
}

func (b *Bridge) handleEvents() {
	b.mu.Lock()
	ctx := b.ctx
	b.mu.Unlock()
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-b.events:
			func() {
				defer func() {
					if r := recover(); r != nil {
						log.Printf("telegram: %v", r)
					}
				}()
				b.handleEvent(ctx, ev)
			}()
		}
	}
}

func (b *Bridge) handleEvent(ctx context.Context, ev event) {
	switch ev.name {
	case service.EvRunStart:
		rs, _ := ev.data.(service.RunStart)
		b.mu.Lock()
		b.runs[rs.RunID] = rs
		// A scheduled task posts its message, then its agent starts at
		// once: events come in that order.
		if mark, ok := b.routines[rs.ChannelID]; ok && rs.Hop == 0 {
			delete(b.routines, rs.ChannelID)
			if time.Since(mark.at) < time.Minute {
				b.routineRuns[rs.RunID] = mark.name
			}
		}
		b.mu.Unlock()
		if bt, l, ok := b.botFor(rs.Agent); ok && rs.ChannelID == service.DMChannelID(rs.Agent) {
			_ = bt.client.Typing(ctx, l.ChatID)
		}
	case service.EvRunEnd:
		b.runEnded(ctx, ev.data.(service.RunEnd))
	case service.EvMessage:
		m, _ := ev.data.(service.Message)
		if m.AuthorType == "routine" {
			b.mu.Lock()
			b.routines[m.ChannelID] = routineMark{name: m.Author, at: time.Now()}
			b.mu.Unlock()
		}
	case service.EvAsks:
		asks, _ := ev.data.([]store.Ask)
		b.newAsks(ctx, asks)
	case service.EvApproval:
		b.approvalAsked(ctx, ev.data.(service.ApprovalRequest))
	case service.EvApprovalDone:
		d, _ := ev.data.(service.ApprovalDone)
		b.mu.Lock()
		sa, had := b.approvals[d.ID]
		delete(b.approvals, d.ID)
		b.mu.Unlock()
		if had {
			if bt, _, ok := b.botFor(sa.handle); ok {
				_ = bt.client.EditText(ctx, sa.chatID, sa.msgID, sa.text+"\n\n<b>"+approvalNote(d)+"</b>")
			}
		}
	case service.EvAgents:
		b.agentsChanged()
	case service.EvNotice:
		if m, ok := ev.data.(service.Message); ok && m.NotMember != nil {
			b.notMemberToGroup(ctx, m)
		}
	}
}

func (b *Bridge) runEnded(ctx context.Context, end service.RunEnd) {
	b.mu.Lock()
	rs, known := b.runs[end.RunID]
	routine, fromRoutine := b.routineRuns[end.RunID]
	delete(b.runs, end.RunID)
	delete(b.routineRuns, end.RunID)
	b.mu.Unlock()
	m := end.Message
	handle, channel := rs.Agent, rs.ChannelID
	if m != nil {
		handle, channel = m.Author, m.ChannelID
	}
	if handle == "" {
		return
	}
	if m != nil && m.AuthorType == "agent" && channel != service.DMChannelID(handle) {
		b.toGroup(ctx, channel, m, end)
	}
	bt, l, ok := b.botFor(handle)
	if !ok {
		return
	}
	dm := channel == service.DMChannelID(handle)
	if m == nil || m.AuthorType != "agent" {
		if known && dm && end.Status == "failed" && end.Error != "" {
			b.reportFailure(ctx, bt, l.ChatID, handle, end)
		}
		return
	}
	prefix := ""
	if fromRoutine {
		prefix = "<b>Scheduled task " + escape(quote(routine)) + escape(b.where(channel)) + "</b>\n\n"
	} else if !dm {
		return // channel replies go to the channel's group (toGroup), not the agent's chat
	}
	failed := dm && !fromRoutine && end.Status == "failed" && end.Error != ""
	if failed && m.Text == "(failed)" {
		b.reportFailure(ctx, bt, l.ChatID, handle, end) // the error says more than "(failed)"
		return
	}
	text := m.Text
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
	if dm && m.ThreadRootID != "" {
		replyTo = b.threads.tg(handle, m.ThreadRootID)
	}
	ids := b.sendMarkdown(ctx, bt, l.ChatID, prefix, text, replyTo)
	for _, id := range ids {
		if dm {
			b.threads.add(handle, id, root)
		}
	}
	if dm && !failed && b.Speak != nil && len(ids) > 0 {
		b.sendSpoken(ctx, bt, l.ChatID, m.Text, ids[0])
	}
	if failed {
		b.reportFailure(ctx, bt, l.ChatID, handle, end)
	}
}

func (b *Bridge) where(channelID string) string {
	svc := b.service()
	if svc == nil {
		return ""
	}
	chs, _ := svc.Channels()
	for _, c := range chs {
		if c.ID == channelID {
			if c.Kind == store.KindDM {
				return " (direct message with @" + c.DMAgent + ")"
			}
			return " in " + channelTag(c.Name)
		}
	}
	return ""
}

func (b *Bridge) newAsks(ctx context.Context, asks []store.Ask) {
	b.mu.Lock()
	var fresh []store.Ask
	open := map[string]bool{}
	for _, k := range asks {
		open[k.ID] = true
		if !b.asks[k.ID] {
			b.asks[k.ID] = true
			fresh = append(fresh, k)
		}
	}
	for id := range b.asks {
		if !open[id] {
			delete(b.asks, id)
		}
	}
	b.mu.Unlock()
	for _, k := range fresh {
		if k.ChannelID == service.DMChannelID(k.Agent) {
			continue // the reply itself comes to this chat
		}
		bt, l, ok := b.botFor(k.Agent)
		if !ok {
			continue
		}
		text := strings.TrimSpace(strings.ReplaceAll(b.askText(k), "@you", ""))
		b.sendMarkdown(ctx, bt, l.ChatID, "<b>Needs you"+escape(b.where(k.ChannelID))+"</b>\n\n", text+"\n\n_Answer it in Gotong._", 0)
	}
}

// notMemberToGroup tells the channel's Telegram group that a mentioned
// agent is not in the channel (Add to channel is in the app).
func (b *Bridge) notMemberToGroup(ctx context.Context, m service.Message) {
	g, ok := b.Store.Groups()[m.ChannelID]
	if !ok {
		return
	}
	b.mu.Lock()
	bt := b.bots[g.Bot]
	b.mu.Unlock()
	if bt != nil {
		b.reply(ctx, bt, g.ChatID, m.Text)
	}
}

// askText is the whole reply behind an ask: the ask itself keeps only the
// first 200 characters, for the Needs you list. Long text is sent as several
// messages (sendMarkdown). A reminder has no reply behind it.
func (b *Bridge) askText(k store.Ask) string {
	if svc := b.service(); svc != nil {
		if m, err := svc.Message(k.ID); err == nil && m.AuthorType == "agent" && strings.TrimSpace(m.Text) != "" {
			return m.Text
		}
	}
	return k.Text
}

// CanReach reports whether an agent's reply in a channel can be read in
// Telegram: the agent's bot is linked to a chat (its DM, scheduled tasks
// and replies that mention @you go there), or the channel has a group.
func (b *Bridge) CanReach(handle, channelID string) bool {
	if _, ok := b.Store.Groups()[channelID]; ok {
		return true
	}
	_, _, ok := b.botFor(handle)
	return ok
}

// agentsChanged stops the bots of deleted agents and forgets them.
func (b *Bridge) agentsChanged() {
	svc := b.service()
	if svc == nil {
		return
	}
	b.mu.Lock()
	var gone []string
	for h := range b.bots {
		if _, ok := svc.Agent(h); !ok {
			gone = append(gone, h)
		}
	}
	b.mu.Unlock()
	for _, h := range gone {
		_, _ = b.Remove(h)
	}
}

// channelTag is "#name" for a channel. Telegram turns "#word" into a hashtag
// that stops at the first character that isn't a letter, digit or "_", so
// "#about-me" would link only "#about". For such names an invisible word
// joiner after "#" keeps Telegram from making a (broken) hashtag.
func channelTag(name string) string {
	for _, r := range name {
		if !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_') {
			return "#\u2060" + name
		}
	}
	return "#" + name
}

// sendSpoken sends a reply read aloud as a voice message under it. A
// failure is only logged: the text is already there.
func (b *Bridge) sendSpoken(ctx context.Context, bt *bot, chatID int64, markdown string, replyTo int) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	audio, err := b.Speak(ctx, markdown)
	if err != nil {
		log.Printf("telegram: @%s: spoken reply: %v", bt.handle, err)
		return
	}
	if len(audio) == 0 {
		return // spoken replies are off for Telegram
	}
	if err := bt.client.SendVoice(ctx, chatID, audio, replyTo); err != nil {
		log.Printf("telegram: @%s: voice message: %v", bt.handle, err)
	}
}
