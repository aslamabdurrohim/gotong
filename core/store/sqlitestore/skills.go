package sqlitestore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/aslamabdurrohim/gotong/core/store"
)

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
