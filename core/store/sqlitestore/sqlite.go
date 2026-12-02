// Package sqlitestore is the SQLite implementation of store.Store, using
// the pure-Go modernc.org/sqlite driver (no CGO).
package sqlitestore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"

	_ "modernc.org/sqlite"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// DB is a SQLite-backed store.
type DB struct {
	db *sql.DB
}

var _ store.Store = (*DB)(nil)

// migrations run in order; the database's user_version records how many
// have been applied. Never edit an old entry: append a new one.
var migrations = []string{
	// 1: channels and messages
	`CREATE TABLE channels (
		id            TEXT PRIMARY KEY,
		kind          TEXT NOT NULL CHECK (kind IN ('channel', 'dm')),
		name          TEXT NOT NULL,
		topic         TEXT NOT NULL DEFAULT '',
		dm_agent      TEXT NOT NULL DEFAULT '',
		default_agent TEXT NOT NULL DEFAULT '',
		archived      INTEGER NOT NULL DEFAULT 0,
		created_at    INTEGER NOT NULL
	);
	CREATE TABLE messages (
		id             TEXT PRIMARY KEY,
		channel_id     TEXT NOT NULL REFERENCES channels(id),
		thread_root_id TEXT NOT NULL DEFAULT '',
		author_type    TEXT NOT NULL,
		author         TEXT NOT NULL,
		text           TEXT NOT NULL,
		status         TEXT NOT NULL,
		created_at     INTEGER NOT NULL
	);
	CREATE INDEX messages_channel ON messages(channel_id, thread_root_id, created_at);
	CREATE INDEX messages_thread  ON messages(thread_root_id, created_at);`,

	// 2: agents, stored as JSON so new agent fields need no migration
	`CREATE TABLE agents (
		handle   TEXT PRIMARY KEY,
		position INTEGER NOT NULL,
		data     TEXT NOT NULL
	);`,
}

// Open opens (or creates) the database file and applies migrations.
func Open(path string) (*DB, error) {
	q := url.Values{}
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "foreign_keys(1)")
	db, err := sql.Open("sqlite", "file:"+path+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	// One connection: SQLite allows one writer anyway, and it keeps
	// the pragmas above in effect for every query.
	db.SetMaxOpenConns(1)
	s := &DB{db: db}
	if err := s.migrate(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *DB) migrate(ctx context.Context) error {
	var version int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	for i := version; i < len(migrations); i++ {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		// PRAGMA does not accept bound parameters.
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// Close closes the database.
func (s *DB) Close() error { return s.db.Close() }

func ms(t time.Time) int64     { return t.UnixMilli() }
func fromMS(v int64) time.Time { return time.UnixMilli(v) }
func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

const channelCols = `id, kind, name, topic, dm_agent, default_agent, archived, created_at`

func scanChannel(row interface{ Scan(...any) error }) (store.Channel, error) {
	var c store.Channel
	var archived int
	var created int64
	err := row.Scan(&c.ID, &c.Kind, &c.Name, &c.Topic, &c.DMAgent, &c.DefaultAgent, &archived, &created)
	c.Archived, c.CreatedAt = archived != 0, fromMS(created)
	return c, err
}

func (s *DB) ListChannels(ctx context.Context) ([]store.Channel, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+channelCols+` FROM channels ORDER BY created_at, rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.Channel{} // never nil: the UI gets [] not null
	for rows.Next() {
		c, err := scanChannel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *DB) GetChannel(ctx context.Context, id string) (store.Channel, error) {
	c, err := scanChannel(s.db.QueryRowContext(ctx, `SELECT `+channelCols+` FROM channels WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return c, store.ErrNotFound
	}
	return c, err
}

func (s *DB) CreateChannel(ctx context.Context, c store.Channel) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO channels (`+channelCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Kind, c.Name, c.Topic, c.DMAgent, c.DefaultAgent, boolInt(c.Archived), ms(c.CreatedAt))
	return err
}

const messageCols = `id, channel_id, thread_root_id, author_type, author, text, status, created_at`

func scanMessage(row interface{ Scan(...any) error }, extra ...any) (store.Message, error) {
	var m store.Message
	var created int64
	dest := append([]any{&m.ID, &m.ChannelID, &m.ThreadRootID, &m.AuthorType, &m.Author, &m.Text, &m.Status, &created}, extra...)
	err := row.Scan(dest...)
	m.CreatedAt = fromMS(created)
	return m, err
}

func (s *DB) AddMessage(ctx context.Context, m store.Message) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO messages (`+messageCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.ChannelID, m.ThreadRootID, m.AuthorType, m.Author, m.Text, m.Status, ms(m.CreatedAt))
	return err
}

func (s *DB) GetMessage(ctx context.Context, id string) (store.Message, error) {
	m, err := scanMessage(s.db.QueryRowContext(ctx, `SELECT `+messageCols+` FROM messages WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return m, store.ErrNotFound
	}
	return m, err
}

func (s *DB) ListMessages(ctx context.Context, channelID string, limit int) ([]store.Message, error) {
	if limit <= 0 {
		limit = 200
	}
	// Newest `limit` top-level messages, then flipped to oldest first.
	rows, err := s.db.QueryContext(ctx, `
		SELECT * FROM (
			SELECT `+messageCols+`,
			       (SELECT COUNT(*) FROM messages r WHERE r.thread_root_id = m.id) AS reply_count,
			       rowid AS rid
			FROM messages m
			WHERE channel_id = ? AND thread_root_id = ''
			ORDER BY created_at DESC, rowid DESC
			LIMIT ?
		) ORDER BY created_at, rid`, channelID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.Message{} // never nil: the UI gets [] not null
	for rows.Next() {
		var replies, rid int64
		m, err := scanMessage(rows, &replies, &rid)
		if err != nil {
			return nil, err
		}
		m.ReplyCount = int(replies)
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *DB) ListThread(ctx context.Context, rootID string) ([]store.Message, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+messageCols+` FROM messages
		WHERE id = ? OR thread_root_id = ?
		ORDER BY (id <> ?), created_at, rowid`, rootID, rootID, rootID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []store.Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 || out[0].ID != rootID {
		return nil, store.ErrNotFound
	}
	return out, nil
}

func (s *DB) ListAgents(ctx context.Context) ([]agent.Agent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT data FROM agents ORDER BY position, handle`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []agent.Agent{}
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var a agent.Agent
		if err := json.Unmarshal([]byte(data), &a); err != nil {
			return nil, fmt.Errorf("decode agent: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *DB) SaveAgent(ctx context.Context, a agent.Agent) error {
	data, err := json.Marshal(a)
	if err != nil {
		return err
	}
	// Keep the position of an existing agent; append new ones.
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO agents (handle, position, data)
		VALUES (?, (SELECT COALESCE(MAX(position), 0) + 1 FROM agents), ?)
		ON CONFLICT(handle) DO UPDATE SET data = excluded.data`, a.Handle, string(data))
	return err
}

func (s *DB) DeleteAgent(ctx context.Context, handle string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM agents WHERE handle = ?`, handle)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return store.ErrNotFound
	}
	return nil
}
