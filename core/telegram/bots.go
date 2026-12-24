package telegram

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
)

// codeLife is how long a link code works.
const codeLife = 30 * time.Minute

func (b *Bridge) client(token string) *Client {
	return &Client{Token: token, BaseURL: b.BaseURL}
}

// SetToken checks a bot token with Telegram, saves it for the agent and
// starts the bot. A new bot must be linked again (a new code).
func (b *Bridge) SetToken(handle, token string) (Status, error) {
	token = strings.TrimSpace(token)
	if !validToken(token) {
		return b.Status(handle), errors.New("token: copy the whole token from BotFather; it looks like 123456789:ABCdef…")
	}
	svc := b.service()
	if svc == nil {
		return b.Status(handle), errors.New("the agents have not started yet")
	}
	if _, ok := svc.Agent(handle); !ok {
		return b.Status(handle), fmt.Errorf("there is no agent @%s", handle)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	me, err := b.client(token).GetMe(ctx)
	if err != nil {
		var api *APIError
		if errors.As(err, &api) && (api.Code == 401 || api.Code == 404) {
			return b.Status(handle), errors.New("token: Telegram doesn't know this token. Copy it again from BotFather (/mybots → your bot → API Token)")
		}
		return b.Status(handle), fmt.Errorf("could not reach Telegram: %v", err)
	}
	for h, l := range b.Store.Links() {
		if h != handle && strings.EqualFold(l.Bot, me.Username) {
			return b.Status(handle), fmt.Errorf("token: @%s already uses this bot. Make a new bot for each agent in BotFather", h)
		}
	}
	old := b.Store.Links()[handle]
	if err := b.Store.SetToken(handle, token); err != nil {
		return b.Status(handle), err
	}
	if !strings.EqualFold(old.Bot, me.Username) {
		// Another bot: its chat is new, so link again.
		if err := b.Store.SetLink(handle, &Link{Bot: me.Username}); err != nil {
			return b.Status(handle), err
		}
	}
	if err := b.startBot(handle, token, true); err != nil {
		return b.Status(handle), err
	}
	return b.Status(handle), nil
}

// Remove stops an agent's bot and forgets its token and link.
func (b *Bridge) Remove(handle string) (Status, error) {
	b.stopBot(handle)
	err := errors.Join(b.Store.SetToken(handle, ""), b.Store.SetLink(handle, nil))
	return b.Status(handle), err
}

// Unlink forgets the linked Telegram account; a new code links one again.
func (b *Bridge) Unlink(handle string) (Status, error) {
	l, ok := b.Store.Links()[handle]
	if !ok {
		return b.Status(handle), errors.New("this agent has no Telegram bot")
	}
	err := b.Store.SetLink(handle, &Link{Bot: l.Bot})
	b.mu.Lock()
	if bt := b.bots[handle]; bt != nil {
		bt.newCode()
	}
	b.mu.Unlock()
	return b.Status(handle), err
}

// Status reports an agent's bot.
func (b *Bridge) Status(handle string) Status {
	l, hasLink := b.Store.Links()[handle]
	b.mu.Lock()
	bt := b.bots[handle]
	b.mu.Unlock()
	if bt == nil {
		if hasLink && l.Bot != "" {
			return Status{Bot: l.Bot, Linked: l.UserID != 0, Name: l.Name, Error: "the bot is not running"}
		}
		return Status{}
	}
	bt.mu.Lock()
	defer bt.mu.Unlock()
	st := Status{Bot: bt.user.Username, Error: bt.err, Online: bt.online}
	if hasLink && l.UserID != 0 {
		st.Linked, st.Name = true, l.Name
		return st
	}
	if bt.code == "" || time.Since(bt.codeAt) > codeLife {
		bt.newCodeLocked()
	}
	st.Code = bt.code
	st.Link = "https://t.me/" + bt.user.Username + "?start=" + bt.code
	return st
}

func (bt *bot) newCode() {
	bt.mu.Lock()
	bt.newCodeLocked()
	bt.mu.Unlock()
}

func (bt *bot) newCodeLocked() {
	bt.code, bt.codeAt = newLinkCode(), time.Now()
}

// newLinkCode is 8 random letters and digits that are easy to read.
func newLinkCode() string {
	const letters = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	var sb strings.Builder
	for i := 0; i < 8; i++ {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(letters))))
		sb.WriteByte(letters[n.Int64()])
	}
	return sb.String()
}

func validToken(t string) bool {
	i := strings.IndexByte(t, ':')
	if i < 1 || len(t) > 200 || len(t)-i < 20 {
		return false
	}
	for _, r := range t[:i] {
		if r < '0' || r > '9' {
			return false
		}
	}
	for _, r := range t[i+1:] {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

func (b *Bridge) startBot(handle, token string, checked bool) error {
	b.mu.Lock()
	b.init()
	ctx := b.ctx
	b.mu.Unlock()
	if ctx == nil {
		return errors.New("telegram is not started")
	}
	c := b.client(token)
	bt := &bot{handle: handle, client: c, refused: map[int64]time.Time{}}
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	me, err := c.GetMe(cctx)
	cancel()
	if err != nil && checked {
		return err
	}
	if err != nil {
		// Offline at start: keep trying in the loop.
		bt.err = "could not reach Telegram: " + err.Error()
		if l, ok := b.Store.Links()[handle]; ok {
			me.Username = l.Bot
		}
	} else {
		bt.online = true
	}
	bt.user = me
	b.stopBot(handle)
	bctx, bcancel := context.WithCancel(ctx)
	bt.cancel = bcancel
	b.mu.Lock()
	b.bots[handle] = bt
	b.mu.Unlock()
	go b.poll(bctx, bt)
	return nil
}

func (b *Bridge) stopBot(handle string) {
	b.mu.Lock()
	bt := b.bots[handle]
	delete(b.bots, handle)
	b.mu.Unlock()
	if bt != nil {
		bt.mu.Lock()
		bt.stopping = true
		bt.mu.Unlock()
		bt.cancel()
	}
}

func (b *Bridge) botFor(handle string) (*bot, Link, bool) {
	b.mu.Lock()
	bt := b.bots[handle]
	b.mu.Unlock()
	if bt == nil {
		return nil, Link{}, false
	}
	l, ok := b.Store.Links()[handle]
	return bt, l, ok && l.ChatID != 0
}
