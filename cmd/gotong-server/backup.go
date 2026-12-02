package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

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
