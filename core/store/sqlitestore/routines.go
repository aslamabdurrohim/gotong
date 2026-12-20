package sqlitestore

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/aslamabdurrohim/gotong/core/store"
)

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
