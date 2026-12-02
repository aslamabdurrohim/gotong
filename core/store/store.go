// Package store defines how Gotong keeps channels and messages.
// The service only talks to the Store interface, so tests use the
// in-memory store and the app uses SQLite (package sqlitestore).
package store

import (
	"context"
	"errors"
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
	ID           string    `json:"id"`
	Kind         string    `json:"kind"`
	Name         string    `json:"name"`
	Topic        string    `json:"topic,omitempty"`
	DMAgent      string    `json:"dmAgent,omitempty"`      // agent handle, for DMs
	DefaultAgent string    `json:"defaultAgent,omitempty"` // answers messages without @mentions
	Archived     bool      `json:"archived,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
}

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
}

// ErrNotFound is returned when a channel or message does not exist.
var ErrNotFound = errors.New("not found")

// Store keeps channels and messages. Implementations must be safe for
// concurrent use.
type Store interface {
	ListChannels(ctx context.Context) ([]Channel, error)
	GetChannel(ctx context.Context, id string) (Channel, error)
	CreateChannel(ctx context.Context, c Channel) error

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

	Close() error
}
