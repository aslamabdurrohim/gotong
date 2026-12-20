package sqlitestore

import (
	"context"

	"github.com/aslamabdurrohim/gotong/core/store"
)

func (s *DB) AddDocument(ctx context.Context, d store.Document, chunks []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO documents (id, agent, name, size, chunks, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		d.ID, d.Agent, d.Name, d.Size, len(chunks), ms(d.CreatedAt)); err != nil {
		return err
	}
	for _, c := range chunks {
		if _, err := tx.ExecContext(ctx, `INSERT INTO document_chunks (text, document_id, agent) VALUES (?, ?, ?)`, c, d.ID, d.Agent); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *DB) ListDocuments(ctx context.Context, agentHandle string) ([]store.Document, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, agent, name, size, chunks, created_at FROM documents WHERE agent = ? ORDER BY created_at, name`, agentHandle)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.Document{}
	for rows.Next() {
		var d store.Document
		var created int64
		if err := rows.Scan(&d.ID, &d.Agent, &d.Name, &d.Size, &d.Chunks, &created); err != nil {
			return nil, err
		}
		d.CreatedAt = fromMS(created)
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *DB) DeleteDocument(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM documents WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return store.ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM document_chunks WHERE document_id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *DB) SearchDocuments(ctx context.Context, agentHandle, query string, limit int) ([]store.DocumentHit, error) {
	q := ftsAnyQuery(query)
	out := []store.DocumentHit{}
	if q == "" {
		return out, nil
	}
	if limit <= 0 {
		limit = 5
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT c.document_id, d.name, c.text
		FROM document_chunks c JOIN documents d ON d.id = c.document_id
		WHERE document_chunks MATCH ? AND c.agent = ?
		ORDER BY rank LIMIT ?`, q, agentHandle, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var h store.DocumentHit
		if err := rows.Scan(&h.DocumentID, &h.Name, &h.Text); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}
