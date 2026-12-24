package sqlitestore

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/store"
)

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
	// A message lists its files as JSON: {"id":"file_…",…}; a reply's tool
	// steps list the pictures its tools returned the same way.
	res, err := s.db.ExecContext(ctx, `DELETE FROM files WHERE created_at < ? AND NOT EXISTS (
		SELECT 1 FROM messages m WHERE (m.files != '' AND instr(m.files, '"id":"' || files.id || '"') > 0)
			OR (m.tools != '' AND instr(m.tools, '"id":"' || files.id || '"') > 0))`, ms(before))
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

func (s *DB) DeleteFile(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM files WHERE id = ?`, id)
	return err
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
