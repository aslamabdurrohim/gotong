package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/mcphost"
	"github.com/aslamabdurrohim/gotong/core/store"
	"github.com/aslamabdurrohim/gotong/core/store/sqlitestore"
)

// oldServer makes a data folder with one channel and message, MCP servers
// that work in ~/lab, keys and devices (which must not travel), and the lab.
func oldServer(t *testing.T, home string) string {
	t.Helper()
	data := filepath.Join(home, "Library", "Gotong Server")
	os.MkdirAll(data, 0o700)
	db, err := sqlitestore.Open(config.DBPath(data))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	db.CreateChannel(ctx, store.Channel{ID: "c", Kind: store.KindChannel, Name: "tasks", CreatedAt: time.Now()})
	db.AddMessage(ctx, store.Message{ID: "m1", ChannelID: "c", AuthorType: "user", Author: "you", Text: "hello team", Status: "done", CreatedAt: time.Now()})
	db.Close()

	lab := filepath.Join(home, "lab")
	os.MkdirAll(filepath.Join(lab, "proj", "bin"), 0o755)
	os.WriteFile(filepath.Join(lab, "proj", "main.go"), []byte("package main\n"), 0o644)
	os.WriteFile(filepath.Join(lab, "proj", "bin", "tool"), []byte("#!/bin/sh\n"), 0o755)
	os.WriteFile(filepath.Join(lab, "tasks.json"), []byte(`{"tasks":[]}`), 0o644)
	os.Symlink("main.go", filepath.Join(lab, "proj", "link.go"))

	cfg := mcphost.Config{MCPServers: map[string]mcphost.ServerConfig{
		"files":   {Command: "npx", Args: []string{"-y", "server-filesystem", filepath.Join(lab, "proj")}},
		"tasks":   {Command: filepath.Join(lab, "proj", "bin", "tool"), Env: map[string]string{"TASKS_FILE": filepath.Join(lab, "tasks.json")}},
		"web":     {URL: "https://example.com/mcp"},
		"gotools": {Command: filepath.Join(home, ".gotong", "lib", "gotong-server"), Args: []string{"gotools", filepath.Join(lab, "proj")}},
	}}
	if err := mcphost.SaveConfig(filepath.Join(data, "mcp.json"), cfg); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(data, "settings.json"), []byte(`{"maxHops":6}`), 0o600)
	os.WriteFile(filepath.Join(data, "secrets.json"), []byte(`{"openrouter":"sk-secret"}`), 0o600)
	os.WriteFile(filepath.Join(data, "devices.json"), []byte(`[{"name":"phone"}]`), 0o600)
	return data
}

func TestExportRestore(t *testing.T) {
	root := t.TempDir()
	homeA, homeB := filepath.Join(root, "a"), filepath.Join(root, "b")
	os.MkdirAll(homeB, 0o755)
	dataA := oldServer(t, homeA)

	folders := collapseFolders(workspaceFolders(dataA, homeA))
	if len(folders) != 1 || folders[0] != filepath.Join(homeA, "lab") {
		t.Fatalf("workspaces = %v, want [~/lab]", folders)
	}
	t.Setenv("HOME", homeA)
	file := filepath.Join(root, "backup.tar.gz")
	m, err := exportBackup(dataA, file, folders)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Workspaces) != 1 || m.Workspaces[0].Files != 3 || m.Workspaces[0].Skipped != 1 {
		t.Errorf("workspace = %+v", m.Workspaces)
	}
	for _, f := range m.Files {
		if f.Name == "secrets.json" || f.Name == "devices.json" {
			t.Errorf("%s must not be in the backup", f.Name)
		}
	}
	if st, _ := os.Stat(file); st.Mode().Perm() != 0o600 {
		t.Errorf("backup mode %v", st.Mode().Perm())
	}

	// The new machine.
	dataB := filepath.Join(homeB, "gotong-data")
	res, err := restoreBackup(dataB, homeB, file, false)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sqlitestore.Open(config.DBPath(dataB))
	if err != nil {
		t.Fatal(err)
	}
	msgs, _ := db.ListMessages(context.Background(), "c", 10)
	db.Close()
	if len(msgs) != 1 || msgs[0].Text != "hello team" {
		t.Errorf("messages = %+v", msgs)
	}
	if fileExists(filepath.Join(dataB, "secrets.json")) || fileExists(filepath.Join(dataB, "devices.json")) {
		t.Error("keys or devices came along")
	}
	if b, _ := os.ReadFile(filepath.Join(dataB, "settings.json")); string(b) != `{"maxHops":6}` {
		t.Errorf("settings = %s", b)
	}
	labB := filepath.Join(homeB, "lab")
	if len(res.placed) != 1 || res.placed[0][1] != labB {
		t.Errorf("placed = %v", res.placed)
	}
	if b, _ := os.ReadFile(filepath.Join(labB, "tasks.json")); string(b) != `{"tasks":[]}` {
		t.Errorf("tasks.json = %q", b)
	}
	if st, err := os.Stat(filepath.Join(labB, "proj", "bin", "tool")); err != nil || st.Mode().Perm()&0o100 == 0 {
		t.Errorf("program lost its exec bit: %v", err)
	}
	cfg, _ := mcphost.LoadConfig(filepath.Join(dataB, "mcp.json"))
	if got := cfg.MCPServers["files"].Args[2]; got != filepath.Join(labB, "proj") {
		t.Errorf("files arg = %s", got)
	}
	if got := cfg.MCPServers["tasks"].Env["TASKS_FILE"]; got != filepath.Join(labB, "tasks.json") {
		t.Errorf("TASKS_FILE = %s", got)
	}
	if self, _ := os.Executable(); cfg.MCPServers["gotools"].Command != self {
		t.Errorf("gotools command = %s, want this program %s", cfg.MCPServers["gotools"].Command, self)
	}
	if cfg.MCPServers["web"].URL != "https://example.com/mcp" {
		t.Error("URL server changed")
	}

	// Again: data and lab are there now, so it needs -force, and the old
	// ones are kept aside.
	if _, err := restoreBackup(dataB, homeB, file, false); err == nil || !strings.Contains(err.Error(), "-force") {
		t.Fatalf("second restore without -force: %v", err)
	}
	res, err = restoreBackup(dataB, homeB, file, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.saved) != 2 || !fileExists(filepath.Join(res.saved[0], "gotong.db")) {
		t.Errorf("kept aside: %v", res.saved)
	}
}

func TestRestoreRefusesBadBackups(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "a")
	data := oldServer(t, home)
	t.Setenv("HOME", home)
	good := filepath.Join(root, "good.tar.gz")
	m, err := exportBackup(data, good, nil)
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]string{}
	for _, f := range m.Files {
		paths[f.Name] = filepath.Join(data, f.Name)
	}
	db := filepath.Join(root, "copy.db")
	sqlitestore.CopyFile(config.DBPath(data), db)
	paths["gotong.db"] = db

	write := func(name string, m backupManifest) string {
		p := filepath.Join(root, name)
		f, _ := os.Create(p)
		if err := writeBackup(f, m, paths); err != nil {
			t.Fatal(err)
		}
		f.Close()
		return p
	}
	newer := m
	newer.Schema = sqlitestore.LatestSchema() + 1
	damaged := m
	damaged.Files = append([]backupManifestFile(nil), m.Files...)
	damaged.Files[0].SHA256 = strings.Repeat("0", 64)

	// A file that tries to write outside its workspace.
	evil := filepath.Join(root, "evil.tar.gz")
	{
		f, _ := os.Create(evil)
		gz := gzip.NewWriter(f)
		tw := tar.NewWriter(gz)
		em := m
		em.Files = nil
		em.Workspaces = []backupWorkspace{{Index: 0, Path: filepath.Join(home, "lab"), Files: 1}}
		// manifest without the db is refused anyway; keep the db to reach the entry
		em.Files = m.Files[:1]
		mj := mustJSON(t, em)
		writeTarFile(tw, "manifest.json", strings.NewReader(mj), int64(len(mj)), 0o600)
		writeTarFile(tw, "workspace/0/../../escape", strings.NewReader("x"), 1, 0o644)
		tw.Close()
		gz.Close()
		f.Close()
	}
	// A workspace aimed at a hidden folder (e.g. ~/.ssh).
	ssh := m
	ssh.Workspaces = []backupWorkspace{{Index: 0, Path: filepath.Join(home, ".ssh")}}
	notGz := filepath.Join(root, "plain.txt")
	os.WriteFile(notGz, []byte("hello"), 0o600)

	for name, file := range map[string]string{
		"newer schema": write("newer.tar.gz", newer),
		"bad checksum": write("damaged.tar.gz", damaged),
		"path escape":  evil,
		"into ~/.ssh":  write("ssh.tar.gz", ssh),
		"not a backup": notGz,
	} {
		target := filepath.Join(root, "restore-"+strings.ReplaceAll(name, " ", "-"))
		if _, err := restoreBackup(target, filepath.Join(root, "home-"+name), file, false); err == nil {
			t.Errorf("%s: restored", name)
		}
		if fileExists(config.DBPath(target)) {
			t.Errorf("%s: wrote a database before refusing", name)
		}
	}
	if fileExists(filepath.Join(root, "home-into ~/.ssh", ".ssh")) {
		t.Error("restore made ~/.ssh")
	}
	if fileExists(filepath.Join(root, "escape")) || fileExists(filepath.Join(home, "escape")) {
		t.Error("an entry escaped its workspace")
	}
}

func TestWorkspaceEntry(t *testing.T) {
	ok := map[string]string{"workspace/0/a.go": "a.go", "workspace/1/sub/b/": "sub/b"}
	for in, rel := range ok {
		if _, got, good := workspaceEntry(in, 2); !good || got != rel {
			t.Errorf("%s: %q %v", in, got, good)
		}
	}
	for _, bad := range []string{"workspace/0/../x", "workspace/2/a", "workspace/x/a", "workspace/0//etc", "workspace/0/a/../../b", "workspace/0/"} {
		if _, _, good := workspaceEntry(bad, 2); good {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestMapHome(t *testing.T) {
	for in, want := range map[string]string{
		"/Users/a/lab/x": "/home/b/lab/x",
		"/Users/a":       "/home/b",
		"/Users/ab/lab":  "/Users/ab/lab",
		"/opt/tool":      "/opt/tool",
		"relative/path":  "relative/path",
	} {
		if got := mapHome(in, "/Users/a", "/home/b"); got != want {
			t.Errorf("%s → %s, want %s", in, got, want)
		}
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestWorkspaceAllowed(t *testing.T) {
	home := "/home/a"
	data := "/home/a/Library/Gotong Server"
	for p, ok := range map[string]bool{
		"/home/a/gotong-lab":           true,
		"/home/a/code/proj":            true,
		"/home/a":                      false,
		"/etc":                         false,
		"/home/b/lab":                  false,
		"/home/a/.ssh":                 false,
		"/home/a/.config/autostart":    false,
		"/home/a/Library/LaunchAgents": false,
		"/home/a/AppData/Roaming":      false,
		"/home/a/.gotong/lib":          false,
	} {
		if err := workspaceAllowed(p, home, data); (err == nil) != ok {
			t.Errorf("%s: allowed=%v, want %v (%v)", p, err == nil, ok, err)
		}
	}
	// On Linux the data folder is the service's home; a workspace inside it is fine.
	if err := workspaceAllowed("/var/lib/gotong/lab", "/var/lib/gotong", "/var/lib/gotong"); err != nil {
		t.Error(err)
	}
	if workspaceAllowed("/var/lib/gotong/backups/x", "/var/lib/gotong", "/var/lib/gotong") == nil {
		t.Error("backups folder allowed")
	}
}

func TestInFolder(t *testing.T) {
	base := filepath.Join(t.TempDir(), "workspace", "0")
	for p, want := range map[string]bool{
		base:                                    true,
		filepath.Join(base, "a", "b.txt"):       true,
		filepath.Join(base, "a..b"):             true,
		filepath.Join(base, ".."):               false,
		filepath.Join(base, "..", "1", "x"):     false,
		filepath.Join(filepath.Dir(base), "0x"): false,
	} {
		if got := inFolder(base, p); got != want {
			t.Errorf("inFolder(%s) = %v, want %v", p, got, want)
		}
	}
}

// A file in a backup can't be written through a link that points out of
// the workspace folder (os.Root refuses it), and can't replace a file.
func TestWriteWorkspaceEntryStaysInside(t *testing.T) {
	tmp := t.TempDir()
	base := filepath.Join(tmp, "workspace", "0")
	outside := filepath.Join(tmp, "outside")
	os.MkdirAll(base, 0o755)
	os.MkdirAll(outside, 0o755)
	if err := os.Symlink(outside, filepath.Join(base, "link")); err != nil {
		t.Skip("no links here:", err)
	}
	file := func(name, body string) (*tar.Header, *strings.Reader) {
		return &tar.Header{Name: "workspace/0/" + name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(body))}, strings.NewReader(body)
	}
	h, r := file("link/x.txt", "bad")
	if err := writeWorkspaceEntry(base, filepath.Join("link", "x.txt"), h, r); err == nil {
		t.Error("wrote through a link out of the folder")
	}
	if _, err := os.Stat(filepath.Join(outside, "x.txt")); err == nil {
		t.Error("a file appeared outside the workspace folder")
	}
	h, r = file("a/b.txt", "ok")
	if err := writeWorkspaceEntry(base, filepath.Join("a", "b.txt"), h, r); err != nil {
		t.Fatalf("a normal file: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(base, "a", "b.txt")); string(b) != "ok" {
		t.Errorf("content %q", b)
	}
	h, r = file("a/b.txt", "again")
	if err := writeWorkspaceEntry(base, filepath.Join("a", "b.txt"), h, r); err == nil {
		t.Error("a second entry replaced a file")
	}
	h = &tar.Header{Name: "workspace/0/l", Typeflag: tar.TypeSymlink, Linkname: "/etc"}
	if err := writeWorkspaceEntry(base, "l", h, strings.NewReader("")); err == nil {
		t.Error("a link entry was accepted")
	}
}

func TestKnownBackupFile(t *testing.T) {
	for _, n := range []string{"gotong.db", "settings.json", "mcp.json", "web-usage.json"} {
		if got, ok := knownBackupFile(n); !ok || got != n {
			t.Errorf("%s: %q %v", n, got, ok)
		}
	}
	for _, n := range []string{"", "../gotong.db", "/etc/passwd", "secrets.json", "workspace/0/x"} {
		if _, ok := knownBackupFile(n); ok {
			t.Errorf("%q was accepted", n)
		}
	}
}
