// Package store defines how Gotong keeps channels and messages.
// The service only talks to the Store interface, so tests use the
// in-memory store and the app uses SQLite (package sqlitestore).
package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
)

// Channel kinds.
const (
	KindChannel = "channel" // a room where you @mention agents
	KindDM      = "dm"      // a direct chat with one agent
)

// Channel is a room (like a Slack channel) or a DM with one agent.
type Channel struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	Name         string `json:"name"`
	Topic        string `json:"topic,omitempty"`
	DMAgent      string `json:"dmAgent,omitempty"`      // agent handle, for DMs
	DefaultAgent string `json:"defaultAgent,omitempty"` // answers messages without @mentions
	Archived     bool   `json:"archived,omitempty"`
	// Project: agents in this channel work on this project (a git folder;
	// see core/project). Each thread is a task with its own worktree.
	Project   string    `json:"project,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	// Members are the agents in a channel (kind "channel"): only they
	// answer there. The default agent is always a member, listed or not;
	// in #main every agent is. DMs have none (the DM agent only).
	Members []string `json:"members,omitempty"`
}

// Task is a coding task: a thread in a project channel, worked on in its
// own git worktree and branch.
type Task struct {
	RootID    string    `json:"rootId"` // the thread's first message
	ChannelID string    `json:"channelId"`
	Project   string    `json:"project"`
	Title     string    `json:"title"`
	Branch    string    `json:"branch"`
	Dir       string    `json:"-"` // the worktree folder on the server
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Task statuses.
const (
	TaskOpen   = "open"   // a worktree exists
	TaskMerged = "merged" // merged into the base branch; worktree removed
	TaskPushed = "pushed" // branch pushed; worktree removed
	TaskClosed = "closed" // thrown away; worktree and branch removed
)

// Message is one chat message.
type Message struct {
	ID           string    `json:"id"`
	ChannelID    string    `json:"channelId"`
	ThreadRootID string    `json:"threadRootId,omitempty"` // empty for top-level messages
	AuthorType   string    `json:"authorType"`             // "user" or "agent"
	Author       string    `json:"author"`                 // "you" or the agent handle
	Text         string    `json:"text"`
	Status       string    `json:"status"` // "done", "failed", "cancelled"
	CreatedAt    time.Time `json:"createdAt"`
	ReplyCount   int       `json:"replyCount,omitempty"` // filled for top-level messages in listings
	// Tools is what an agent did while writing this reply, so the work can
	// still be seen after a reload (short: inputs and results are cut).
	Tools []ToolStep `json:"tools,omitempty"`
	// Limit is set when an agent reply stopped at one of its limits
	// ("steps", "cost", "time" or "repeat"); the app then offers Continue.
	Limit string `json:"limit,omitempty"`
	// CostUSD, Model and Steps describe the run that wrote an agent reply
	// (since migration 23; older replies were filled from their run).
	CostUSD float64 `json:"costUsd,omitempty"`
	Model   string  `json:"model,omitempty"`
	Steps   int     `json:"steps,omitempty"`
	// Pause says which limit stopped the work, with its numbers: on an
	// agent reply that stopped at a limit, or on Gotong's notice when a
	// limit kept an agent from answering. The app shows a "Paused by" card.
	Pause *Pause `json:"pause,omitempty"`
	// NotMember is on Gotong's notice that agents were @mentioned in a
	// channel they are not in: the app offers Add to channel.
	NotMember *NotMember `json:"notMember,omitempty"`
	// Files sent with the message (images, PDFs, text files); the data is
	// in the files table (GetFile).
	Files []FileRef `json:"files,omitempty"`
	// EditedAt is set when you changed the text after sending.
	EditedAt *time.Time `json:"editedAt,omitempty"`
	// Reactions are the emoji you put on the message, in the order added.
	Reactions []string `json:"reactions,omitempty"`
	// PinnedAt is set while the message is pinned in its channel.
	PinnedAt *time.Time `json:"pinnedAt,omitempty"`
	// SavedAt is set while you keep the message in your Saved list.
	SavedAt *time.Time `json:"savedAt,omitempty"`
}

// NotMember: agents that were @mentioned in a channel they are not in, so
// they did not answer.
type NotMember struct {
	Agents []string `json:"agents"`
	// By is the agent that mentioned them ("" = you).
	By string `json:"by,omitempty"`
	// Answer is "added" or "skipped" once you chose ("" = not yet).
	Answer string `json:"answer,omitempty"`
}

// Pause says which limit stopped the work. Spent and Cap are in the
// limit's own unit: dollars for the money limits, steps, minutes, calls
// or hand-offs for the others.
type Pause struct {
	By    string  `json:"by"`              // one of the Pause* names
	Spent float64 `json:"spent,omitempty"` // how much was used
	Cap   float64 `json:"cap,omitempty"`   // the limit
	Cost  float64 `json:"cost,omitempty"`  // dollars so far (for limits that are not dollars)
	Agent string  `json:"agent,omitempty"` // the agent that stopped, or that did not get to answer
	// Provider names the provider whose own limit stopped it
	// (PauseProviderMonthly).
	Provider string `json:"provider,omitempty"`
}

// What a Pause can be "by". The first four are an agent's limits for one
// reply (the same names as the reply's Limit).
const (
	PauseSteps      = "steps"       // the agent's step limit for one reply
	PauseCost       = "cost"        // the agent's cost limit for one reply
	PauseTime       = "time"        // the agent's time limit for one reply
	PauseRepeat     = "repeat"      // the same tool call again and again
	PauseChainCost  = "chain_cost"  // the cost limit for one message (all replies to it)
	PauseHops       = "hops"        // how often agents may pass work on per message
	PauseMonthly    = "monthly"     // the monthly limit
	PauseGoalBudget = "goal_budget" // a goal's own budget
	PauseGoalRounds = "goal_rounds" // a goal's rounds
	// PauseProviderMonthly: the monthly limit of the provider the agent's
	// model is on (Settings → Models → Providers).
	PauseProviderMonthly = "provider_monthly"
)

// StatusDeleted marks a message you deleted: its text and files are gone;
// it stays only so a thread it started keeps its root.
const StatusDeleted = "deleted"

// FileRef describes a file sent in a message.
type FileRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"` // MIME type, e.g. image/png
	Size int64  `json:"size"` // bytes
}

// FileQuery picks messages for the file library. Empty fields match all.
type FileQuery struct {
	// Name: only messages with a file whose name contains this (any case).
	Name      string
	ChannelID string
	// Before: only messages older than this (for the next page).
	Before time.Time
	Limit  int // default 50
}

// FileNameMatch reports whether a file name matches FileQuery.Name.
func FileNameMatch(name, q string) bool {
	return q == "" || strings.Contains(strings.ToLower(name), strings.ToLower(q))
}

// File is a stored file with its data.
type File struct {
	FileRef
	Data      []byte    `json:"-"`
	CreatedAt time.Time `json:"createdAt"`
}

// Ask is an agent reply that mentions @you: something only the user can
// answer. It stays open until the user writes in the same conversation or
// dismisses it.
type Ask struct {
	ID           string    `json:"id"` // the reply's message ID
	ChannelID    string    `json:"channelId"`
	ThreadRootID string    `json:"threadRootId,omitempty"`
	Agent        string    `json:"agent"`
	Text         string    `json:"text"` // the start of the reply
	CreatedAt    time.Time `json:"createdAt"`
}

// Timer kinds.
const (
	TimerRemind = "remind" // remind you about a message
	TimerSend   = "send"   // send your message later
)

// Timer is something Gotong does for you at a set time: a reminder about a
// message, or a message you wrote to be sent later.
type Timer struct {
	ID           string    `json:"id"`
	Kind         string    `json:"kind"` // TimerRemind or TimerSend
	ChannelID    string    `json:"channelId"`
	ThreadRootID string    `json:"threadRootId,omitempty"`
	MessageID    string    `json:"messageId,omitempty"` // remind: the message
	Text         string    `json:"text"`                // send: your message; remind: the start of the message
	DueAt        time.Time `json:"dueAt"`
	CreatedAt    time.Time `json:"createdAt"`
}

// ToolStep is one tool call of an agent run.
type ToolStep struct {
	Tool   string `json:"tool"`
	Args   string `json:"args,omitempty"`
	Result string `json:"result,omitempty"`
	Failed bool   `json:"failed,omitempty"`
	// Kind "steer": not a tool, but your message (MessageID, its text in
	// Result) that the agent read at this point of its work.
	Kind      string `json:"kind,omitempty"`
	MessageID string `json:"messageId,omitempty"`
	// Files: pictures the tool returned (a browser screenshot), kept in the
	// files table; DeleteUnsentFiles keeps them while a reply lists them.
	Files []FileRef `json:"files,omitempty"`
}

// Run is one finished agent run.
type Run struct {
	ID               string    `json:"id"`
	Agent            string    `json:"agent"`
	ChannelID        string    `json:"channelId"`
	Model            string    `json:"model"`
	Status           string    `json:"status"`
	PromptTokens     int       `json:"promptTokens"`
	CompletionTokens int       `json:"completionTokens"`
	CostUSD          float64   `json:"costUsd"`
	StartedAt        time.Time `json:"startedAt"`
	FinishedAt       time.Time `json:"finishedAt"`
	// Since migration 17 (older runs have them empty):
	Error        string `json:"error,omitempty"`        // why a run failed
	Limit        string `json:"limit,omitempty"`        // the limit a reply stopped at
	Steps        int    `json:"steps,omitempty"`        // model calls in the run
	MessageID    string `json:"messageId,omitempty"`    // the reply it wrote
	ThreadRootID string `json:"threadRootId,omitempty"` // when it answered in a thread
}

// UsageRow sums runs of one agent with one model.
type UsageRow struct {
	Agent   string  `json:"agent"`
	Model   string  `json:"model"`
	Runs    int     `json:"runs"`
	Tokens  int     `json:"tokens"`
	CostUSD float64 `json:"costUsd"`
}

// Summary is a short summary of the older part of one conversation (a
// channel's top level, or one thread), for the agents: messages up to and
// including UpToID are in it. Kept so long channels don't send their whole
// history to the model.
type Summary struct {
	Key       string    `json:"key"` // channel ID, or "thread:" + root message ID
	Text      string    `json:"text"`
	UpToID    string    `json:"upToId"`
	UpToAt    time.Time `json:"upToAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Note is something an agent saved with its remember tool (or you added).
type Note struct {
	ID        string    `json:"id"`
	Agent     string    `json:"agent"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"createdAt"`
}

// NoteChange is one entry in an agent's memory history: a note was added
// or deleted (by the agent, by you, or by undoing an earlier change).
type NoteChange struct {
	ID       string    `json:"id"`
	Agent    string    `json:"agent"`
	NoteID   string    `json:"noteId"`
	Action   string    `json:"action"` // "add" or "delete"
	Text     string    `json:"text"`
	NoteAt   time.Time `json:"noteAt"` // when the note was first made
	By       string    `json:"by"`     // "agent", "you" or "undo"
	At       time.Time `json:"at"`
	Undone   bool      `json:"undone,omitempty"`
	UndoneBy string    `json:"undoneBy,omitempty"` // the change that undid it
}

// MaxNoteChanges is how many history entries are kept per agent.
const MaxNoteChanges = 500

// Routine is a prompt that runs on a schedule.
type Routine struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Agent     string    `json:"agent"`
	ChannelID string    `json:"channelId"`
	Prompt    string    `json:"prompt"`
	Schedule  string    `json:"schedule"` // see package schedule
	Enabled   bool      `json:"enabled"`
	LastRun   time.Time `json:"lastRun"`
	NextRun   time.Time `json:"nextRun"`
	CreatedAt time.Time `json:"createdAt"`
	// HookHash is the SHA-256 (hex) of the routine's trigger link token;
	// "" = no link. The service never sends it to clients; they see HasLink.
	HookHash string `json:"hookHash,omitempty"`
	HasLink  bool   `json:"hasLink,omitempty"`
	// Watch makes the routine a watcher: at each run the server first calls
	// a tool (no model, free) and starts the agent only when the answer has
	// something new. nil = a plain scheduled task.
	Watch *Watch `json:"watch,omitempty"`
}

// Watch is a watcher's check. The first group is set by the user (or an
// agent, after an approval card); the second is kept by the server.
type Watch struct {
	// Source: what is checked. "" = an MCP tool (Tool, Args); "command" = a
	// program on the server (Command, CommandArgs; no shell); "feed" = an
	// RSS or Atom feed (URL); "email" = a mailbox (Mail).
	Source      string          `json:"source,omitempty"`
	Command     string          `json:"command,omitempty"`
	CommandArgs []string        `json:"commandArgs,omitempty"`
	URL         string          `json:"url,omitempty"`
	Mail        *Mailbox        `json:"mail,omitempty"`    // for "email"; the password is in the secrets store
	Tool        string          `json:"tool,omitempty"`    // an MCP tool, "<server>__<tool>"
	Args        json.RawMessage `json:"args,omitempty"`    // a JSON object, sent every time
	When        string          `json:"when,omitempty"`    // "new" (default): new items; "changed": the answer changed
	Include     []string        `json:"include,omitempty"` // only items with one of these words
	Exclude     []string        `json:"exclude,omitempty"` // and none of these
	// Then: "" (wake the agent, the default) or "tell": no agent, no cost;
	// the new items are posted in the channel and sent as a notification.
	Then string `json:"then,omitempty"`
	// Ask: a yes/no question a cheap model answers about the new items
	// before the agent wakes (the smart filter; costs a little). "" = off.
	Ask string `json:"ask,omitempty"`

	// Seen: keys of items already seen, newest first (never sent to apps).
	Seen      []string  `json:"seen,omitempty"`
	LastHash  string    `json:"lastHash,omitempty"` // for "changed" (never sent to apps)
	Primed    bool      `json:"primed,omitempty"`   // the first check (which only remembers) is done
	Fails     int       `json:"fails,omitempty"`    // failed checks in a row
	LastError string    `json:"lastError,omitempty"`
	LastCheck time.Time `json:"lastCheck,omitempty"`
	LastNew   int       `json:"lastNew"` // new items found by the last check
	// LastAsk: the smart filter's last answer: "yes", "no", or why it
	// couldn't answer (then the agent was woken anyway).
	LastAsk string `json:"lastAsk,omitempty"`
}

// Mailbox is an email watcher's IMAP account (TLS). Its password is never
// here: it is in the server's secrets store (watch-mail-<user>@<host>).
type Mailbox struct {
	Host   string `json:"host"`
	Port   int    `json:"port,omitempty"` // 993 when 0
	User   string `json:"user"`
	Folder string `json:"folder,omitempty"` // INBOX when ""
}

// SameCheck: the user's part of two watches is the same, so what the
// server remembers still fits. The smart filter's question is not part of
// it: changing the question keeps what was seen.
func (w *Watch) SameCheck(o *Watch) bool {
	if w == nil || o == nil {
		return w == o
	}
	return w.Source == o.Source && w.Command == o.Command && strings.Join(w.CommandArgs, "\x00") == strings.Join(o.CommandArgs, "\x00") &&
		w.URL == o.URL && sameMailbox(w.Mail, o.Mail) && w.Tool == o.Tool && string(w.Args) == string(o.Args) && w.When == o.When &&
		strings.Join(w.Include, "\x00") == strings.Join(o.Include, "\x00") &&
		strings.Join(w.Exclude, "\x00") == strings.Join(o.Exclude, "\x00")
}

// Document is a knowledge file attached to an agent.
type Document struct {
	ID        string    `json:"id"`
	Agent     string    `json:"agent"`
	Name      string    `json:"name"`
	Size      int       `json:"size"`   // characters
	Chunks    int       `json:"chunks"` // number of searchable pieces
	CreatedAt time.Time `json:"createdAt"`
}

// Skill is a reusable set of instructions an agent can load when a task
// matches its description (like a SKILL.md file).
type Skill struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`        // short slug, e.g. "meeting-notes"
	Description  string    `json:"description"` // when to use it; agents see only this until they load it
	Instructions string    `json:"instructions"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// SkillFile is a text file that came with a skill (an installed SKILL.md's
// references, templates, scripts as text). An agent reads one with
// use_skill and the file's path; Gotong never runs them.
type SkillFile struct {
	Path    string `json:"path"` // relative to the skill's folder, e.g. references/tools.md
	Content string `json:"content,omitempty"`
	Size    int    `json:"size"`
}

// DocumentHit is a matching piece of a knowledge file.
type DocumentHit struct {
	DocumentID string `json:"documentId"`
	Name       string `json:"name"`
	Text       string `json:"text"`
}

// ErrNotFound is returned when a channel or message does not exist.
var ErrNotFound = errors.New("not found")

// Store keeps channels and messages. Implementations must be safe for
// concurrent use.
type Store interface {
	ListChannels(ctx context.Context) ([]Channel, error)
	GetChannel(ctx context.Context, id string) (Channel, error)
	CreateChannel(ctx context.Context, c Channel) error
	// SetDefaultAgent changes which agent answers in a channel when nobody
	// is @mentioned ("" for none).
	SetDefaultAgent(ctx context.Context, channelID, handle string) error
	// SetChannelMembers replaces a channel's members.
	SetChannelMembers(ctx context.Context, channelID string, members []string) error
	// SetNotMember replaces a notice's NotMember (its answer).
	SetNotMember(ctx context.Context, messageID string, nm *NotMember) error
	// SetChannelArchived archives (hides, read-only) or unarchives a channel.
	SetChannelArchived(ctx context.Context, channelID string, archived bool) error
	// MarkRead moves a channel's read time forward to at (never back).
	MarkRead(ctx context.Context, channelID string, at time.Time) error
	// UnreadCounts counts agent messages (thread replies too) newer than
	// each channel's read time; channels with none are left out.
	UnreadCounts(ctx context.Context) (map[string]int, error)
	// ListUnread returns the agent messages UnreadCounts counts: the newest
	// perChannel of each channel, by channel, oldest first in each.
	ListUnread(ctx context.Context, perChannel int) ([]Message, error)
	// SetChannelProject links a channel to a project ("" unlinks).
	SetChannelProject(ctx context.Context, channelID, project string) error
	// GetTask returns a thread's task (ErrNotFound if it has none);
	// SaveTask adds or replaces it; ListTasks returns all, newest first.
	GetTask(ctx context.Context, rootID string) (Task, error)
	SaveTask(ctx context.Context, t Task) error
	ListTasks(ctx context.Context) ([]Task, error)
	// DeleteChannel removes a channel for good, with its messages, their
	// files, its summaries and its open questions (asks).
	DeleteChannel(ctx context.Context, channelID string) error

	AddMessage(ctx context.Context, m Message) error
	GetMessage(ctx context.Context, id string) (Message, error)
	// ListMessages returns the newest `limit` top-level messages of a
	// channel, oldest first, with ReplyCount filled.
	ListMessages(ctx context.Context, channelID string, limit int) ([]Message, error)
	// ListThread returns the root message followed by its replies, oldest first.
	ListThread(ctx context.Context, rootID string) ([]Message, error)

	// ListAgents returns saved agents in display order.
	ListAgents(ctx context.Context) ([]agent.Agent, error)
	// SaveAgent inserts or updates an agent by handle. New agents go last.
	SaveAgent(ctx context.Context, a agent.Agent) error
	// DeleteAgent removes an agent. Its DM and messages stay.
	DeleteAgent(ctx context.Context, handle string) error

	// AddRun records one finished agent run (for the usage view).
	AddRun(ctx context.Context, r Run) error
	// UsageSince sums runs started at or after since, per agent and model.
	UsageSince(ctx context.Context, since time.Time) ([]UsageRow, error)
	// ListRuns returns an agent's runs started at or after since, newest
	// first, at most limit.
	ListRuns(ctx context.Context, agent string, since time.Time, limit int) ([]Run, error)

	// Search finds messages whose text matches all words of query
	// (prefix match), newest first.
	Search(ctx context.Context, query string, limit int) ([]Message, error)

	// GetSummary returns a conversation's summary (ErrNotFound if none).
	GetSummary(ctx context.Context, key string) (Summary, error)
	// SaveSummary inserts or replaces a conversation's summary.
	SaveSummary(ctx context.Context, sum Summary) error

	// ListNotes returns an agent's saved notes, oldest first.
	ListNotes(ctx context.Context, agent string) ([]Note, error)
	AddNote(ctx context.Context, n Note) error
	// DeleteNote removes a note; with agent set, only that agent's note.
	DeleteNote(ctx context.Context, agent, id string) error

	ListRoutines(ctx context.Context) ([]Routine, error)
	// SaveRoutine inserts or updates a routine by ID.
	SaveRoutine(ctx context.Context, r Routine) error
	DeleteRoutine(ctx context.Context, id string) error

	// AddDocument saves a knowledge file split into chunks.
	AddDocument(ctx context.Context, d Document, chunks []string) error
	// ListDocuments returns an agent's knowledge files (without text).
	ListDocuments(ctx context.Context, agent string) ([]Document, error)
	DeleteDocument(ctx context.Context, id string) error
	// ListSkills returns all skills, oldest first; SaveSkill adds or replaces one.
	// Open asks (agent replies that mention @you), oldest first.
	// Memory history: newest first, at most limit (0 = all kept).
	ListNoteChanges(ctx context.Context, agent string, limit int) ([]NoteChange, error)
	// SaveNoteChange adds or replaces an entry; only the newest
	// MaxNoteChanges per agent are kept.
	SaveNoteChange(ctx context.Context, c NoteChange) error

	ListAsks(ctx context.Context) ([]Ask, error)
	AddAsk(ctx context.Context, a Ask) error
	DeleteAsk(ctx context.Context, id string) error

	ListSkills(ctx context.Context) ([]Skill, error)
	SaveSkill(ctx context.Context, sk Skill) error
	DeleteSkill(ctx context.Context, id string) error // its files too
	// SetSkillFiles replaces all files of a skill (nil = none).
	SetSkillFiles(ctx context.Context, skillID string, files []SkillFile) error
	// ListSkillFiles lists a skill's files by path, without their content.
	ListSkillFiles(ctx context.Context, skillID string) ([]SkillFile, error)
	// SkillFile returns one file with its content (ErrNotFound if none).
	SkillFile(ctx context.Context, skillID, path string) (SkillFile, error)

	// SearchDocuments finds chunks of an agent's files matching any of the
	// words, best matches first.
	SearchDocuments(ctx context.Context, agent, query string, limit int) ([]DocumentHit, error)

	// AddFile stores a file sent in a message; GetFile returns it with its
	// data (ErrNotFound if none).
	AddFile(ctx context.Context, f File) error
	GetFile(ctx context.Context, id string) (File, error)
	// DeleteFile removes a file's data (no error if it is gone already).
	DeleteFile(ctx context.Context, id string) error
	// DeleteUnsentFiles removes files created before 'before' that no
	// message has (uploaded, then never sent). It returns how many.
	DeleteUnsentFiles(ctx context.Context, before time.Time) (int, error)

	// EditMessage changes a message's text and sets EditedAt.
	EditMessage(ctx context.Context, id, text string, at time.Time) error
	// DeleteMessage empties a message (text, files) and marks it deleted.
	DeleteMessage(ctx context.Context, id string) error
	// SetReactions replaces a message's reactions.
	SetReactions(ctx context.Context, id string, reactions []string) error
	// SetPinned pins a message (at) or unpins it (nil).
	SetPinned(ctx context.Context, id string, at *time.Time) error
	// ListPinned returns a channel's pinned messages, oldest pin first.
	ListPinned(ctx context.Context, channelID string) ([]Message, error)
	// AddTimer saves a timer; ListTimers returns all, soonest first;
	// DeleteTimer removes one (ErrNotFound if there is none).
	AddTimer(ctx context.Context, t Timer) error
	ListTimers(ctx context.Context) ([]Timer, error)
	DeleteTimer(ctx context.Context, id string) error
	// SetSaved adds a message to your Saved list (at) or takes it off (nil).
	SetSaved(ctx context.Context, id string, at *time.Time) error
	// ListSaved returns saved messages, newest saved first, at most limit.
	ListSaved(ctx context.Context, limit int) ([]Message, error)
	// MessagesWithFiles returns messages that have files, newest first
	// (deleted ones left out), for the file library.
	MessagesWithFiles(ctx context.Context, q FileQuery) ([]Message, error)
	// FileInChannel reports whether a message in the channel has the file.
	FileInChannel(ctx context.Context, channelID, fileID string) (bool, error)

	Close() error
}

func sameMailbox(a, b *Mailbox) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
