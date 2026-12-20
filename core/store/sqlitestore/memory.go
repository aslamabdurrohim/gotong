package sqlitestore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/aslamabdurrohim/gotong/core/store"
)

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
