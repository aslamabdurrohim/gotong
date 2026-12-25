package telegram

import (
	"context"
	"log"
	"path/filepath"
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

// Group is a Telegram group linked to a Gotong channel. Bot is the agent
// whose bot is in the group; it speaks for every agent there.
type Group struct {
	Bot    string `json:"bot"`
	ChatID int64  `json:"chatId"`
	Title  string `json:"title,omitempty"`
}

// Store keeps the bots' tokens (secret) and links.
type Store interface {
	Token(handle string) (string, error) // "" when none
	SetToken(handle, token string) error // "" deletes
	Links() map[string]Link
	SetLink(handle string, l *Link) error      // nil removes
	Groups() map[string]Group                  // channel ID → its group
	SetGroup(channelID string, g *Group) error // nil removes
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

// Bridge runs one bot per agent that has a token.
type Bridge struct {
	Store   Store
	BaseURL string // Telegram's API (DefaultAPI when empty)
	Dir     string // data folder, for the thread file
	// Transcribe turns a voice note into text (Settings → Voice notes).
	// Nil: voice notes are refused with a message.
	Transcribe func(ctx context.Context, audio []byte, format string) (string, error)
	// Speak reads a reply aloud as Ogg/Opus for a voice message after it
	// (Settings → Spoken replies → Telegram). nil, or (nil, nil): no voice.
	Speak func(ctx context.Context, markdown string) ([]byte, error)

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
	// groupCodes: a code to send in a group → the channel it links.
	groupCodes map[string]groupCode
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
		b.groupCodes = map[string]groupCode{}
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
