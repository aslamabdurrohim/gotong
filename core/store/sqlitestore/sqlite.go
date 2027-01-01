// Package sqlitestore is the SQLite implementation of store.Store, using
// the pure-Go modernc.org/sqlite driver (no CGO).
package sqlitestore

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/store"
	_ "modernc.org/sqlite"
)

// DB is a SQLite-backed store.
type DB struct {
	db   *sql.DB // the one writer (and migrations)
	rd   *sql.DB // readers: a slow read doesn't make writes wait
	path string
}

var _ store.Store = (*DB)(nil)

// Open opens (or creates) the database file and applies migrations.
func Open(path string) (*DB, error) {
	q := url.Values{}
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "foreign_keys(1)")
	// With WAL, NORMAL is safe (a power cut can lose the last moment of
	// work, never corrupt the file) and saves a disk flush per write.
	q.Add("_pragma", "synchronous(NORMAL)")
	db, err := sql.Open("sqlite", "file:"+path+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	// One writer: SQLite allows one at a time anyway.
	db.SetMaxOpenConns(1)
	s := &DB{db: db, path: path}
	if err := s.migrate(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	// Readers: WAL lets them read while the writer writes, so an export,
	// a backup listing or a long search doesn't hold up sending a message.
	// query_only makes a write through them fail instead of slipping past
	// the single writer.
	r := url.Values{}
	r.Add("_pragma", "busy_timeout(5000)")
	r.Add("_pragma", "foreign_keys(1)")
	r.Add("_pragma", "query_only(1)")
	rd, err := sql.Open("sqlite", "file:"+path+"?"+r.Encode())
	if err != nil {
		db.Close()
		return nil, err
	}
	rd.SetMaxOpenConns(readers)
	s.rd = rd
	return s, nil
}

// readers is how many reads can run at the same time.
const readers = 4

// Close closes the database.
func (s *DB) Close() error {
	rerr := s.rd.Close()
	if err := s.db.Close(); err != nil {
		return err
	}
	return rerr
}

func ms(t time.Time) int64 { return t.UnixMilli() }

func fromMS(v int64) time.Time { return time.UnixMilli(v) }

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// mustAffect turns "no row changed" into ErrNotFound.
func mustAffect(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return store.ErrNotFound
	}
	return nil
}

// BackupTo writes a consistent copy of the open database to dst, which must
// not exist yet. Safe while the app is running (VACUUM INTO).
func (s *DB) BackupTo(dst string) error {
	_, err := s.db.Exec("VACUUM INTO ?", dst)
	return err
}

// CopyFile writes a consistent copy of the database file src to dst, which
// must not exist yet. It also picks up changes still in src's WAL file.
func CopyFile(src, dst string) error {
	if _, err := os.Stat(src); err != nil {
		return err
	}
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	db, err := sql.Open("sqlite", "file:"+src+"?"+q.Encode())
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.Exec("VACUUM INTO ?", dst)
	return err
}

// QuickCheck runs SQLite's quick_check on the database file at path, read
// only. It returns nil when the file looks healthy.
func QuickCheck(path string) error {
	if _, err := os.Stat(path); err != nil {
		return err
	}
	q := url.Values{}
	q.Add("mode", "ro")
	q.Add("_pragma", "busy_timeout(5000)")
	db, err := sql.Open("sqlite", "file:"+path+"?"+q.Encode())
	if err != nil {
		return err
	}
	defer db.Close()
	rows, err := db.Query("PRAGMA quick_check")
	if err != nil {
		return err
	}
	defer rows.Close()
	var msgs []string
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			return err
		}
		msgs = append(msgs, m)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(msgs) == 1 && msgs[0] == "ok" {
		return nil
	}
	if len(msgs) > 3 {
		msgs = append(msgs[:3], "…")
	}
	return fmt.Errorf("%s", strings.Join(msgs, "; "))
}
