package sqlitestore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/aslamabdurrohim/gotong/core/store"
)

const messageCols = `id, channel_id, thread_root_id, author_type, author, text, status, created_at, tools, stop_limit, files, edited_at, reactions, pinned_at, saved_at, cost_usd, model, steps, pause, not_member`

func scanMessage(row interface{ Scan(...any) error }, extra ...any) (store.Message, error) {
	var m store.Message
	var created int64
	var tools, files, reactions string
	var edited, pinned, saved int64
	var pause, notMember string
	dest := append([]any{&m.ID, &m.ChannelID, &m.ThreadRootID, &m.AuthorType, &m.Author, &m.Text, &m.Status, &created, &tools, &m.Limit, &files, &edited, &reactions, &pinned, &saved,
		&m.CostUSD, &m.Model, &m.Steps, &pause, &notMember}, extra...)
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
	if saved > 0 {
		t := fromMS(saved)
		m.SavedAt = &t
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
	if err == nil && pause != "" {
		var p store.Pause
		if json.Unmarshal([]byte(pause), &p) == nil {
			m.Pause = &p
		}
	}
	if err == nil && notMember != "" {
		var nm store.NotMember
		if json.Unmarshal([]byte(notMember), &nm) == nil {
			m.NotMember = &nm
		}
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
	pause := ""
	if m.Pause != nil {
		b, err := json.Marshal(m.Pause)
		if err != nil {
			return err
		}
		pause = string(b)
	}
	notMember, err := notMemberJSON(m.NotMember)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO messages (`+messageCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.ChannelID, m.ThreadRootID, m.AuthorType, m.Author, m.Text, m.Status, ms(m.CreatedAt), tools, m.Limit, files, editedMS(m.EditedAt),
		reactions, editedMS(m.PinnedAt), editedMS(m.SavedAt), m.CostUSD, m.Model, m.Steps, pause, notMember)
	return err
}

func notMemberJSON(nm *store.NotMember) (string, error) {
	if nm == nil {
		return "", nil
	}
	b, err := json.Marshal(nm)
	return string(b), err
}

func (s *DB) SetNotMember(ctx context.Context, id string, nm *store.NotMember) error {
	v, err := notMemberJSON(nm)
	if err != nil {
		return err
	}
	return mustAffect(s.db.ExecContext(ctx, `UPDATE messages SET not_member = ? WHERE id = ?`, v, id))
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
	res, err := s.db.ExecContext(ctx, `UPDATE messages SET text = '', files = '', reactions = '', pinned_at = 0, saved_at = 0, status = ? WHERE id = ?`, store.StatusDeleted, id)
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

func (s *DB) SetSaved(ctx context.Context, id string, at *time.Time) error {
	return mustAffect(s.db.ExecContext(ctx, `UPDATE messages SET saved_at = ? WHERE id = ?`, editedMS(at), id))
}

func (s *DB) ListSaved(ctx context.Context, limit int) ([]store.Message, error) {
	rows, err := s.rd.QueryContext(ctx, `SELECT `+messageCols+` FROM messages
		WHERE saved_at > 0 ORDER BY saved_at DESC LIMIT ?`, limit)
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

func (s *DB) ListPinned(ctx context.Context, channelID string) ([]store.Message, error) {
	rows, err := s.rd.QueryContext(ctx, `SELECT `+messageCols+` FROM messages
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

func (s *DB) GetMessage(ctx context.Context, id string) (store.Message, error) {
	m, err := scanMessage(s.rd.QueryRowContext(ctx, `SELECT `+messageCols+` FROM messages WHERE id = ?`, id))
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
	rows, err := s.rd.QueryContext(ctx, `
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
	rows, err := s.rd.QueryContext(ctx, `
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

func (s *DB) ListAsks(ctx context.Context) ([]store.Ask, error) {
	rows, err := s.rd.QueryContext(ctx, `SELECT data FROM asks ORDER BY created_at, id`)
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
