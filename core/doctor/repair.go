package doctor

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/config"
)

func lookPath(name string) (string, error) {
	if filepath.IsAbs(name) {
		st, err := os.Stat(name)
		if err != nil {
			return "", err
		}
		if st.IsDir() || st.Mode()&0o111 == 0 {
			return "", errors.New("not a program")
		}
		return name, nil
	}
	return exec.LookPath(name)
}

// parses reports whether b is a usable copy of the file name.
func parses(dir, name string, b []byte) bool {
	if !json.Valid(b) {
		return false
	}
	switch name {
	case "settings.json":
		var s config.Settings
		return json.Unmarshal(b, &s) == nil
	case "mcp.json":
		var m mcpFile
		return json.Unmarshal(b, &m) == nil
	case "agents.json":
		var a config.AgentsFile
		return json.Unmarshal(b, &a) == nil
	}
	return true
}

// restoreFix names the repair for a broken file: put back the last copy
// that worked, or, without one, move the broken file aside.
func restoreFix(e Env, name string) *Fix {
	if b, err := os.ReadFile(filepath.Join(e.Dir, LastGoodDir, name)); err == nil && parses(e.Dir, name, b) {
		st, _ := os.Stat(filepath.Join(e.Dir, LastGoodDir, name))
		when := ""
		if st != nil {
			when = " from " + st.ModTime().Format("2006-01-02 15:04")
		}
		return &Fix{ID: "restore:" + name, Label: "Put back the last " + name + " that worked",
			Change: fmt.Sprintf("%s → the copy saved at the last good start%s. The broken file is backed up first (doctor-backups/).", name, when)}
	}
	what := "defaults (no settings changed in the app)"
	switch name {
	case "mcp.json":
		what = "no MCP servers"
	case "agents.json":
		what = "its agents from the database (a new server: only @assistant)"
	}
	return &Fix{ID: "aside:" + name, Label: "Move the broken " + name + " aside",
		Change: fmt.Sprintf("%s is removed (backed up first in doctor-backups/); the server starts with %s. No good copy was saved before.", name, what)}
}

// BackupDir holds one folder per change doctor made: copies of the files
// before the change, and change.json saying what was done.
const BackupDir = "doctor-backups"

// Change is the note kept with each backup.
type Change struct {
	Fix     string   `json:"fix"`
	Time    string   `json:"time"`
	Files   []string `json:"files"`             // backed-up files (names in the data folder)
	Missing []string `json:"missing,omitempty"` // files that didn't exist before the change
	Perm    string   `json:"perm,omitempty"`    // the data folder's permissions before (octal)
	// Pending: not yet seen working. The next good server start confirms
	// it; a failed start puts the backup back (RevertPending).
	Pending bool   `json:"pending"`
	Undone  string `json:"undone,omitempty"` // time it was put back
}

// backup copies files (names in the data folder) into a new backup folder
// before a change, and returns that folder.
func backup(e Env, fix string, files []string, perm os.FileMode) (string, error) {
	stamp := e.now().Format("20060102-150405.000")
	bdir := filepath.Join(e.Dir, BackupDir, stamp)
	if err := os.MkdirAll(bdir, 0o700); err != nil {
		return "", err
	}
	c := Change{Fix: fix, Time: e.now().Format("2006-01-02 15:04:05"), Pending: true}
	if perm != 0 {
		c.Perm = fmt.Sprintf("%o", perm)
	}
	for _, name := range files {
		b, err := os.ReadFile(filepath.Join(e.Dir, name))
		if errors.Is(err, os.ErrNotExist) {
			c.Missing = append(c.Missing, name)
			continue
		}
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(bdir, name), b, 0o600); err != nil {
			return "", err
		}
		c.Files = append(c.Files, name)
	}
	return bdir, writeChange(bdir, c)
}

func writeChange(bdir string, c Change) error {
	b, _ := json.MarshalIndent(c, "", "  ")
	return os.WriteFile(filepath.Join(bdir, "change.json"), b, 0o600)
}

func readChange(bdir string) (Change, error) {
	var c Change
	b, err := os.ReadFile(filepath.Join(bdir, "change.json"))
	if err != nil {
		return c, err
	}
	return c, json.Unmarshal(b, &c)
}

// Changes lists the backup folders, newest first.
func Changes(dir string) ([]string, error) {
	ents, err := os.ReadDir(filepath.Join(dir, BackupDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for i := len(ents) - 1; i >= 0; i-- {
		if ents[i].IsDir() {
			out = append(out, filepath.Join(dir, BackupDir, ents[i].Name()))
		}
	}
	return out, nil
}

// Apply makes one repair. It first backs up every file it changes (see
// Undo). Callers ask the owner first.
func Apply(e Env, fixID string) (string, error) {
	kind, name, _ := strings.Cut(fixID, ":")
	switch kind {
	case "data-perms":
		st, err := os.Stat(e.Dir)
		if err != nil {
			return "", err
		}
		if _, err := backup(e, fixID, nil, st.Mode().Perm()); err != nil {
			return "", fmt.Errorf("backup first: %w", err)
		}
		if err := os.Chmod(e.Dir, 0o700); err != nil {
			return "", err
		}
		return "The data folder is private now (700). Undo: gotong-server doctor -undo", nil
	case "mcp-off":
		return mcpOff(e, fixID, name)
	case "db-restore":
		return dbRestore(e, fixID, name)
	case "restore", "aside":
		if !isLastGoodFile(name) && !(kind == "aside" && name == "devices.json") {
			return "", fmt.Errorf("doctor doesn't repair %q", name)
		}
		path := filepath.Join(e.Dir, name)
		var good []byte
		if kind == "restore" {
			b, err := os.ReadFile(filepath.Join(e.Dir, LastGoodDir, name))
			if err != nil || !parses(e.Dir, name, b) {
				return "", fmt.Errorf("there is no good copy of %s to put back", name)
			}
			good = b
		}
		bdir, err := backup(e, fixID, []string{name}, 0)
		if err != nil {
			return "", fmt.Errorf("backup first: %w", err)
		}
		if good != nil {
			if err := writeAtomic(path, good); err != nil {
				return "", err
			}
		} else if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		msg := name + " was put back from the last good copy."
		if kind == "aside" {
			msg = name + " was moved aside."
		}
		return msg + " The file before is saved in " + bdir + ". Restart the server to use it; if it fails to start, the old file is put back by itself. Undo: gotong-server doctor -undo", nil
	}
	return "", fmt.Errorf("doctor has no repair %q", fixID)
}

func writeAtomic(path string, b []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Undo puts back the files from the newest change that wasn't undone
// yet. That change can itself be an undo or an automatic revert: the files
// as they are now are backed up first, so -undo again undoes the undo.
func Undo(e Env) (string, error) {
	bdirs, err := Changes(e.Dir)
	if err != nil {
		return "", err
	}
	for _, bdir := range bdirs {
		c, err := readChange(bdir)
		if err != nil || c.Undone != "" {
			continue
		}
		return undoOne(e, bdir, c, "undo:"+filepath.Base(bdir))
	}
	return "", errors.New("no change by doctor to undo")
}

func undoOne(e Env, bdir string, c Change, note string) (string, error) {
	var perm os.FileMode
	if c.Perm != "" {
		if st, err := os.Stat(e.Dir); err == nil {
			perm = st.Mode().Perm()
		}
	}
	if _, err := backup(e, note, append(append([]string{}, c.Files...), c.Missing...), perm); err != nil {
		return "", fmt.Errorf("backup first: %w", err)
	}
	for _, name := range c.Files {
		b, err := os.ReadFile(filepath.Join(bdir, name))
		if err != nil {
			return "", err
		}
		if err := writeAtomic(filepath.Join(e.Dir, name), b); err != nil {
			return "", err
		}
	}
	for _, name := range c.Missing {
		if err := os.Remove(filepath.Join(e.Dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	if c.Perm != "" {
		var p uint32
		fmt.Sscanf(c.Perm, "%o", &p)
		if err := os.Chmod(e.Dir, os.FileMode(p)); err != nil {
			return "", err
		}
	}
	c.Undone, c.Pending = e.now().Format("2006-01-02 15:04:05"), false
	if err := writeChange(bdir, c); err != nil {
		return "", err
	}
	// The undo itself is a confirmed change, not pending.
	if latest, _ := Changes(e.Dir); len(latest) > 0 {
		if uc, err := readChange(latest[0]); err == nil && uc.Fix == note {
			uc.Pending = false
			_ = writeChange(latest[0], uc)
		}
	}
	return fmt.Sprintf("Put back the files from before %q (%s).", c.Fix, c.Time), nil
}

// ConfirmPending marks every pending change as working; the server calls
// it after a good start.
func ConfirmPending(dir string) {
	bdirs, _ := Changes(dir)
	for _, bdir := range bdirs {
		if c, err := readChange(bdir); err == nil && c.Pending {
			c.Pending = false
			_ = writeChange(bdir, c)
		}
	}
}

// RevertPending puts back the newest pending change, if there is one: the
// server calls it when it fails to start, then tries again. It returns
// what it did ("" when there was nothing to put back).
func RevertPending(e Env) (string, error) {
	bdirs, err := Changes(e.Dir)
	if err != nil {
		return "", err
	}
	for _, bdir := range bdirs {
		c, err := readChange(bdir)
		if err != nil || !c.Pending || c.Undone != "" {
			continue
		}
		return undoOne(e, bdir, c, "revert:"+filepath.Base(bdir))
	}
	return "", nil
}

func isLastGoodFile(name string) bool {
	for _, n := range lastGoodFiles {
		if n == name {
			return true
		}
	}
	return false
}

// SaveLastGood copies settings.json and mcp.json to <dir>/last-good after a
// successful start, when they parse and changed since the last copy.
func SaveLastGood(dir string) error {
	lg := filepath.Join(dir, LastGoodDir)
	for _, name := range lastGoodFiles {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !parses(dir, name, b) {
			continue
		}
		dst := filepath.Join(lg, name)
		if old, err := os.ReadFile(dst); err == nil && bytes.Equal(old, b) {
			continue
		}
		if err := os.MkdirAll(lg, 0o700); err != nil {
			return err
		}
		tmp := dst + ".tmp"
		if err := os.WriteFile(tmp, b, 0o600); err != nil {
			return err
		}
		if err := os.Rename(tmp, dst); err != nil {
			return err
		}
	}
	return nil
}

// UndoFixID is the repair name for putting back the newest change
// (gotong-server doctor -undo).
const UndoFixID = "undo"

// UndoFix describes what Undo would put back, or nil when there is no
// change to undo.
func UndoFix(dir string) *Fix {
	bdirs, err := Changes(dir)
	if err != nil {
		return nil
	}
	for _, bdir := range bdirs {
		c, err := readChange(bdir)
		if err != nil || c.Undone != "" {
			continue
		}
		what := strings.Join(append(append([]string{}, c.Files...), c.Missing...), ", ")
		if c.Perm != "" {
			if what != "" {
				what += " and "
			}
			what += "the data folder permissions (" + c.Perm + ")"
		}
		return &Fix{ID: UndoFixID, Label: "Undo the last repair",
			Change: fmt.Sprintf("Put back %s as they were before %q (%s). The files as they are now are backed up first.", what, c.Fix, c.Time)}
	}
	return nil
}

// MCPOffFix turns one MCP server off in mcp.json: for a server whose
// program is missing or that fails to start.
func MCPOffFix(name string) *Fix {
	return &Fix{ID: "mcp-off:" + name, Label: "Turn MCP server " + name + " off",
		Change: "mcp.json: " + name + " gets \"disabled\": true, so the server stops trying to start it; its tools are gone until you turn it on again in Tools. mcp.json is backed up first."}
}

func mcpOff(e Env, fixID, name string) (string, error) {
	path := filepath.Join(e.Dir, "mcp.json")
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read mcp.json: %w", err)
	}
	// A generic map keeps every field doctor doesn't know about.
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return "", fmt.Errorf("mcp.json is broken; repair it first: %w", err)
	}
	servers, _ := m["mcpServers"].(map[string]any)
	srv, ok := servers[name].(map[string]any)
	if !ok {
		return "", fmt.Errorf("mcp.json has no MCP server %q", name)
	}
	if off, _ := srv["disabled"].(bool); off {
		return "MCP server " + name + " is already off.", nil
	}
	srv["disabled"] = true
	out, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return "", err
	}
	bdir, err := backup(e, fixID, []string{"mcp.json"}, 0)
	if err != nil {
		return "", fmt.Errorf("backup first: %w", err)
	}
	if err := writeAtomic(path, append(out, '\n')); err != nil {
		return "", err
	}
	return "MCP server " + name + " is off (mcp.json before is saved in " + bdir + "). Turn it on again in Tools when its program works. Undo: gotong-server doctor -undo", nil
}

// dbFiles are the database and SQLite's side files.
var dbFiles = []string{"gotong.db", "gotong.db-wal", "gotong.db-shm"}

// newestGoodBackup is the newest backups/gotong-*.db that passes the quick
// check ("" when none).
func newestGoodBackup(e Env) (string, time.Time) {
	if e.DBCheck == nil {
		return "", time.Time{}
	}
	files, _ := filepath.Glob(filepath.Join(e.backupDir(), "gotong-*.db"))
	type cand struct {
		path string
		at   time.Time
	}
	var cs []cand
	for _, p := range files {
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			cs = append(cs, cand{p, st.ModTime()})
		}
	}
	sort.Slice(cs, func(i, j int) bool { return cs[i].at.After(cs[j].at) })
	for _, c := range cs {
		if e.DBCheck(c.path) == nil {
			return c.path, c.at
		}
	}
	return "", time.Time{}
}

// dbRestoreFix is offered only from the command line with the server
// stopped: a running server keeps the database open.
func dbRestoreFix(e Env) *Fix {
	if !serverStopped(e) {
		return nil
	}
	p, at := newestGoodBackup(e)
	if p == "" {
		return nil
	}
	return &Fix{ID: "db-restore:" + filepath.Base(p), Label: "Put back the newest good backup of the database",
		Change: fmt.Sprintf("gotong.db → %s (from %s). Messages and changes since then are lost. The broken database is backed up first (doctor-backups/).", filepath.Base(p), at.Format("2006-01-02 15:04"))}
}

func dbRestore(e Env, fixID, name string) (string, error) {
	if !serverStopped(e) {
		return "", errors.New("stop the server first: it keeps the database open (macOS: launchctl stop, Linux: systemctl --user stop gotong-server)")
	}
	if name != filepath.Base(name) || !strings.HasPrefix(name, "gotong-") || !strings.HasSuffix(name, ".db") {
		return "", fmt.Errorf("%q is not a backup name", name)
	}
	src := filepath.Join(e.backupDir(), name)
	if e.DBCheck == nil {
		return "", errors.New("doctor can't check the backup here")
	}
	if err := e.DBCheck(src); err != nil {
		return "", fmt.Errorf("the backup %s doesn't pass the quick check either: %v", name, err)
	}
	bdir, err := backup(e, fixID, dbFiles, 0)
	if err != nil {
		return "", fmt.Errorf("backup first: %w", err)
	}
	if err := copyFile(src, filepath.Join(e.Dir, "gotong.db")); err != nil {
		return "", err
	}
	for _, side := range dbFiles[1:] {
		if err := os.Remove(filepath.Join(e.Dir, side)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	return "The database is " + name + " now (the broken one is saved in " + bdir + "). Start the server. Undo: gotong-server doctor -undo", nil
}

// copyFile copies through a temporary file, so a half copy never takes
// the database's place.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".doctor-tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}
