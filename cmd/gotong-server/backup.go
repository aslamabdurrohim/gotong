package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aslamabdurrohim/gotong/core/backend"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/store/sqlitestore"
)

const (
	backupPrefix = "gotong-"
	backupStamp  = "20060102-150405.000" // sorts by time; ms avoids clashes
)

// backupNow writes a dated copy of the database into dir/backups and keeps
// the newest keep copies (0 = keep all).
func backupNow(dataDir, backupDir string, keep int) (string, error) {
	if backupDir == "" {
		backupDir = filepath.Join(dataDir, "backups")
	}
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return "", err
	}
	dst := filepath.Join(backupDir, backupPrefix+time.Now().Format(backupStamp)+".db")
	if err := sqlitestore.CopyFile(config.DBPath(dataDir), dst); err != nil {
		return "", err
	}
	os.Chmod(dst, 0o600)
	if keep > 0 {
		old, _ := listBackups(backupDir)
		for len(old) > keep {
			os.Remove(filepath.Join(backupDir, old[0]))
			old = old[1:]
		}
	}
	return dst, nil
}

// listBackups returns backup file names, oldest first.
func listBackups(dir string) ([]string, error) {
	es, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range es {
		if n := e.Name(); strings.HasPrefix(n, backupPrefix) && strings.HasSuffix(n, ".db") && !e.IsDir() {
			out = append(out, n)
		}
	}
	sort.Strings(out) // the date in the name sorts by time
	return out, nil
}

// lastBackup returns the time of the newest backup, or zero.
func lastBackup(dir string) time.Time {
	names, err := listBackups(dir)
	if err != nil || len(names) == 0 {
		return time.Time{}
	}
	n := strings.TrimSuffix(strings.TrimPrefix(names[len(names)-1], backupPrefix), ".db")
	t, _ := time.ParseInLocation(backupStamp, n, time.Local)
	return t
}

// autoBackup makes a backup when the last one is a day old, checking hourly.
func autoBackup(ctx context.Context, dataDir, backupDir string, keep int) {
	if backupDir == "" {
		backupDir = filepath.Join(dataDir, "backups")
	}
	check := func() {
		if time.Since(lastBackup(backupDir)) < 24*time.Hour {
			return
		}
		if path, err := backupNow(dataDir, backupDir, keep); err != nil {
			log.Printf("backup failed: %v", err)
		} else {
			log.Printf("backup: %s", path)
		}
	}
	check()
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			check()
		}
	}
}

func backupCmd(dataDir string, args []string) {
	fs := flag.NewFlagSet("backup", flag.ExitOnError)
	dir := fs.String("dir", "", "backup folder (default: <data folder>/backups)")
	keep := fs.Int("keep", 14, "how many backups to keep (0 = all)")
	fs.Parse(args)
	path, err := backupNow(dataDir, *dir, *keep)
	if err != nil {
		fatal(err)
	}
	fmt.Println("Backup written:", path)
}

// serverBackups lets the app make a backup ("Back up now" in Settings) and
// list them. Backups stay on this computer, in the daily backups' folder.
type serverBackups struct {
	dataDir, dir string
	keep         int // 0 = keep all
	mu           sync.Mutex
	last         time.Time
}

func newServerBackups(dataDir, dir string, keep int) *serverBackups {
	if dir == "" {
		dir = filepath.Join(dataDir, "backups")
	}
	return &serverBackups{dataDir: dataDir, dir: dir, keep: keep}
}

// backupGap: "Back up now" twice within this time makes only one copy, so
// quick taps don't push the older daily backups out.
const backupGap = time.Minute

func (s *serverBackups) Now() (backend.Backup, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if since := time.Since(s.last); since < backupGap {
		return backend.Backup{}, fmt.Errorf("a backup was made %d seconds ago; try again in a minute", int(since.Seconds()))
	}
	path, err := backupNow(s.dataDir, s.dir, s.keep)
	if err != nil {
		log.Printf("backup failed: %v", err)
		return backend.Backup{}, err
	}
	s.last = time.Now()
	log.Printf("backup (from the app): %s", path)
	return backupInfo(s.dir, filepath.Base(path))
}

func (s *serverBackups) List() (backend.Backups, error) {
	out := backend.Backups{Folder: s.dir, Keep: s.keep, DBSize: dbSize(s.dataDir)}
	names, err := listBackups(s.dir)
	if err != nil && !os.IsNotExist(err) {
		return out, err
	}
	for i := len(names) - 1; i >= 0; i-- {
		if b, err := backupInfo(s.dir, names[i]); err == nil {
			out.List = append(out.List, b)
			out.BackupsSize += b.Size
		}
	}
	return out, nil
}

// dbSize is the database file plus its write-ahead log (-wal), which holds
// recent changes until SQLite copies them into the file.
func dbSize(dataDir string) int64 {
	var n int64
	for _, p := range []string{config.DBPath(dataDir), config.DBPath(dataDir) + "-wal"} {
		if fi, err := os.Stat(p); err == nil {
			n += fi.Size()
		}
	}
	return n
}

func backupInfo(dir, name string) (backend.Backup, error) {
	fi, err := os.Stat(filepath.Join(dir, name))
	if err != nil {
		return backend.Backup{}, err
	}
	at, err := time.ParseInLocation(backupStamp, strings.TrimSuffix(strings.TrimPrefix(name, backupPrefix), ".db"), time.Local)
	if err != nil {
		at = fi.ModTime()
	}
	return backend.Backup{Name: name, Size: fi.Size(), At: at}, nil
}

// Read returns a piece of a backup for a download. Only a name that List
// shows is read, so nothing else on the server can be.
func (s *serverBackups) Read(name string, offset int64, max int) ([]byte, int64, error) {
	names, err := listBackups(s.dir)
	if err != nil {
		return nil, 0, err
	}
	found := false
	for _, n := range names {
		if n == name {
			found = true
			break
		}
	}
	if !found || name != filepath.Base(name) {
		return nil, 0, fmt.Errorf("no backup named %q", name)
	}
	f, err := os.Open(filepath.Join(s.dir, name))
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	if offset < 0 || offset > fi.Size() {
		return nil, 0, fmt.Errorf("offset %d is outside the file (%d bytes)", offset, fi.Size())
	}
	buf := make([]byte, min(int64(max), fi.Size()-offset))
	n, err := f.ReadAt(buf, offset)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, 0, err
	}
	return buf[:n], fi.Size(), nil
}
