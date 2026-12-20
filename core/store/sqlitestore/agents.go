package sqlitestore

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/store"
)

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
