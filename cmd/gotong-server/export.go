package main

// export / restore: move a Gotong Server to another machine.
//
// A backup file is a .tar.gz with manifest.json first, then the files it
// lists. It holds what makes up your Gotong: the database (chats, agents,
// skills, knowledge, routines, notes, usage), the MCP server list and the
// settings, plus the agents' workspaces: the folders your MCP servers work
// in (e.g. ~/gotong-lab), so the agents can carry on with their files.
// Keys (secrets.json) and paired devices (devices.json) are left out on
// purpose: keys are set again on the new server's setup page, and devices
// pair again with the new address.

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/app"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/mcphost"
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

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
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

// workspaceFolders finds the folders the MCP servers work in: absolute
// paths in their command, arguments and environment (a file counts as its
// folder). Only folders inside home are taken, never home itself or
// Gotong's own folders.
func workspaceFolders(dataDir, home string) []string {
	if home == "" {
		return nil
	}
	cfg, err := mcphost.LoadConfig(filepath.Join(dataDir, "mcp.json"))
	if err != nil {
		return nil
	}
	var out []string
	add := func(p string) {
		if !filepath.IsAbs(p) {
			return
		}
		p = filepath.Clean(p)
		st, err := os.Stat(p)
		if err != nil {
			return
		}
		if !st.IsDir() {
			p = filepath.Dir(p)
		}
		if workspaceAllowed(p, home, dataDir) == nil {
			out = append(out, p)
		}
	}
	for _, sc := range cfg.MCPServers {
		add(sc.Command)
		for _, a := range sc.Args {
			add(a)
		}
		for _, v := range sc.Env {
			add(v)
		}
	}
	return out
}

// workspaceAllowed reports whether p may be backed up and restored as a
// workspace: a folder inside home, but not home itself, not Gotong's own
// folders, and not a hidden or system folder at the top of home (~/.ssh,
// ~/.config, ~/Library, …). Restoring files there could change how the
// computer or other programs behave, so a backup file may not put them
// there.
func workspaceAllowed(p, home, dataDir string) error {
	p = filepath.Clean(p)
	if home == "" || !inside(p, home) {
		return fmt.Errorf("%s is not inside the home folder (%s)", p, home)
	}
	// Not Gotong's own folders: the data folder itself (a workspace may
	// sit inside it, e.g. on Linux where it is the service's home), its
	// backups, or the installed program.
	if p == dataDir || inside(dataDir, p) ||
		p == filepath.Join(dataDir, "backups") || inside(p, filepath.Join(dataDir, "backups")) {
		return fmt.Errorf("%s is Gotong's own data folder", p)
	}
	rel, _ := filepath.Rel(home, p)
	top := strings.SplitN(filepath.ToSlash(rel), "/", 2)[0]
	if strings.HasPrefix(top, ".") || strings.EqualFold(top, "Library") || strings.EqualFold(top, "AppData") {
		return fmt.Errorf("%s is in a hidden or system folder (~/%s)", p, top)
	}
	return nil
}

// collapseFolders removes duplicates and folders inside other ones in the
// list, and returns the rest sorted.
func collapseFolders(dirs []string) []string {
	sort.Strings(dirs)
	var out []string
	for _, d := range dirs {
		d = filepath.Clean(d)
		keep := true
		for _, o := range out {
			if d == o || inside(d, o) {
				keep = false
				break
			}
		}
		if keep {
			out = append(out, d)
		}
	}
	return out
}

// inside reports whether p is inside dir (not dir itself).
func inside(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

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

func restoreCmd(dataDir string, args []string) {
	fs := flag.NewFlagSet("restore", flag.ExitOnError)
	force := fs.Bool("force", false, "replace the data and folders that already exist here (they are kept aside first)")
	fs.Parse(args)
	if fs.NArg() != 1 {
		fatal(errors.New("usage: gotong-server restore [-force] <backup file>"))
	}
	if addr := runningAdminAddr(dataDir); addr != "" {
		fatal(fmt.Errorf("the server is running (setup page on %s). Stop it first; with install.sh use: bash install.sh restore <file>", addr))
	}
	home, _ := os.UserHomeDir()
	res, err := restoreBackup(dataDir, home, fs.Arg(0), *force)
	if err != nil {
		fatal(err)
	}
	m := res.manifest
	fmt.Printf("Restored the backup from %s (Gotong %s, %s) into %s.\n",
		m.CreatedAt.Local().Format("2 Jan 2006 15:04"), m.ServerVersion, m.OS, dataDir)
	for _, w := range res.placed {
		fmt.Printf("  workspace %s → %s\n", w[0], w[1])
	}
	for _, s := range res.saved {
		fmt.Println("  kept aside:", s)
	}
	fmt.Println()
	fmt.Println("Before you use it:")
	for _, line := range restoreChecklist(dataDir, m) {
		fmt.Println("  -", line)
	}
}

// runningAdminAddr returns the setup page address if a server on this data
// folder is answering there.
func runningAdminAddr(dataDir string) string {
	b, err := os.ReadFile(filepath.Join(dataDir, adminAddrFile))
	if err != nil {
		return ""
	}
	addr := strings.TrimSpace(string(b))
	c, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		return ""
	}
	c.Close()
	return addr
}

type restoreResult struct {
	manifest backupManifest
	placed   [][2]string // workspace: old path, new path
	saved    []string    // what was moved aside (with force)
}

// restoreBackup checks the backup file and puts it in place: the data files
// into dataDir, the workspaces under home. Everything is checked and
// unpacked before anything here is changed.
func restoreBackup(dataDir, home, file string, force bool) (restoreResult, error) {
	var res restoreResult
	tmp, err := os.MkdirTemp(filepath.Dir(filepath.Clean(dataDir)), ".gotong-restore-")
	if err != nil {
		if tmp, err = os.MkdirTemp("", "gotong-restore-"); err != nil {
			return res, err
		}
	}
	defer os.RemoveAll(tmp)
	m, err := unpackBackup(file, tmp)
	res.manifest = m
	if err != nil {
		return res, err
	}
	if latest := sqlitestore.LatestSchema(); m.Schema > latest {
		return res, fmt.Errorf("the backup comes from a newer Gotong (database level %d, this server knows %d). Update this server first", m.Schema, latest)
	}

	// Where each workspace goes, and whether something is in the way.
	targets := make([]string, len(m.Workspaces))
	for i, w := range m.Workspaces {
		targets[i] = mapHome(w.Path, m.Home, home)
		if !filepath.IsAbs(targets[i]) {
			return res, fmt.Errorf("workspace %s: no place for it on this machine", w.Path)
		}
		if err := workspaceAllowed(targets[i], home, dataDir); err != nil {
			return res, fmt.Errorf("the backup wants to put a workspace where it may not go: %v", err)
		}
		if notEmpty(targets[i]) && !force {
			return res, fmt.Errorf("%s already exists here. Use -force to replace it (it is kept aside first)", targets[i])
		}
	}
	hasData := fileExists(config.DBPath(dataDir))
	if hasData && !force {
		return res, fmt.Errorf("this server already has data in %s. Use -force to replace it (it is kept aside first)", dataDir)
	}

	stamp := time.Now().Format("20060102-150405")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return res, err
	}
	if hasData {
		saved := filepath.Join(dataDir, "backups", "before-restore-"+stamp)
		if err := os.MkdirAll(saved, 0o700); err != nil {
			return res, err
		}
		if err := sqlitestore.CopyFile(config.DBPath(dataDir), filepath.Join(saved, "gotong.db")); err != nil {
			return res, fmt.Errorf("keep the current database: %w", err)
		}
		for _, n := range backupFiles {
			if b, err := os.ReadFile(filepath.Join(dataDir, n)); err == nil {
				os.WriteFile(filepath.Join(saved, n), b, 0o600)
			}
		}
		res.saved = append(res.saved, saved)
	}

	// Data files: the backup's replace the current ones; settings files the
	// backup doesn't have are removed, so nothing old mixes in.
	have := map[string]bool{}
	for _, f := range m.Files {
		have[f.Name] = true
	}
	for _, n := range append([]string{"gotong.db"}, backupFiles...) {
		dst := filepath.Join(dataDir, n)
		if !have[n] {
			os.Remove(dst)
			continue
		}
		if err := moveFile(filepath.Join(tmp, n), dst); err != nil {
			return res, err
		}
	}
	os.Remove(config.DBPath(dataDir) + "-wal")
	os.Remove(config.DBPath(dataDir) + "-shm")

	// Workspaces.
	for i, w := range m.Workspaces {
		dst := targets[i]
		if notEmpty(dst) {
			aside := dst + ".before-restore-" + stamp
			if err := os.Rename(dst, aside); err != nil {
				return res, fmt.Errorf("move %s aside: %w", dst, err)
			}
			res.saved = append(res.saved, aside)
		} else {
			os.Remove(dst) // an empty folder
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return res, err
		}
		if err := moveTree(filepath.Join(tmp, "workspace", strconv.Itoa(w.Index)), dst); err != nil {
			return res, fmt.Errorf("put %s in place: %w", dst, err)
		}
		res.placed = append(res.placed, [2]string{w.Path, dst})
	}

	// MCP servers: paths in the old home folder now point to this one, and
	// servers that ran gotong-server itself (e.g. gotools) run this one.
	self, _ := os.Executable()
	if err := rewriteMCPPaths(filepath.Join(dataDir, "mcp.json"), m.Home, home, self); err != nil {
		return res, fmt.Errorf("update MCP server paths: %w", err)
	}
	return res, nil
}

// mapHome moves p from the old home folder to the new one; other paths
// stay as they are.
func mapHome(p, oldHome, newHome string) string {
	if oldHome == "" || newHome == "" {
		return p
	}
	if p == oldHome {
		return newHome
	}
	if strings.HasPrefix(p, oldHome+"/") {
		return newHome + p[len(oldHome):]
	}
	return p
}

func rewriteMCPPaths(file, oldHome, newHome, self string) error {
	if !fileExists(file) {
		return nil
	}
	cfg, err := mcphost.LoadConfig(file)
	if err != nil {
		return err
	}
	for name, sc := range cfg.MCPServers {
		sc.Command = mapHome(sc.Command, oldHome, newHome)
		if self != "" && filepath.IsAbs(sc.Command) && filepath.Base(sc.Command) == "gotong-server" && !fileExists(sc.Command) {
			sc.Command = self
		}
		for i, a := range sc.Args {
			sc.Args[i] = mapHome(a, oldHome, newHome)
		}
		for k, v := range sc.Env {
			sc.Env[k] = mapHome(v, oldHome, newHome)
		}
		cfg.MCPServers[name] = sc
	}
	return mcphost.SaveConfig(file, cfg)
}

// unpackBackup reads the backup into dir: only what the manifest lists,
// with the data files checked against their SHA-256 and every file
// against its size.
func unpackBackup(file, dir string) (backupManifest, error) {
	var m backupManifest
	f, err := os.Open(file)
	if err != nil {
		return m, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return m, fmt.Errorf("%s is not a Gotong backup file: %w", file, err)
	}
	tr := tar.NewReader(gz)
	hdr, err := tr.Next()
	if err != nil || hdr.Name != "manifest.json" || hdr.Size > 16<<20 {
		return m, fmt.Errorf("%s is not a Gotong backup file (no manifest)", file)
	}
	if err := json.NewDecoder(io.LimitReader(tr, hdr.Size)).Decode(&m); err != nil || m.Format != backupFormat {
		return m, fmt.Errorf("%s is not a Gotong backup file (bad manifest)", file)
	}
	if m.FormatVersion > backupFormatV {
		return m, errors.New("the backup was made by a newer Gotong; update this server first")
	}
	allowed := map[string]bool{"gotong.db": true}
	for _, n := range backupFiles {
		allowed[n] = true
	}
	want := map[string]backupManifestFile{}
	for _, mf := range m.Files {
		if !allowed[mf.Name] {
			return m, fmt.Errorf("the backup lists an unexpected file %q", mf.Name)
		}
		want[mf.Name] = mf
	}
	if _, ok := want["gotong.db"]; !ok {
		return m, errors.New("the backup has no database")
	}
	wsFiles := map[int]int{}
	for i, w := range m.Workspaces {
		if w.Index != i || !filepath.IsAbs(w.Path) {
			return m, errors.New("the backup has a bad workspace list")
		}
		if err := os.MkdirAll(filepath.Join(dir, "workspace", strconv.Itoa(i)), 0o755); err != nil {
			return m, err
		}
	}

	got := map[string]bool{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return m, fmt.Errorf("read backup: %w", err)
		}
		if strings.HasPrefix(hdr.Name, "workspace/") {
			idx, rel, ok := workspaceEntry(hdr.Name, len(m.Workspaces))
			if !ok {
				return m, fmt.Errorf("the backup has an unexpected entry %q", hdr.Name)
			}
			dst := filepath.Join(dir, "workspace", strconv.Itoa(idx), filepath.FromSlash(rel))
			mode := fs.FileMode(hdr.Mode).Perm() | 0o600
			switch hdr.Typeflag {
			case tar.TypeDir:
				if err := os.MkdirAll(dst, mode|0o700); err != nil {
					return m, err
				}
			case tar.TypeReg:
				if hdr.Size < 0 || hdr.Size > maxBackupFileLen {
					return m, fmt.Errorf("the backup has an unexpected entry %q", hdr.Name)
				}
				if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
					return m, err
				}
				out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, mode)
				if err != nil {
					return m, err
				}
				_, err = io.CopyN(out, tr, hdr.Size)
				out.Close()
				if err != nil {
					return m, fmt.Errorf("read %s: %w", hdr.Name, err)
				}
				wsFiles[idx]++
			default:
				return m, fmt.Errorf("the backup has an unexpected entry %q", hdr.Name)
			}
			continue
		}
		mf, ok := want[hdr.Name]
		if !ok || got[hdr.Name] || hdr.Typeflag != tar.TypeReg || hdr.Size != mf.Size || hdr.Size > maxBackupFileLen {
			return m, fmt.Errorf("the backup has an unexpected entry %q", hdr.Name)
		}
		out, err := os.OpenFile(filepath.Join(dir, hdr.Name), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
		if err != nil {
			return m, err
		}
		h := sha256.New()
		_, err = io.CopyN(io.MultiWriter(out, h), tr, hdr.Size)
		out.Close()
		if err != nil {
			return m, fmt.Errorf("read %s: %w", hdr.Name, err)
		}
		if hex.EncodeToString(h.Sum(nil)) != mf.SHA256 {
			return m, fmt.Errorf("%s in the backup is damaged (checksum does not match)", hdr.Name)
		}
		got[hdr.Name] = true
	}
	for n := range want {
		if !got[n] {
			return m, fmt.Errorf("the backup is missing %s", n)
		}
	}
	for i, w := range m.Workspaces {
		if wsFiles[i] != w.Files {
			return m, fmt.Errorf("the backup is missing files of %s (%d of %d)", w.Path, wsFiles[i], w.Files)
		}
	}
	if v, err := sqlitestore.SchemaVersion(filepath.Join(dir, "gotong.db")); err != nil || v != m.Schema {
		return m, errors.New("the database in the backup does not match its manifest")
	}
	return m, nil
}

// workspaceEntry splits "workspace/<i>/<rel>" and checks that rel stays
// inside the workspace.
func workspaceEntry(name string, n int) (int, string, bool) {
	rest := strings.TrimPrefix(name, "workspace/")
	i := strings.IndexByte(rest, '/')
	if i <= 0 {
		return 0, "", false
	}
	idx, err := strconv.Atoi(rest[:i])
	if err != nil || idx < 0 || idx >= n {
		return 0, "", false
	}
	rel := strings.TrimSuffix(rest[i+1:], "/")
	if rel == "" || strings.HasPrefix(rel, "/") || strings.Contains(rel, "\\") {
		return 0, "", false
	}
	clean := path.Clean(rel)
	if clean != rel || clean == ".." || strings.HasPrefix(clean, "../") {
		return 0, "", false
	}
	return idx, rel, true
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// notEmpty reports whether p exists and is not an empty folder.
func notEmpty(p string) bool {
	st, err := os.Stat(p)
	if err != nil {
		return false
	}
	if !st.IsDir() {
		return true
	}
	es, err := os.ReadDir(p)
	return err != nil || len(es) > 0
}

// moveFile puts src at dst (rename, or copy across file systems).
func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return os.Chmod(dst, 0o600)
	}
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	tmp := dst + ".restore"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

// moveTree puts the folder src at dst (rename, or copy across file systems).
func moveTree(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm()|0o700)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, info.Mode().Perm())
	})
}

// restoreChecklist lists what still needs doing on this machine.
func restoreChecklist(dataDir string, m backupManifest) []string {
	var out []string
	if k, _ := config.LoadAPIKey(dataDir, app.Keychain); k == "" {
		out = append(out, "Set the OpenRouter key (and the Tavily key for web search): gotong-server setup")
	}
	out = append(out, "Pair your devices again (setup page → New pairing code); this server has a new address")
	here := runtime.GOOS + "/" + runtime.GOARCH
	cfg, err := mcphost.LoadConfig(filepath.Join(dataDir, "mcp.json"))
	if err != nil {
		return out
	}
	names := make([]string, 0, len(cfg.MCPServers))
	for n := range cfg.MCPServers {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		sc := cfg.MCPServers[n]
		if p := missingOnThisMachine(sc); p != "" {
			out = append(out, fmt.Sprintf("MCP server %q needs %s, which is not on this machine (fix it in Tools)", n, p))
			continue
		}
		// A program built on the old machine may not run on this one.
		if m.OS != "" && m.OS != here && filepath.IsAbs(sc.Command) && builtInWorkspace(sc.Command, m) {
			out = append(out, fmt.Sprintf("MCP server %q runs %s, built for %s; this machine is %s. Rebuild it (e.g. ask the agent to run go_build) and restart the server in Tools",
				n, sc.Command, m.OS, here))
		}
	}
	return out
}

// builtInWorkspace reports whether the program lies in a restored workspace.
func builtInWorkspace(cmd string, m backupManifest) bool {
	home, _ := os.UserHomeDir()
	for _, w := range m.Workspaces {
		dst := mapHome(w.Path, m.Home, home)
		if inside(cmd, dst) {
			return true
		}
	}
	return false
}

// missingOnThisMachine names the program or folder an MCP server uses that
// doesn't exist here ("" when all is there, or for URL servers).
func missingOnThisMachine(sc mcphost.ServerConfig) string {
	if sc.Command == "" {
		return ""
	}
	if filepath.IsAbs(sc.Command) {
		if _, err := os.Stat(sc.Command); err != nil {
			return sc.Command
		}
	} else if _, err := exec.LookPath(sc.Command); err != nil {
		return "the program " + sc.Command
	}
	for _, a := range sc.Args {
		if filepath.IsAbs(a) {
			if _, err := os.Stat(a); err != nil {
				return a
			}
		}
	}
	return ""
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
