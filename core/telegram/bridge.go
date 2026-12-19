package telegram

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// Link is the Telegram account a bot answers: only this account's private
// chat reaches the agent. Kept in settings.json, never the token.
type Link struct {
	Bot    string `json:"bot"` // the bot's username, without @
	UserID int64  `json:"userId,omitempty"`
	ChatID int64  `json:"chatId,omitempty"`
	Name   string `json:"name,omitempty"` // your Telegram @username or first name
}

// Store keeps the bots' tokens (secret) and links.
type Store interface {
	Token(handle string) (string, error) // "" when none
	SetToken(handle, token string) error // "" deletes
	Links() map[string]Link
	SetLink(handle string, l *Link) error // nil removes
}

// Status is what the agent editor shows. Never the token.
type Status struct {
	Bot    string `json:"bot,omitempty"`    // the bot's username, when a token is set
	Linked bool   `json:"linked"`           // your Telegram account is linked
	Name   string `json:"name,omitempty"`   // that account
	Code   string `json:"code,omitempty"`   // send this to the bot to link it
	Link   string `json:"link,omitempty"`   // t.me link that sends the code
	Error  string `json:"error,omitempty"`  // the last problem talking to Telegram
	Online bool   `json:"online,omitempty"` // the last request to Telegram worked
}

// codeLife is how long a link code works.
const codeLife = 30 * time.Minute

// Bridge runs one bot per agent that has a token.
type Bridge struct {
	Store   Store
	BaseURL string // Telegram's API (DefaultAPI when empty)
	Dir     string // data folder, for the thread file

	svcMu sync.Mutex
	svc   *service.Service

	mu      sync.Mutex
	bots    map[string]*bot
	threads *threads
	ctx     context.Context
	stop    context.CancelFunc

	events chan event
	// runs: run ID → where it runs (from run:start), to report failures.
	runs map[string]service.RunStart
	// routines: channel → a scheduled task that just posted there; the
	// next run that starts in that channel is its run (routineRuns).
	routines    map[string]routineMark
	routineRuns map[string]string // run ID → scheduled task name
	asks        map[string]bool   // asks already sent
	// approvals: approval ID → the Telegram message with its buttons.
	approvals map[string]sentApproval
	// failed: run ID → the error, for its Diagnose button (newest few).
	failed     map[string]failedRun
	failedRuns []string
}

type failedRun struct {
	handle, err string
}

type bot struct {
	handle string
	client *Client
	user   User // the bot itself
	cancel context.CancelFunc

	mu       sync.Mutex
	code     string
	codeAt   time.Time
	err      string
	online   bool
	refused  map[int64]time.Time // chats told "this bot is private", when
	stopping bool
}

type routineMark struct {
	name string
	at   time.Time
}

type sentApproval struct {
	handle string
	chatID int64
	msgID  int
	text   string
}

type event struct {
	name string
	data any
}

// Attach sets the service the bridge sends messages to.
func (b *Bridge) Attach(svc *service.Service) {
	b.svcMu.Lock()
	b.svc = svc
	b.svcMu.Unlock()
}

func (b *Bridge) service() *service.Service {
	b.svcMu.Lock()
	defer b.svcMu.Unlock()
	return b.svc
}

func (b *Bridge) init() {
	if b.bots == nil {
		b.bots = map[string]*bot{}
		b.runs = map[string]service.RunStart{}
		b.routines = map[string]routineMark{}
		b.routineRuns = map[string]string{}
		b.asks = map[string]bool{}
		b.failed = map[string]failedRun{}
		b.approvals = map[string]sentApproval{}
		b.events = make(chan event, 512)
		path := ""
		if b.Dir != "" { // no data folder (tests): threads stay in memory
			path = filepath.Join(b.Dir, "telegram-threads.json")
		}
		b.threads = loadThreads(path)
	}
}

// Start starts the bots that have tokens. Call Attach first.
func (b *Bridge) Start(ctx context.Context) {
	b.mu.Lock()
	b.init()
	b.ctx, b.stop = context.WithCancel(ctx)
	b.mu.Unlock()
	go b.handleEvents()
	svc := b.service()
	if svc == nil {
		return
	}
	for _, a := range svc.Agents() {
		tok, err := b.Store.Token(a.Handle)
		if err != nil || tok == "" {
			continue
		}
		if err := b.startBot(a.Handle, tok, false); err != nil {
			log.Printf("telegram: @%s: %v", a.Handle, err)
		}
	}
}

// SeenAsks marks "Needs you" asks that are already open (after a restart),
// so they are not sent again.
func (b *Bridge) SeenAsks(asks []store.Ask) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.init()
	for _, k := range asks {
		b.asks[k.ID] = true
	}
}

// Close stops every bot.
func (b *Bridge) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stop != nil {
		b.stop()
	}
	if b.threads != nil {
		b.threads.save()
	}
}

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
	const letters = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	var sb strings.Builder
	for i := 0; i < 8; i++ {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(letters))))
		sb.WriteByte(letters[n.Int64()])
	}
	bt.code, bt.codeAt = sb.String(), time.Now()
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
	if m == nil || m.From == nil || m.Chat.Type != "private" || m.From.IsBot {
		return // groups come later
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
	root := ""
	if m.ReplyTo != nil {
		root = b.threads.root(bt.handle, m.ReplyTo.MessageID)
	}
	dm := service.DMChannelID(bt.handle)
	var res service.SendResult
	var err error
	if m.Photo != nil || m.Document != nil {
		res, err = b.sendFile(ctx, bt, svc, dm, root, m)
	} else if text != "" {
		res, err = svc.Send(dm, root, m.Text)
	} else {
		b.reply(ctx, bt, m.Chat.ID, "Gotong takes text, photos and files.")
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
	b.threads.add(bt.handle, m.MessageID, r)
}

func (b *Bridge) sendFile(ctx context.Context, bt *bot, svc *service.Service, dm, root string, m *Message) (service.SendResult, error) {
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
	return svc.SendFiles(dm, root, m.Caption, []string{f.ID})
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
	return "Write here to talk to @" + handle + ". Reply to a message to continue its thread. Photos and files (up to 20 MB) are sent too.\n/stop stops @" + handle + " when it is working."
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
			service.EvApprovalDone, service.EvMessage, service.EvAgents:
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
	}
}

func approvalNote(d service.ApprovalDone) string {
	switch {
	case d.Reason == "timeout":
		return "No answer in time: not run."
	case d.Reason == "cancelled":
		return "Stopped."
	case d.Allowed:
		return "Allowed in Gotong."
	}
	return "Denied in Gotong."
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
		return // replies in channels stay in Gotong (groups come later)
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
	for _, id := range b.sendMarkdown(ctx, bt, l.ChatID, prefix, text, replyTo) {
		if dm {
			b.threads.add(handle, id, root)
		}
	}
	if failed {
		b.reportFailure(ctx, bt, l.ChatID, handle, end)
	}
}

func quote(s string) string { return "“" + s + "”" }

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
			return " in #" + c.Name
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
		text := strings.TrimSpace(strings.ReplaceAll(k.Text, "@you", ""))
		b.sendMarkdown(ctx, bt, l.ChatID, "<b>Needs you"+escape(b.where(k.ChannelID))+"</b>\n\n", text+"\n\n_Answer it in Gotong._", 0)
	}
}

func (b *Bridge) approvalAsked(ctx context.Context, r service.ApprovalRequest) {
	bt, l, ok := b.botFor(r.Agent)
	if !ok {
		return
	}
	text, buttons := approvalCard(r, b.where(r.ChannelID))
	m, err := b.sendWithRetry(ctx, bt, Send{ChatID: l.ChatID, Text: text, Keyboard: &Keyboard{Rows: [][]Button{buttons}}})
	if err != nil {
		log.Printf("telegram: @%s: %v", r.Agent, err)
		return
	}
	b.mu.Lock()
	b.approvals[r.ID] = sentApproval{handle: r.Agent, chatID: l.ChatID, msgID: m.MessageID, text: text}
	b.mu.Unlock()
}

// approvalArgsMax is how much of a tool's input an approval card shows.
const approvalArgsMax = 600

// approvalDetailMax is how much of an approval's detail a card shows
// (Telegram messages hold 4096 characters).
const approvalDetailMax = 3000

// approvalCard is the text and buttons of an approval card. When the input
// is too long to show in full, the card has no Allow button: you can't
// approve what you can't see, so you review it in the app (or Deny here).
func approvalCard(r service.ApprovalRequest, where string) (string, []Button) {
	args := r.Args
	cut := len(args) > approvalArgsMax
	if cut {
		args = strings.ToValidUTF8(args[:approvalArgsMax], "") + "…"
	}
	text := "<b>@" + escape(r.Agent) + " wants to use " + escape(toolLabel(r.Tool)) + escape(where) + "</b>"
	if r.Detail != "" {
		// The server's words for the change (a repair, the skills to
		// install) say more than the raw input.
		detail := r.Detail
		cut = len(detail) > approvalDetailMax
		if cut {
			detail = strings.ToValidUTF8(detail[:approvalDetailMax], "") + "…"
		}
		text += "\n" + escape(detail)
	} else if strings.TrimSpace(args) != "" && args != "{}" {
		text += "\n<pre>" + escape(args) + "</pre>"
	}
	deny := Button{Text: "Deny", Data: "ap:" + r.ID + ":0"}
	if cut {
		text += "\nThe input is too long to show here. Open Gotong to see all of it and allow it there."
		return text, []Button{deny}
	}
	return text, []Button{{Text: "Allow", Data: "ap:" + r.ID + ":1"}, deny}
}

// toolLabel: "builtin__web_search" → "web search", "github__create_issue"
// → "create issue (github)".
func toolLabel(name string) string {
	server, tool, ok := strings.Cut(name, "__")
	if !ok {
		return strings.ReplaceAll(name, "_", " ")
	}
	tool = strings.ReplaceAll(tool, "_", " ")
	if server == "builtin" {
		return tool
	}
	return tool + " (" + server + ")"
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

// threads remembers which Telegram message belongs to which Gotong thread,
// so Telegram's Reply continues the thread (also after a restart).
type threads struct {
	path string
	mu   sync.Mutex
	// per bot: Telegram message ID → Gotong thread root, in the order added
	Bots  map[string]*threadMap `json:"bots"`
	dirty bool
	timer *time.Timer
}

type threadMap struct {
	Roots map[int]string `json:"roots"`
	Order []int          `json:"order"`
	// first Telegram message of each root, to reply under it
	First map[string]int `json:"first"`
}

const maxThreads = 3000

func loadThreads(path string) *threads {
	t := &threads{path: path, Bots: map[string]*threadMap{}}
	if path == "" {
		return t
	}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, t)
		if t.Bots == nil {
			t.Bots = map[string]*threadMap{}
		}
	}
	return t
}

func (t *threads) bot(handle string) *threadMap {
	m := t.Bots[handle]
	if m == nil {
		m = &threadMap{Roots: map[int]string{}, First: map[string]int{}}
		t.Bots[handle] = m
	}
	if m.Roots == nil {
		m.Roots = map[int]string{}
	}
	if m.First == nil {
		m.First = map[string]int{}
	}
	return m
}

func (t *threads) add(handle string, tgID int, root string) {
	if tgID == 0 || root == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	m := t.bot(handle)
	m.Roots[tgID] = root
	m.Order = append(m.Order, tgID)
	if _, ok := m.First[root]; !ok {
		m.First[root] = tgID
	}
	for len(m.Order) > maxThreads {
		old := m.Order[0]
		m.Order = m.Order[1:]
		if r := m.Roots[old]; m.First[r] == old {
			delete(m.First, r)
		}
		delete(m.Roots, old)
	}
	t.saveSoon()
}

func (t *threads) root(handle string, tgID int) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.bot(handle).Roots[tgID]
}

func (t *threads) tg(handle, root string) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.bot(handle).First[root]
}

func (t *threads) saveSoon() {
	t.dirty = true
	if t.timer == nil && t.path != "" {
		t.timer = time.AfterFunc(2*time.Second, t.save)
	}
}

func (t *threads) save() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.timer = nil
	if !t.dirty || t.path == "" {
		return
	}
	data, err := json.Marshal(t)
	if err == nil {
		err = os.WriteFile(t.path, data, 0o600)
	}
	if err != nil {
		log.Printf("telegram: %v", err)
	}
	t.dirty = false
}

// reportFailure tells you an agent stopped with an error, with a
// Diagnose button when an agent can diagnose (Can build agents).
func (b *Bridge) reportFailure(ctx context.Context, bt *bot, chatID int64, handle string, end service.RunEnd) {
	text := escape("@" + handle + " stopped with an error: " + end.Error)
	s := Send{ChatID: chatID, Text: text}
	if b.doctorFor(handle) != "" {
		b.mu.Lock()
		b.failed[end.RunID] = failedRun{handle: handle, err: end.Error}
		b.failedRuns = append(b.failedRuns, end.RunID)
		for len(b.failedRuns) > 20 {
			delete(b.failed, b.failedRuns[0])
			b.failedRuns = b.failedRuns[1:]
		}
		b.mu.Unlock()
		s.Keyboard = &Keyboard{Rows: [][]Button{{{Text: "Diagnose", Data: "dg:" + end.RunID}}}}
	}
	if _, err := b.sendWithRetry(ctx, bt, s); err != nil {
		log.Printf("telegram: @%s: %v", bt.handle, err)
	}
}

// doctorFor picks the agent that diagnoses a failure of handle: one that
// can build agents (it has the diagnose tool), another one if there is.
func (b *Bridge) doctorFor(handle string) string {
	svc := b.service()
	if svc == nil {
		return ""
	}
	pick := ""
	for _, a := range svc.Agents() {
		if !a.CanBuildAgents {
			continue
		}
		if a.Handle != handle {
			return a.Handle
		}
		pick = a.Handle
	}
	return pick
}

// diagnose answers a Diagnose tap: it asks the doctor agent in its DM in
// Gotong, like the app's Diagnose button (there you see the answer and
// approve any repair).
func (b *Bridge) diagnose(ctx context.Context, bt *bot, q *CallbackQuery, runID string, chatID int64) {
	b.mu.Lock()
	f, ok := b.failed[runID]
	delete(b.failed, runID)
	b.mu.Unlock()
	svc := b.service()
	doc := b.doctorFor(f.handle)
	if !ok || svc == nil || doc == "" {
		_ = bt.client.AnswerCallback(ctx, q.ID, "Already asked, or too old.")
		return
	}
	text := "@" + f.handle + " stopped with this error:\n" + f.err + "\nFind the cause and tell me how to fix it."
	if _, err := svc.Send(service.DMChannelID(doc), "", text); err != nil {
		_ = bt.client.AnswerCallback(ctx, q.ID, "Could not ask @"+doc+".")
		return
	}
	_ = bt.client.AnswerCallback(ctx, q.ID, "Asked @"+doc+".")
	b.reply(ctx, bt, chatID, "Asked @"+doc+" to find the cause. Its answer is in Gotong, in your chat with @"+doc+".")
}
