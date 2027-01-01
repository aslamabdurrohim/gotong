package sqlitestore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/aslamabdurrohim/gotong/core/store"
)

const channelCols = `id, kind, name, topic, dm_agent, default_agent, archived, created_at, project, members`

func scanChannel(row interface{ Scan(...any) error }) (store.Channel, error) {
	var c store.Channel
	var archived int
	var created int64
	var members string
	err := row.Scan(&c.ID, &c.Kind, &c.Name, &c.Topic, &c.DMAgent, &c.DefaultAgent, &archived, &created, &c.Project, &members)
	c.Archived, c.CreatedAt = archived != 0, fromMS(created)
	if err == nil && members != "" && members != "[]" {
		_ = json.Unmarshal([]byte(members), &c.Members)
	}
	return c, err
}

func (s *DB) ListChannels(ctx context.Context) ([]store.Channel, error) {
	rows, err := s.rd.QueryContext(ctx, `SELECT `+channelCols+` FROM channels ORDER BY created_at, rowid`)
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
	c, err := scanChannel(s.rd.QueryRowContext(ctx, `SELECT `+channelCols+` FROM channels WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return c, store.ErrNotFound
	}
	return c, err
}

func (s *DB) CreateChannel(ctx context.Context, c store.Channel) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO channels (`+channelCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Kind, c.Name, c.Topic, c.DMAgent, c.DefaultAgent, boolInt(c.Archived), ms(c.CreatedAt), c.Project, membersJSON(c.Members))
	return err
}

func membersJSON(members []string) string {
	if len(members) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(members)
	return string(b)
}

func (s *DB) SetChannelMembers(ctx context.Context, id string, members []string) error {
	return mustAffect(s.db.ExecContext(ctx, `UPDATE channels SET members = ? WHERE id = ?`, membersJSON(members), id))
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
	rows, err := s.rd.QueryContext(ctx, `SELECT m.channel_id, COUNT(*) FROM messages m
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

// ListUnread returns the newest perChannel unread agent messages of each
// channel (as UnreadCounts counts them), by channel, oldest first.
func (s *DB) ListUnread(ctx context.Context, perChannel int) ([]store.Message, error) {
	rows, err := s.rd.QueryContext(ctx, `SELECT `+messageCols+` FROM (
		SELECT m.*, ROW_NUMBER() OVER (PARTITION BY m.channel_id ORDER BY m.created_at DESC, m.id DESC) AS rn
		FROM messages m JOIN channels c ON c.id = m.channel_id
		WHERE m.created_at > c.read_at AND m.author_type = 'agent' AND m.status != ?)
		WHERE rn <= ? ORDER BY channel_id, created_at, id`, store.StatusDeleted, perChannel)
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

// DeleteChannel removes a channel and everything in it, in one transaction.
func (s *DB) SetChannelProject(ctx context.Context, id, project string) error {
	return mustAffect(s.db.ExecContext(ctx, `UPDATE channels SET project = ? WHERE id = ?`, project, id))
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
		`DELETE FROM timers WHERE channel_id = ?1`,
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
