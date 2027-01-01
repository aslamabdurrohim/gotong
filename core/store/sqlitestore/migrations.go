package sqlitestore

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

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

	// 21: messages you saved (bookmarks) for the Saved list
	`ALTER TABLE messages ADD COLUMN saved_at INTEGER NOT NULL DEFAULT 0;
	 CREATE INDEX messages_saved ON messages(saved_at) WHERE saved_at > 0;`,

	// 22: timers: reminders about a message, and messages to send later
	`CREATE TABLE timers (
		id         TEXT PRIMARY KEY,
		channel_id TEXT NOT NULL,
		due_at     INTEGER NOT NULL,
		data       TEXT NOT NULL
	 );
	 CREATE INDEX timers_due ON timers(due_at);`,

	// 23: what an agent reply cost (filled from its run for older replies)
	// and which limit paused the work ("Paused by" cards)
	`ALTER TABLE messages ADD COLUMN cost_usd REAL NOT NULL DEFAULT 0;
	 ALTER TABLE messages ADD COLUMN model TEXT NOT NULL DEFAULT '';
	 ALTER TABLE messages ADD COLUMN steps INTEGER NOT NULL DEFAULT 0;
	 ALTER TABLE messages ADD COLUMN pause TEXT NOT NULL DEFAULT '';
	 CREATE INDEX IF NOT EXISTS runs_message ON runs(message_id) WHERE message_id != '';
	 UPDATE messages SET
		cost_usd = (SELECT r.cost_usd FROM runs r WHERE r.message_id = messages.id),
		model = (SELECT r.model FROM runs r WHERE r.message_id = messages.id),
		steps = (SELECT r.steps FROM runs r WHERE r.message_id = messages.id)
	 WHERE author_type = 'agent' AND EXISTS (SELECT 1 FROM runs r WHERE r.message_id = messages.id);`,

	// 24: agents as channel members (JSON list of handles). Existing
	// channels start with every agent that has replied there; the default
	// agent is a member anyway. And the "not in this channel" notice.
	`ALTER TABLE channels ADD COLUMN members TEXT NOT NULL DEFAULT '[]';
	 UPDATE channels SET members = COALESCE((SELECT json_group_array(author) FROM
		(SELECT DISTINCT author FROM messages WHERE channel_id = channels.id AND author_type = 'agent' ORDER BY author)), '[]')
	 WHERE kind = 'channel';
	 ALTER TABLE messages ADD COLUMN not_member TEXT NOT NULL DEFAULT '';`,

	// 25: a scheduled task's agent is a member of the task's channel (the
	// app adds it when the task is saved; this does it for older tasks).
	`UPDATE channels SET members = (SELECT json_group_array(h) FROM (
		SELECT value AS h FROM json_each(channels.members)
		UNION
		SELECT json_extract(r.data, '$.agent') FROM routines r
		 WHERE json_extract(r.data, '$.channelId') = channels.id AND COALESCE(json_extract(r.data, '$.agent'), '') != ''
		ORDER BY h))
	 WHERE kind = 'channel' AND EXISTS (SELECT 1 FROM routines r WHERE json_extract(r.data, '$.channelId') = channels.id
		AND COALESCE(json_extract(r.data, '$.agent'), '') != '');`,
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
