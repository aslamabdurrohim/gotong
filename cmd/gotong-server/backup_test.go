package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/store/sqlitestore"
)

func TestListAndLastBackup(t *testing.T) {
	dir := t.TempDir()
	if !lastBackup(dir).IsZero() {
		t.Fatal("empty folder has no backup")
	}
	for _, n := range []string{"gotong-20261201-030000.000.db", "gotong-20261202-030000.250.db", "notes.txt", "gotong-x.tmp"} {
		os.WriteFile(filepath.Join(dir, n), nil, 0o600)
	}
	names, _ := listBackups(dir)
	if len(names) != 2 || names[0] != "gotong-20261201-030000.000.db" {
		t.Fatalf("names %v", names)
	}
	want := time.Date(2026, 12, 2, 3, 0, 0, 250e6, time.Local)
	if got := lastBackup(dir); !got.Equal(want) {
		t.Fatalf("last %v, want %v", got, want)
	}
}

func TestTakeDataFlag(t *testing.T) {
	t.Setenv("GOTONG_HOME", "")
	got := takeDataFlag([]string{"gotong-server", "-data", "/srv/g", "token", "list"})
	if len(got) != 3 || got[1] != "token" || os.Getenv("GOTONG_HOME") != "/srv/g" {
		t.Fatalf("got %v home %q", got, os.Getenv("GOTONG_HOME"))
	}
	got = takeDataFlag([]string{"gotong-server", "-addr", "x", "--data=/d"})
	if len(got) != 3 || os.Getenv("GOTONG_HOME") != "/d" {
		t.Fatalf("got %v home %q", got, os.Getenv("GOTONG_HOME"))
	}
}

func TestServerBackups(t *testing.T) {
	data := t.TempDir()
	db, err := sqlitestore.Open(config.DBPath(data))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	b := newServerBackups(data, "", 2)
	if l, err := b.List(); err != nil || len(l.List) != 0 || l.Folder != filepath.Join(data, "backups") {
		t.Fatalf("empty list = %+v, %v", l, err)
	}
	made, err := b.Now()
	if err != nil || made.Size == 0 || !strings.HasPrefix(made.Name, "gotong-") || time.Since(made.At) > time.Minute {
		t.Fatalf("backup = %+v, %v", made, err)
	}
	if _, err := b.Now(); err == nil || !strings.Contains(err.Error(), "try again") {
		t.Errorf("second backup at once: %v", err)
	}
	// Older ones, then the newest comes first and only keep (2) stay after the next backup.
	for _, n := range []string{"gotong-20261201-030000.000.db", "gotong-20261202-030000.000.db"} {
		os.WriteFile(filepath.Join(b.dir, n), []byte("x"), 0o600)
	}
	l, _ := b.List()
	if len(l.List) != 3 || l.List[0].Name != made.Name || l.Keep != 2 {
		t.Fatalf("list = %+v", l)
	}
	b.last = time.Time{}
	if _, err := b.Now(); err != nil {
		t.Fatal(err)
	}
	if l, _ := b.List(); len(l.List) != 2 {
		t.Errorf("kept %d backups, want 2", len(l.List))
	}
}
