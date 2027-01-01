package main

// export / restore: move a Gotong Server to another machine.
//
// A backup file is a .tar.gz with manifest.json first, then the files it
// lists. It holds what makes up your Gotong: the database (chats, agents,
// skills, knowledge, routines, notes, usage), the MCP server list and the
// settings, plus the agents' workspaces: the folders your MCP servers work
// in (e.g. ~/gotong-lab), so the agents can carry on with their files.
// Keys (secrets.json, which also holds MCP servers' tokens since #135) and
// paired devices (devices.json) are left out on purpose: keys are set again
// on the new server's setup page (MCP tokens in Tools), and devices pair
// again with the new address. Sign-in accounts (users.json: password hashes,
// 2FA secrets) are left out too: set up sign-in again on the new server.

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agentfiles"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/store/sqlitestore"
)

const (
	backupFormat     = "gotong-backup"
	backupFormatV    = 1
	maxBackupFileLen = 4 << 30 // 4 GiB per file
)

// backupFiles are the data-folder files a backup may carry, besides the
// database. Missing ones are skipped.
var backupFiles = []string{"mcp.json", "settings.json", "web-usage.json"}

type backupManifest struct {
	Format        string               `json:"format"`
	FormatVersion int                  `json:"formatVersion"`
	ServerVersion string               `json:"serverVersion"`
	Schema        int                  `json:"schema"` // database migration level
	CreatedAt     time.Time            `json:"createdAt"`
	OS            string               `json:"os"` // e.g. darwin/arm64
	Home          string               `json:"home,omitempty"`
	Files         []backupManifestFile `json:"files"`
	Workspaces    []backupWorkspace    `json:"workspaces,omitempty"`
}

type backupManifestFile struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// backupWorkspace is a folder stored under workspace/<Index>/ in the file.
type backupWorkspace struct {
	Index   int    `json:"index"`
	Path    string `json:"path"` // where it was on the old machine
	Files   int    `json:"files"`
	Size    int64  `json:"size"`
	Skipped int    `json:"skipped,omitempty"` // links and special files, not stored

	entries []wsEntry
}

type wsEntry struct {
	rel  string // slash-separated, relative to the workspace
	dir  bool
	size int64
	mode fs.FileMode
}

// multiFlag is a flag that can be given more than once.
type multiFlag []string

func (m *multiFlag) String() string { return strings.Join(*m, ",") }

func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

func exportCmd(dataDir string, args []string) {
	fs := flag.NewFlagSet("export", flag.ExitOnError)
	out := fs.String("o", "", "backup file to write (default: gotong-backup-<date>.tar.gz in this folder)")
	noWS := fs.Bool("no-workspaces", false, "leave out the folders the MCP servers work in")
	var include multiFlag
	fs.Var(&include, "include", "also back up this folder (can be repeated)")
	fs.Parse(args)
	if *out == "" {
		*out = "gotong-backup-" + time.Now().Format("20060102-150405") + ".tar.gz"
	}
	home, _ := os.UserHomeDir()
	var folders []string
	if !*noWS {
		folders = workspaceFolders(dataDir, home)
	}
	for _, f := range include {
		abs, err := filepath.Abs(f)
		if err != nil {
			fatal(err)
		}
		if st, err := os.Stat(abs); err != nil || !st.IsDir() {
			fatal(fmt.Errorf("-include %s: not a folder", f))
		}
		if err := workspaceAllowed(abs, home, dataDir); err != nil {
			fatal(fmt.Errorf("-include: %v", err))
		}
		folders = append(folders, abs)
	}
	m, err := exportBackup(dataDir, *out, collapseFolders(folders))
	if err != nil {
		fatal(err)
	}
	fmt.Printf("Backup written: %s\n", *out)
	for _, f := range m.Files {
		fmt.Printf("  %-16s %s\n", f.Name, humanSize(f.Size))
	}
	for _, w := range m.Workspaces {
		fmt.Printf("  workspace        %s (%d files, %s)\n", w.Path, w.Files, humanSize(w.Size))
		if w.Skipped > 0 {
			fmt.Printf("                   %d links or special files left out\n", w.Skipped)
		}
	}
	fmt.Println("Not included: the keys (OpenRouter, Tavily) and paired devices. Set the keys")
	fmt.Println("again on the new server ('gotong-server setup') and pair your devices again.")
	fmt.Println("Keep this file private: it has your chats, and tokens you put in MCP server settings.")
}

// workspaceFolders finds the folders the MCP servers work in (see
// agentfiles.WorkspaceFolders; the Agent files tab uses the same list).
func workspaceFolders(dataDir, home string) []string {
	return agentfiles.WorkspaceFolders(dataDir, home)
}

// workspaceAllowed reports whether p may be backed up and restored as a
// workspace (see agentfiles.WorkspaceAllowed).
func workspaceAllowed(p, home, dataDir string) error {
	return agentfiles.WorkspaceAllowed(p, home, dataDir)
}

// collapseFolders removes duplicates and folders inside other ones in the
// list, and returns the rest sorted.
func collapseFolders(dirs []string) []string { return agentfiles.CollapseFolders(dirs) }

// inside reports whether p is inside dir (not dir itself).
func inside(p, dir string) bool { return agentfiles.Inside(p, dir) }

// exportBackup writes the backup file. The server may keep running: the
// database copy is consistent (VACUUM INTO).
func exportBackup(dataDir, out string, workspaces []string) (backupManifest, error) {
	m := backupManifest{Format: backupFormat, FormatVersion: backupFormatV, ServerVersion: Version,
		CreatedAt: time.Now().UTC(), OS: runtime.GOOS + "/" + runtime.GOARCH}
	m.Home, _ = os.UserHomeDir()
	if _, err := os.Stat(config.DBPath(dataDir)); err != nil {
		return m, fmt.Errorf("no database in %s yet: nothing to back up", dataDir)
	}
	tmp, err := os.MkdirTemp("", "gotong-export-")
	if err != nil {
		return m, err
	}
	defer os.RemoveAll(tmp)
	db := filepath.Join(tmp, "gotong.db")
	if err := sqlitestore.CopyFile(config.DBPath(dataDir), db); err != nil {
		return m, fmt.Errorf("copy database: %w", err)
	}
	if m.Schema, err = sqlitestore.SchemaVersion(db); err != nil {
		return m, err
	}
	paths := map[string]string{"gotong.db": db}
	names := []string{"gotong.db"}
	for _, n := range backupFiles {
		p := filepath.Join(dataDir, n)
		if _, err := os.Stat(p); err == nil {
			paths[n] = p
			names = append(names, n)
		}
	}
	for _, n := range names {
		sum, size, err := fileSHA256(paths[n])
		if err != nil {
			return m, err
		}
		m.Files = append(m.Files, backupManifestFile{Name: n, Size: size, SHA256: sum})
	}
	for i, dir := range workspaces {
		w, err := scanWorkspace(i, dir)
		if err != nil {
			return m, fmt.Errorf("workspace %s: %w", dir, err)
		}
		m.Workspaces = append(m.Workspaces, w)
	}

	f, err := os.OpenFile(out+".tmp", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return m, err
	}
	defer os.Remove(out + ".tmp")
	if err := writeBackup(f, m, paths); err != nil {
		f.Close()
		return m, err
	}
	if err := f.Close(); err != nil {
		return m, err
	}
	return m, os.Rename(out+".tmp", out)
}

// scanWorkspace lists a folder's files and subfolders. Links and special
// files are counted as skipped.
func scanWorkspace(index int, dir string) (backupWorkspace, error) {
	w := backupWorkspace{Index: index, Path: dir}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == dir {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			w.entries = append(w.entries, wsEntry{rel: filepath.ToSlash(rel), dir: true, mode: info.Mode().Perm()})
		case info.Mode().IsRegular():
			w.entries = append(w.entries, wsEntry{rel: filepath.ToSlash(rel), size: info.Size(), mode: info.Mode().Perm()})
			w.Files++
			w.Size += info.Size()
		default:
			w.Skipped++
		}
		return nil
	})
	return w, err
}

func writeBackup(f io.Writer, m backupManifest, paths map[string]string) error {
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	mj, _ := json.MarshalIndent(m, "", "  ")
	if err := writeTarFile(tw, "manifest.json", bytes.NewReader(mj), int64(len(mj)), 0o600); err != nil {
		return err
	}
	for _, mf := range m.Files {
		src, err := os.Open(paths[mf.Name])
		if err != nil {
			return err
		}
		err = writeTarFile(tw, mf.Name, src, mf.Size, 0o600)
		src.Close()
		if err != nil {
			return err
		}
	}
	for _, w := range m.Workspaces {
		prefix := "workspace/" + strconv.Itoa(w.Index) + "/"
		for _, e := range w.entries {
			if e.dir {
				if err := tw.WriteHeader(&tar.Header{Name: prefix + e.rel + "/", Typeflag: tar.TypeDir, Mode: int64(e.mode), ModTime: time.Now()}); err != nil {
					return err
				}
				continue
			}
			src, err := os.Open(filepath.Join(w.Path, filepath.FromSlash(e.rel)))
			if err != nil {
				return err
			}
			err = writeTarFile(tw, prefix+e.rel, src, e.size, e.mode)
			src.Close()
			if err != nil {
				return fmt.Errorf("%s: %w (did it change during the export? try again)", e.rel, err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

func writeTarFile(tw *tar.Writer, name string, r io.Reader, size int64, mode fs.FileMode) error {
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: int64(mode), Size: size, ModTime: time.Now()}); err != nil {
		return err
	}
	_, err := io.CopyN(tw, r, size)
	return err
}

func fileSHA256(p string) (string, int64, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), n, err
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d bytes", n)
}
