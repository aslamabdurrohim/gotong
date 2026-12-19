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
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	_ "modernc.org/sqlite"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// DB is a SQLite-backed store.
type DB struct {
	db   *sql.DB
	path string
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

	// 3: full-text search over messages (FTS5, kept in sync by triggers)
	`CREATE VIRTUAL TABLE messages_fts USING fts5(text, content='messages', content_rowid='rowid');
	CREATE TRIGGER messages_fts_insert AFTER INSERT ON messages BEGIN
		INSERT INTO messages_fts(rowid, text) VALUES (new.rowid, new.text);
	END;
	CREATE TRIGGER messages_fts_delete AFTER DELETE ON messages BEGIN
		INSERT INTO messages_fts(messages_fts, rowid, text) VALUES ('delete', old.rowid, old.text);
	END;
	CREATE TRIGGER messages_fts_update AFTER UPDATE OF text ON messages BEGIN
		INSERT INTO messages_fts(messages_fts, rowid, text) VALUES ('delete', old.rowid, old.text);
		INSERT INTO messages_fts(rowid, text) VALUES (new.rowid, new.text);
	END;
	INSERT INTO messages_fts(messages_fts) VALUES ('rebuild');`,

	// 4: usage records and agent notes
	`CREATE TABLE runs (
		id                TEXT PRIMARY KEY,
		agent             TEXT NOT NULL,
		channel_id        TEXT NOT NULL,
		model             TEXT NOT NULL,
		status            TEXT NOT NULL,
		prompt_tokens     INTEGER NOT NULL,
		completion_tokens INTEGER NOT NULL,
		cost_usd          REAL NOT NULL,
		started_at        INTEGER NOT NULL,
		finished_at       INTEGER NOT NULL
	);
	CREATE INDEX runs_started ON runs(started_at);
	CREATE TABLE notes (
		id         TEXT PRIMARY KEY,
		agent      TEXT NOT NULL,
		text       TEXT NOT NULL,
		created_at INTEGER NOT NULL
	);
	CREATE INDEX notes_agent ON notes(agent, created_at);`,

	// 5: routines and knowledge files
	`CREATE TABLE routines (
		id         TEXT PRIMARY KEY,
		data       TEXT NOT NULL,
		created_at INTEGER NOT NULL
	);
	CREATE TABLE documents (
		id         TEXT PRIMARY KEY,
		agent      TEXT NOT NULL,
		name       TEXT NOT NULL,
		size       INTEGER NOT NULL,
		chunks     INTEGER NOT NULL,
		created_at INTEGER NOT NULL
	);
	CREATE VIRTUAL TABLE document_chunks USING fts5(text, document_id UNINDEXED, agent UNINDEXED);`,

	// 6: skills
	`CREATE TABLE skills (
		id         TEXT PRIMARY KEY,
		data       TEXT NOT NULL,
		created_at INTEGER NOT NULL
	);`,

	// 7: the tool calls behind an agent reply (JSON list, '' when none)
	`ALTER TABLE messages ADD COLUMN tools TEXT NOT NULL DEFAULT '';`,

	// 8: open questions from agents to the user (@you)
	`CREATE TABLE asks (
		id         TEXT PRIMARY KEY,
		data       TEXT NOT NULL,
		created_at INTEGER NOT NULL
	);`,

	// 9: memory history (changes to agents' notes, for undo)
	`CREATE TABLE note_changes (
		id    TEXT PRIMARY KEY,
		agent TEXT NOT NULL,
		data  TEXT NOT NULL,
		at    INTEGER NOT NULL
	);
	CREATE INDEX note_changes_agent ON note_changes (agent, at);`,

	// 10: @assistant may build agents (new installs get this from the
	// default agents; existing ones once, here). Agents are JSON (see 2).
	`UPDATE agents SET data = json_set(data, '$.canBuildAgents', json('true')) WHERE handle = 'assistant';`,

	// 11: summaries of the older part of long conversations (one per
	// channel or thread), so agents don't get the whole history.
	`CREATE TABLE IF NOT EXISTS summaries (
		key        TEXT PRIMARY KEY,
		text       TEXT NOT NULL,
		up_to_id   TEXT NOT NULL,
		up_to_at   INTEGER NOT NULL,
		updated_at INTEGER NOT NULL
	);`,

	// 12: the limit an agent reply stopped at ('' when none)
	`ALTER TABLE messages ADD COLUMN stop_limit TEXT NOT NULL DEFAULT '';`,

	// 13: files sent in messages (the message keeps a JSON list of them)
	`ALTER TABLE messages ADD COLUMN files TEXT NOT NULL DEFAULT '';
	CREATE TABLE files (
		id         TEXT PRIMARY KEY,
		name       TEXT NOT NULL,
		type       TEXT NOT NULL,
		size       INTEGER NOT NULL,
		data       BLOB NOT NULL,
		created_at INTEGER NOT NULL
	);`,

	// 14: when you edited a message (0 = never)
	`ALTER TABLE messages ADD COLUMN edited_at INTEGER NOT NULL DEFAULT 0;`,

	// 15: your reactions on a message (a JSON list of emoji, '' = none)
	`ALTER TABLE messages ADD COLUMN reactions TEXT NOT NULL DEFAULT '';`,

	// 16: when a message was pinned in its channel (0 = not pinned)
	`ALTER TABLE messages ADD COLUMN pinned_at INTEGER NOT NULL DEFAULT 0;
	 CREATE INDEX IF NOT EXISTS messages_pinned ON messages(channel_id, pinned_at) WHERE pinned_at > 0;`,

	// 17: more about each run, for an agent's activity view
	`ALTER TABLE runs ADD COLUMN error TEXT NOT NULL DEFAULT '';
	 ALTER TABLE runs ADD COLUMN stop_limit TEXT NOT NULL DEFAULT '';
	 ALTER TABLE runs ADD COLUMN steps INTEGER NOT NULL DEFAULT 0;
	 ALTER TABLE runs ADD COLUMN message_id TEXT NOT NULL DEFAULT '';
	 ALTER TABLE runs ADD COLUMN thread_root_id TEXT NOT NULL DEFAULT '';
	 CREATE INDEX IF NOT EXISTS runs_agent ON runs(agent, started_at);`,

	// 18: channels linked to a project, and coding tasks (one per thread)
	`ALTER TABLE channels ADD COLUMN project TEXT NOT NULL DEFAULT '';
	 CREATE TABLE tasks (
		root_id    TEXT PRIMARY KEY,
		channel_id TEXT NOT NULL,
		project    TEXT NOT NULL,
		title      TEXT NOT NULL,
		branch     TEXT NOT NULL,
		dir        TEXT NOT NULL,
		status     TEXT NOT NULL,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL
	 );`,

	// 19: when you last read each channel, for unread counts. Existing
	// channels start as read, so an upgrade shows no old messages as new.
	`ALTER TABLE channels ADD COLUMN read_at INTEGER NOT NULL DEFAULT 0;
	 UPDATE channels SET read_at = COALESCE((SELECT MAX(created_at) FROM messages WHERE channel_id = channels.id), 0);`,

	// 20: text files that came with a skill (installed from GitHub)
	`CREATE TABLE skill_files (
		skill_id TEXT NOT NULL,
		path     TEXT NOT NULL,
		content  TEXT NOT NULL,
		PRIMARY KEY (skill_id, path)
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
	s := &DB{db: db, path: path}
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
	if version > len(migrations) {
		return &NewerDatabaseError{Path: s.path, Have: version, Know: len(migrations)}
	}
	if version > 0 && version < len(migrations) {
		// An update is about to change the database: copy it first, so a
		// bad upgrade can be undone. No copy, no upgrade.
		if _, err := s.backupBeforeUpgrade(version, len(migrations)); err != nil {
			return fmt.Errorf("back up the database before upgrading it (nothing was changed; free some disk space and start again): %w", err)
		}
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

const channelCols = `id, kind, name, topic, dm_agent, default_agent, archived, created_at, project`

func scanChannel(row interface{ Scan(...any) error }) (store.Channel, error) {
	var c store.Channel
	var archived int
	var created int64
	err := row.Scan(&c.ID, &c.Kind, &c.Name, &c.Topic, &c.DMAgent, &c.DefaultAgent, &archived, &created, &c.Project)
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
		`INSERT INTO channels (`+channelCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Kind, c.Name, c.Topic, c.DMAgent, c.DefaultAgent, boolInt(c.Archived), ms(c.CreatedAt), c.Project)
	return err
}

func (s *DB) SetDefaultAgent(ctx context.Context, id, handle string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE channels SET default_agent = ? WHERE id = ?`, handle, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return store.ErrNotFound
	}
	return nil
}

const messageCols = `id, channel_id, thread_root_id, author_type, author, text, status, created_at, tools, stop_limit, files, edited_at, reactions, pinned_at`

func scanMessage(row interface{ Scan(...any) error }, extra ...any) (store.Message, error) {
	var m store.Message
	var created int64
	var tools, files, reactions string
	var edited, pinned int64
	dest := append([]any{&m.ID, &m.ChannelID, &m.ThreadRootID, &m.AuthorType, &m.Author, &m.Text, &m.Status, &created, &tools, &m.Limit, &files, &edited, &reactions, &pinned}, extra...)
	err := row.Scan(dest...)
	m.CreatedAt = fromMS(created)
	if edited > 0 {
		t := fromMS(edited)
		m.EditedAt = &t
	}
	if pinned > 0 {
		t := fromMS(pinned)
		m.PinnedAt = &t
	}
	if err == nil && reactions != "" {
		_ = json.Unmarshal([]byte(reactions), &m.Reactions)
	}
	if err == nil && tools != "" {
		_ = json.Unmarshal([]byte(tools), &m.Tools) // a bad list only hides the tool log
	}
	if err == nil && files != "" {
		_ = json.Unmarshal([]byte(files), &m.Files)
	}
	return m, err
}

func (s *DB) AddMessage(ctx context.Context, m store.Message) error {
	tools := ""
	if len(m.Tools) > 0 {
		b, err := json.Marshal(m.Tools)
		if err != nil {
			return err
		}
		tools = string(b)
	}
	files := ""
	if len(m.Files) > 0 {
		b, err := json.Marshal(m.Files)
		if err != nil {
			return err
		}
		files = string(b)
	}
	reactions := ""
	if len(m.Reactions) > 0 {
		b, err := json.Marshal(m.Reactions)
		if err != nil {
			return err
		}
		reactions = string(b)
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO messages (`+messageCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.ChannelID, m.ThreadRootID, m.AuthorType, m.Author, m.Text, m.Status, ms(m.CreatedAt), tools, m.Limit, files, editedMS(m.EditedAt),
		reactions, editedMS(m.PinnedAt))
	return err
}

func editedMS(t *time.Time) int64 {
	if t == nil {
		return 0
	}
	return ms(*t)
}

func (s *DB) EditMessage(ctx context.Context, id, text string, at time.Time) error {
	res, err := s.db.ExecContext(ctx, `UPDATE messages SET text = ?, edited_at = ? WHERE id = ?`, text, ms(at), id)
	return mustAffect(res, err)
}

func (s *DB) DeleteMessage(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE messages SET text = '', files = '', reactions = '', pinned_at = 0, status = ? WHERE id = ?`, store.StatusDeleted, id)
	return mustAffect(res, err)
}

func (s *DB) SetReactions(ctx context.Context, id string, reactions []string) error {
	text := ""
	if len(reactions) > 0 {
		b, err := json.Marshal(reactions)
		if err != nil {
			return err
		}
		text = string(b)
	}
	return mustAffect(s.db.ExecContext(ctx, `UPDATE messages SET reactions = ? WHERE id = ?`, text, id))
}

func (s *DB) SetPinned(ctx context.Context, id string, at *time.Time) error {
	return mustAffect(s.db.ExecContext(ctx, `UPDATE messages SET pinned_at = ? WHERE id = ?`, editedMS(at), id))
}

func (s *DB) ListPinned(ctx context.Context, channelID string) ([]store.Message, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+messageCols+` FROM messages
		WHERE channel_id = ? AND pinned_at > 0 ORDER BY pinned_at`, channelID)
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
	return out, rows.Err()
}

func (s *DB) FileInChannel(ctx context.Context, channelID, fileID string) (bool, error) {
	// A message lists its files as JSON: [{"id":"file_…",…}].
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages
		WHERE channel_id = ? AND files != '' AND instr(files, '"id":"' || ? || '"') > 0`, channelID, fileID).Scan(&n)
	return n > 0, err
}

func (s *DB) MessagesWithFiles(ctx context.Context, q store.FileQuery) ([]store.Message, error) {
	if q.Limit <= 0 {
		q.Limit = 50
	}
	where := []string{"m.files != ''", "m.status != ?"}
	args := []any{store.StatusDeleted}
	if q.ChannelID != "" {
		where = append(where, "m.channel_id = ?")
		args = append(args, q.ChannelID)
	}
	if !q.Before.IsZero() {
		where = append(where, "m.created_at < ?")
		args = append(args, ms(q.Before))
	}
	if q.Name != "" {
		// A message lists its files as JSON: [{"id":…,"name":…},…].
		where = append(where, `EXISTS (SELECT 1 FROM json_each(m.files) j
			WHERE instr(lower(json_extract(j.value, '$.name')), lower(?)) > 0)`)
		args = append(args, q.Name)
	}
	args = append(args, q.Limit)
	rows, err := s.db.QueryContext(ctx, `SELECT `+prefixed("m", messageCols)+` FROM messages m
		WHERE `+strings.Join(where, " AND ")+` ORDER BY m.created_at DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.Message{}
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *DB) DeleteUnsentFiles(ctx context.Context, before time.Time) (int, error) {
	// A message lists its files as JSON: {"id":"file_…",…}.
	res, err := s.db.ExecContext(ctx, `DELETE FROM files WHERE created_at < ? AND NOT EXISTS (
		SELECT 1 FROM messages m WHERE m.files != '' AND instr(m.files, '"id":"' || files.id || '"') > 0)`, ms(before))
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

func (s *DB) SetChannelArchived(ctx context.Context, id string, archived bool) error {
	return mustAffect(s.db.ExecContext(ctx, `UPDATE channels SET archived = ? WHERE id = ?`, boolInt(archived), id))
}

// MarkRead moves a channel's read time forward to at (never back).
func (s *DB) MarkRead(ctx context.Context, id string, at time.Time) error {
	return mustAffect(s.db.ExecContext(ctx, `UPDATE channels SET read_at = MAX(read_at, ?) WHERE id = ?`, ms(at), id))
}

// UnreadCounts counts agent messages (replies in threads too) newer than
// each channel's read time. Channels with none are left out.
func (s *DB) UnreadCounts(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT m.channel_id, COUNT(*) FROM messages m
		JOIN channels c ON c.id = m.channel_id
		WHERE m.created_at > c.read_at AND m.author_type = 'agent' AND m.status != ?
		GROUP BY m.channel_id`, store.StatusDeleted)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// DeleteChannel removes a channel and everything in it, in one transaction.
func (s *DB) SetChannelProject(ctx context.Context, id, project string) error {
	return mustAffect(s.db.ExecContext(ctx, `UPDATE channels SET project = ? WHERE id = ?`, project, id))
}

const taskCols = `root_id, channel_id, project, title, branch, dir, status, created_at, updated_at`

func scanTask(row interface{ Scan(...any) error }) (store.Task, error) {
	var t store.Task
	var created, updated int64
	err := row.Scan(&t.RootID, &t.ChannelID, &t.Project, &t.Title, &t.Branch, &t.Dir, &t.Status, &created, &updated)
	t.CreatedAt, t.UpdatedAt = fromMS(created), fromMS(updated)
	return t, err
}

func (s *DB) GetTask(ctx context.Context, rootID string) (store.Task, error) {
	t, err := scanTask(s.db.QueryRowContext(ctx, `SELECT `+taskCols+` FROM tasks WHERE root_id = ?`, rootID))
	if errors.Is(err, sql.ErrNoRows) {
		return t, store.ErrNotFound
	}
	return t, err
}

func (s *DB) SaveTask(ctx context.Context, t store.Task) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO tasks (`+taskCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.RootID, t.ChannelID, t.Project, t.Title, t.Branch, t.Dir, t.Status, ms(t.CreatedAt), ms(t.UpdatedAt))
	return err
}

func (s *DB) ListTasks(ctx context.Context) ([]store.Task, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+taskCols+` FROM tasks ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.Task{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *DB) DeleteChannel(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	steps := []string{
		// A message lists its files as JSON: [{"id":"file_…",…}].
		`DELETE FROM files WHERE id IN (SELECT json_extract(j.value, '$.id')
			FROM messages m, json_each(m.files) j WHERE m.channel_id = ?1 AND m.files != '')`,
		`DELETE FROM summaries WHERE key = ?1 OR key IN (SELECT 'thread:' || id FROM messages WHERE channel_id = ?1)`,
		`DELETE FROM asks WHERE json_extract(data, '$.channelId') = ?1`,
		`DELETE FROM messages WHERE channel_id = ?1`,
		`DELETE FROM tasks WHERE channel_id = ?1`,
	}
	for _, q := range steps {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return err
		}
	}
	if err := mustAffect(tx.ExecContext(ctx, `DELETE FROM channels WHERE id = ?`, id)); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *DB) DeleteFile(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM files WHERE id = ?`, id)
	return err
}

// mustAffect turns "no row changed" into ErrNotFound.
func mustAffect(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return store.ErrNotFound
	}
	return nil
}

func (s *DB) AddFile(ctx context.Context, f store.File) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO files (id, name, type, size, data, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		f.ID, f.Name, f.Type, f.Size, f.Data, ms(f.CreatedAt))
	return err
}

func (s *DB) GetFile(ctx context.Context, id string) (store.File, error) {
	var f store.File
	var created int64
	err := s.db.QueryRowContext(ctx, `SELECT id, name, type, size, data, created_at FROM files WHERE id = ?`, id).
		Scan(&f.ID, &f.Name, &f.Type, &f.Size, &f.Data, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return f, store.ErrNotFound
	}
	f.CreatedAt = fromMS(created)
	return f, err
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

func (s *DB) AddRun(ctx context.Context, r store.Run) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO runs
		(`+runCols+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.Agent, r.ChannelID, r.Model, r.Status, r.PromptTokens, r.CompletionTokens, r.CostUSD,
		ms(r.StartedAt), ms(r.FinishedAt), r.Error, r.Limit, r.Steps, r.MessageID, r.ThreadRootID)
	return err
}

const runCols = `id, agent, channel_id, model, status, prompt_tokens, completion_tokens, cost_usd, started_at, finished_at,
		error, stop_limit, steps, message_id, thread_root_id`

func (s *DB) ListRuns(ctx context.Context, agent string, since time.Time, limit int) ([]store.Run, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+runCols+` FROM runs
		WHERE agent = ? AND started_at >= ? ORDER BY started_at DESC LIMIT ?`, agent, ms(since), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []store.Run
	for rows.Next() {
		var r store.Run
		var started, finished int64
		if err := rows.Scan(&r.ID, &r.Agent, &r.ChannelID, &r.Model, &r.Status, &r.PromptTokens, &r.CompletionTokens, &r.CostUSD,
			&started, &finished, &r.Error, &r.Limit, &r.Steps, &r.MessageID, &r.ThreadRootID); err != nil {
			return nil, err
		}
		r.StartedAt, r.FinishedAt = fromMS(started), fromMS(finished)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *DB) UsageSince(ctx context.Context, since time.Time) ([]store.UsageRow, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT agent, model, COUNT(*), SUM(prompt_tokens + completion_tokens), SUM(cost_usd)
		FROM runs WHERE started_at >= ?
		GROUP BY agent, model ORDER BY SUM(cost_usd) DESC`, ms(since))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.UsageRow{}
	for rows.Next() {
		var u store.UsageRow
		if err := rows.Scan(&u.Agent, &u.Model, &u.Runs, &u.Tokens, &u.CostUSD); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// ftsQuery turns user input into a safe FTS5 query: every word becomes a
// quoted prefix term ("word"*), so all words must match and FTS5 syntax
// characters in the input cannot cause errors.
// ftsQuery turns user text into an FTS5 query where every word must match
// (prefix match, quotes escaped so no FTS syntax gets through).
func ftsQuery(q string) string { return ftsTerms(q, " ") }

// ftsAnyQuery matches chunks with any of the words; ranking (bm25) puts the
// chunks with the most and rarest words first. Used for knowledge search,
// where a model often asks in full sentences ("what is the wifi password").
func ftsAnyQuery(q string) string { return ftsTerms(q, " OR ") }

func ftsTerms(q, sep string) string {
	var terms []string
	for _, w := range strings.Fields(q) {
		w = strings.TrimFunc(w, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
		if w == "" {
			continue // only punctuation: FTS5 would reject an empty phrase
		}
		w = strings.ReplaceAll(w, `"`, `""`)
		terms = append(terms, `"`+w+`"*`)
	}
	return strings.Join(terms, sep)
}

func (s *DB) Search(ctx context.Context, query string, limit int) ([]store.Message, error) {
	q := ftsQuery(query)
	out := []store.Message{}
	if q == "" {
		return out, nil
	}
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+prefixed("m", messageCols)+`
		FROM messages_fts f JOIN messages m ON m.rowid = f.rowid
		WHERE messages_fts MATCH ?
		ORDER BY m.created_at DESC LIMIT ?`, q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func prefixed(alias, cols string) string {
	parts := strings.Split(cols, ",")
	for i, p := range parts {
		parts[i] = alias + "." + strings.TrimSpace(p)
	}
	return strings.Join(parts, ", ")
}

func (s *DB) GetSummary(ctx context.Context, key string) (store.Summary, error) {
	sum := store.Summary{Key: key}
	var upTo, updated int64
	err := s.db.QueryRowContext(ctx, `SELECT text, up_to_id, up_to_at, updated_at FROM summaries WHERE key = ?`, key).
		Scan(&sum.Text, &sum.UpToID, &upTo, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return store.Summary{}, store.ErrNotFound
	}
	if err != nil {
		return store.Summary{}, err
	}
	sum.UpToAt, sum.UpdatedAt = fromMS(upTo), fromMS(updated)
	return sum, nil
}

func (s *DB) SaveSummary(ctx context.Context, sum store.Summary) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO summaries (key, text, up_to_id, up_to_at, updated_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET text = excluded.text, up_to_id = excluded.up_to_id,
		up_to_at = excluded.up_to_at, updated_at = excluded.updated_at`,
		sum.Key, sum.Text, sum.UpToID, ms(sum.UpToAt), ms(sum.UpdatedAt))
	return err
}

func (s *DB) ListNotes(ctx context.Context, agentHandle string) ([]store.Note, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, agent, text, created_at FROM notes WHERE agent = ? ORDER BY created_at, rowid`, agentHandle)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.Note{}
	for rows.Next() {
		var n store.Note
		var created int64
		if err := rows.Scan(&n.ID, &n.Agent, &n.Text, &created); err != nil {
			return nil, err
		}
		n.CreatedAt = fromMS(created)
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *DB) AddNote(ctx context.Context, n store.Note) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO notes (id, agent, text, created_at) VALUES (?, ?, ?, ?)`,
		n.ID, n.Agent, n.Text, ms(n.CreatedAt))
	return err
}

func (s *DB) DeleteNote(ctx context.Context, agentHandle, id string) error {
	q, args := `DELETE FROM notes WHERE id = ?`, []any{id}
	if agentHandle != "" {
		q, args = q+` AND agent = ?`, append(args, agentHandle)
	}
	res, err := s.db.ExecContext(ctx, q, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return store.ErrNotFound
	}
	return nil
}

func (s *DB) ListRoutines(ctx context.Context) ([]store.Routine, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT data FROM routines ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.Routine{}
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var r store.Routine
		if err := json.Unmarshal([]byte(data), &r); err != nil {
			return nil, fmt.Errorf("decode routine: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *DB) SaveRoutine(ctx context.Context, r store.Routine) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO routines (id, data, created_at) VALUES (?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET data = excluded.data`, r.ID, string(data), ms(r.CreatedAt))
	return err
}

func (s *DB) DeleteRoutine(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM routines WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return store.ErrNotFound
	}
	return nil
}

func (s *DB) ListNoteChanges(ctx context.Context, agentHandle string, limit int) ([]store.NoteChange, error) {
	if limit <= 0 {
		limit = store.MaxNoteChanges
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT data FROM note_changes WHERE agent = ? ORDER BY at DESC, rowid DESC LIMIT ?`, agentHandle, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.NoteChange{}
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var c store.NoteChange
		if err := json.Unmarshal([]byte(data), &c); err != nil {
			return nil, fmt.Errorf("decode note change: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *DB) SaveNoteChange(ctx context.Context, c store.NoteChange) error {
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO note_changes (id, agent, data, at) VALUES (?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET data = excluded.data`, c.ID, c.Agent, string(data), ms(c.At)); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM note_changes WHERE agent = ? AND id NOT IN
		(SELECT id FROM note_changes WHERE agent = ? ORDER BY at DESC, rowid DESC LIMIT ?)`,
		c.Agent, c.Agent, store.MaxNoteChanges)
	return err
}

func (s *DB) ListAsks(ctx context.Context) ([]store.Ask, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT data FROM asks ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.Ask{}
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var a store.Ask
		if err := json.Unmarshal([]byte(data), &a); err != nil {
			return nil, fmt.Errorf("decode ask: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *DB) AddAsk(ctx context.Context, a store.Ask) error {
	data, err := json.Marshal(a)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO asks (id, data, created_at) VALUES (?, ?, ?)
		ON CONFLICT(id) DO NOTHING`, a.ID, string(data), ms(a.CreatedAt))
	return err
}

func (s *DB) DeleteAsk(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM asks WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return store.ErrNotFound
	}
	return nil
}

func (s *DB) ListSkills(ctx context.Context) ([]store.Skill, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT data FROM skills ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.Skill{}
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var sk store.Skill
		if err := json.Unmarshal([]byte(data), &sk); err != nil {
			return nil, fmt.Errorf("decode skill: %w", err)
		}
		out = append(out, sk)
	}
	return out, rows.Err()
}

func (s *DB) SaveSkill(ctx context.Context, sk store.Skill) error {
	data, err := json.Marshal(sk)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO skills (id, data, created_at) VALUES (?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET data = excluded.data`, sk.ID, string(data), ms(sk.CreatedAt))
	return err
}

func (s *DB) DeleteSkill(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM skills WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM skill_files WHERE skill_id = ?`, id); err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return store.ErrNotFound
	}
	return nil
}

func (s *DB) SetSkillFiles(ctx context.Context, skillID string, files []store.SkillFile) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM skill_files WHERE skill_id = ?`, skillID); err != nil {
		return err
	}
	for _, f := range files {
		if _, err := tx.ExecContext(ctx, `INSERT INTO skill_files (skill_id, path, content) VALUES (?, ?, ?)`, skillID, f.Path, f.Content); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *DB) ListSkillFiles(ctx context.Context, skillID string) ([]store.SkillFile, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT path, length(CAST(content AS BLOB)) FROM skill_files WHERE skill_id = ? ORDER BY path`, skillID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.SkillFile{}
	for rows.Next() {
		var f store.SkillFile
		if err := rows.Scan(&f.Path, &f.Size); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *DB) SkillFile(ctx context.Context, skillID, path string) (store.SkillFile, error) {
	f := store.SkillFile{Path: path}
	err := s.db.QueryRowContext(ctx, `SELECT content FROM skill_files WHERE skill_id = ? AND path = ?`, skillID, path).Scan(&f.Content)
	if errors.Is(err, sql.ErrNoRows) {
		return f, store.ErrNotFound
	}
	f.Size = len(f.Content)
	return f, err
}

func (s *DB) AddDocument(ctx context.Context, d store.Document, chunks []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO documents (id, agent, name, size, chunks, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		d.ID, d.Agent, d.Name, d.Size, len(chunks), ms(d.CreatedAt)); err != nil {
		return err
	}
	for _, c := range chunks {
		if _, err := tx.ExecContext(ctx, `INSERT INTO document_chunks (text, document_id, agent) VALUES (?, ?, ?)`, c, d.ID, d.Agent); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *DB) ListDocuments(ctx context.Context, agentHandle string) ([]store.Document, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, agent, name, size, chunks, created_at FROM documents WHERE agent = ? ORDER BY created_at, name`, agentHandle)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.Document{}
	for rows.Next() {
		var d store.Document
		var created int64
		if err := rows.Scan(&d.ID, &d.Agent, &d.Name, &d.Size, &d.Chunks, &created); err != nil {
			return nil, err
		}
		d.CreatedAt = fromMS(created)
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *DB) DeleteDocument(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM documents WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return store.ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM document_chunks WHERE document_id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *DB) SearchDocuments(ctx context.Context, agentHandle, query string, limit int) ([]store.DocumentHit, error) {
	q := ftsAnyQuery(query)
	out := []store.DocumentHit{}
	if q == "" {
		return out, nil
	}
	if limit <= 0 {
		limit = 5
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT c.document_id, d.name, c.text
		FROM document_chunks c JOIN documents d ON d.id = c.document_id
		WHERE document_chunks MATCH ? AND c.agent = ?
		ORDER BY rank LIMIT ?`, q, agentHandle, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var h store.DocumentHit
		if err := rows.Scan(&h.DocumentID, &h.Name, &h.Text); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// NewerDatabaseError: the database was made by a newer Gotong. An older
// one must not use it (it doesn't know the newer tables and columns).
type NewerDatabaseError struct {
	Path       string
	Have, Know int
}

func (e *NewerDatabaseError) Error() string {
	return fmt.Sprintf("%s is from a newer Gotong (database version %d; this one knows up to %d): update gotong-server, or restore a backup made by this version", e.Path, e.Have, e.Know)
}

// Before-upgrade copies go to the backups folder next to the database.
const (
	upgradePrefix = "before-upgrade-"
	// KeepUpgradeBackups: the newest copies made before upgrades are kept.
	KeepUpgradeBackups = 3
)

// backupBeforeUpgrade copies the database (still at version from) to
// backups/before-upgrade-<from>-to-<to>-<time>.db and keeps the newest
// KeepUpgradeBackups such copies. It returns the copy's path.
func (s *DB) backupBeforeUpgrade(from, to int) (string, error) {
	dir := filepath.Join(filepath.Dir(s.path), "backups")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	dst := filepath.Join(dir, fmt.Sprintf("%s%d-to-%d-%s.db", upgradePrefix, from, to, time.Now().Format("20060102-150405.000")))
	if _, err := s.db.Exec("VACUUM INTO ?", dst); err != nil {
		os.Remove(dst)
		return "", err
	}
	os.Chmod(dst, 0o600)
	entries, err := os.ReadDir(dir)
	if err == nil {
		var old []os.DirEntry
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), upgradePrefix) && strings.HasSuffix(e.Name(), ".db") && !e.IsDir() {
				old = append(old, e)
			}
		}
		sort.Slice(old, func(i, j int) bool {
			a, _ := old[i].Info()
			b, _ := old[j].Info()
			if a == nil || b == nil {
				return old[i].Name() < old[j].Name()
			}
			return a.ModTime().Before(b.ModTime())
		})
		for len(old) > KeepUpgradeBackups {
			os.Remove(filepath.Join(dir, old[0].Name()))
			old = old[1:]
		}
	}
	return dst, nil
}

// BackupTo writes a consistent copy of the open database to dst, which must
// not exist yet. Safe while the app is running (VACUUM INTO).
func (s *DB) BackupTo(dst string) error {
	_, err := s.db.Exec("VACUUM INTO ?", dst)
	return err
}

// CopyFile writes a consistent copy of the database file src to dst, which
// must not exist yet. It also picks up changes still in src's WAL file.
func CopyFile(src, dst string) error {
	if _, err := os.Stat(src); err != nil {
		return err
	}
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	db, err := sql.Open("sqlite", "file:"+src+"?"+q.Encode())
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.Exec("VACUUM INTO ?", dst)
	return err
}

// QuickCheck runs SQLite's quick_check on the database file at path, read
// only. It returns nil when the file looks healthy.
func QuickCheck(path string) error {
	if _, err := os.Stat(path); err != nil {
		return err
	}
	q := url.Values{}
	q.Add("mode", "ro")
	q.Add("_pragma", "busy_timeout(5000)")
	db, err := sql.Open("sqlite", "file:"+path+"?"+q.Encode())
	if err != nil {
		return err
	}
	defer db.Close()
	rows, err := db.Query("PRAGMA quick_check")
	if err != nil {
		return err
	}
	defer rows.Close()
	var msgs []string
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			return err
		}
		msgs = append(msgs, m)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(msgs) == 1 && msgs[0] == "ok" {
		return nil
	}
	if len(msgs) > 3 {
		msgs = append(msgs[:3], "…")
	}
	return fmt.Errorf("%s", strings.Join(msgs, "; "))
}

// SchemaVersion returns the migration level of the database file at path
// without changing it.
func SchemaVersion(path string) (int, error) {
	if _, err := os.Stat(path); err != nil {
		return 0, err
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return 0, err
	}
	defer db.Close()
	var v int
	if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}
	return v, nil
}

// LatestSchema is the migration level this build creates and understands.
func LatestSchema() int { return len(migrations) }
