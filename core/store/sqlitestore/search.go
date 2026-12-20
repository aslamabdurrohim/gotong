package sqlitestore

import (
	"context"
	"strings"
	"unicode"

	"github.com/aslamabdurrohim/gotong/core/store"
)

// ftsQuery turns user input into a safe FTS5 query: every word becomes a
// quoted prefix term ("word"*), so all words must match and FTS5 syntax
// characters in the input cannot cause errors.
// ftsQuery turns user text into an FTS5 query where every word must match
// (prefix match, quotes escaped so no FTS syntax gets through).
func ftsQuery(q string) string { return ftsTerms(q, " ") }

// ftsAnyQuery matches chunks with any of the words; ranking (bm25) puts the
// chunks with the most and rarest words first. Used for knowledge search,
// where a model often asks in full sentences ("what is the wifi password").
func ftsAnyQuery(q string) string { return ftsTerms(q, " OR ") }

func ftsTerms(q, sep string) string {
	var terms []string
	for _, w := range strings.Fields(q) {
		w = strings.TrimFunc(w, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
		if w == "" {
			continue // only punctuation: FTS5 would reject an empty phrase
		}
		w = strings.ReplaceAll(w, `"`, `""`)
		terms = append(terms, `"`+w+`"*`)
	}
	return strings.Join(terms, sep)
}

func (s *DB) Search(ctx context.Context, query string, limit int) ([]store.Message, error) {
	q := ftsQuery(query)
	out := []store.Message{}
	if q == "" {
		return out, nil
	}
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+prefixed("m", messageCols)+`
		FROM messages_fts f JOIN messages m ON m.rowid = f.rowid
		WHERE messages_fts MATCH ?
		ORDER BY m.created_at DESC LIMIT ?`, q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func prefixed(alias, cols string) string {
	parts := strings.Split(cols, ",")
	for i, p := range parts {
		parts[i] = alias + "." + strings.TrimSpace(p)
	}
	return strings.Join(parts, ", ")
}
