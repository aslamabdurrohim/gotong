package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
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
