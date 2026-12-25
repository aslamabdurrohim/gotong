package sqlitestore

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/aslamabdurrohim/gotong/core/store"
)

func (s *DB) AddTimer(ctx context.Context, t store.Timer) error {
	data, err := json.Marshal(t)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO timers (id, channel_id, due_at, data) VALUES (?, ?, ?, ?)`,
		t.ID, t.ChannelID, ms(t.DueAt), string(data))
	return err
}

func (s *DB) ListTimers(ctx context.Context) ([]store.Timer, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT data FROM timers ORDER BY due_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.Timer{}
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var t store.Timer
		if err := json.Unmarshal([]byte(data), &t); err != nil {
			return nil, fmt.Errorf("decode timer: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *DB) DeleteTimer(ctx context.Context, id string) error {
	return mustAffect(s.db.ExecContext(ctx, `DELETE FROM timers WHERE id = ?`, id))
}
