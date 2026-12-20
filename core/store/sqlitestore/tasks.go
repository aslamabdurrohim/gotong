package sqlitestore

import (
	"context"
	"database/sql"
	"errors"

	"github.com/aslamabdurrohim/gotong/core/store"
)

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
