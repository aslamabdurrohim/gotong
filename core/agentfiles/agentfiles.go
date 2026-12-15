// Package agentfiles lists and reads the files your agents write in their
// work folders (Files → Agent files): the folders MCP servers work in,
// project folders and coding tasks' worktrees.
//
// Analogy: a window into the agents' desks. You can look at anything on a
// desk and take a copy, but you can't move or change it, and the window
// shows only that desk (no hidden drawers, and no doors to other rooms).
// So this package only reads; nothing here changes a file.
package agentfiles

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// Folder kinds.
const (
	KindWorkspace = "workspace" // a folder an MCP server works in (from mcp.json)
	KindProject   = "project"   // a project's git folder (Settings → Projects)
	KindTask      = "task"      // an open coding task's worktree
)

const (
	// MaxPerFolder is how many files one folder shows (the newest).
	MaxPerFolder = 200
	// MaxScan is how many entries one folder walk looks at. A big folder
	// (a whole code folder) stops there, so the list stays quick.
	MaxScan = 20000
	// MaxRead is the biggest file that opens or downloads in the app. Files
	// go through the RPC API as base64, like chat files.
	MaxRead = 10 << 20
)

// Folder is one folder agents work in. Path is its ID: the app sends it
// back to open a file, and only folders in the current list are accepted.
type Folder struct {
	Kind  string `json:"kind"`
	Label string `json:"label"` // the project name, the task title, or the folder's name
	Path  string `json:"path"`  // the full path on the server
	// Hide are folders that are never listed or opened when they are inside
	// this one: Gotong's own data folder, for example when a project is the
	// whole home folder. Never sent to the app.
	Hide []string `json:"-"`
}

// hidden reports whether p (a real path inside root, the folder's real
// path) is in one of f.Hide. A Hide folder that holds root itself (a task
// worktree inside the data folder) hides nothing.
func (f Folder) hidden(root, p string) bool {
	for _, h := range f.Hide {
		if h == "" {
			continue
		}
		if r, err := filepath.EvalSymlinks(h); err == nil {
			h = r
		}
		h = filepath.Clean(h)
		if !Inside(h, root) {
			continue
		}
		if p == h || Inside(p, h) {
			return true
		}
	}
	return false
}

// File is one file in a folder.
type File struct {
	Path     string    `json:"path"` // relative to the folder, with / between parts
	Name     string    `json:"name"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
}

// FolderFiles is a folder and its newest files.
type FolderFiles struct {
	Folder
	Files []File `json:"files"`
	// More counts matching files that are not in Files (only the newest
	// MaxPerFolder are).
	More int `json:"more,omitempty"`
	// Partial: the folder has more than MaxScan entries; only the first
	// ones were looked at.
	Partial bool `json:"partial,omitempty"`
	// Error says why the folder can't be read (for example, it is gone).
	Error string `json:"error,omitempty"`
}

// Content is a file with its data, to show or save it.
type Content struct {
	File
	Folder string `json:"folder"`
	// Type is image/png, image/jpeg, image/gif, image/webp,
	// application/pdf, text/plain or application/octet-stream (anything
	// else). It comes from the file's content, not its name.
	Type string `json:"type"`
	Data string `json:"data"` // standard base64
}

// skipName reports whether a file or folder is never shown: hidden ones
// (.git, .env, .ssh, …) and node_modules. Hidden files often hold keys.
func skipName(name string) bool {
	return strings.HasPrefix(name, ".") || strings.EqualFold(name, "node_modules")
}

// List returns the files in each folder, newest first. name keeps only
// files whose name has it (any case). Folders with the newest files come
// first; with a name, folders with no match are left out.
func List(folders []Folder, name string) []FolderFiles {
	q := strings.ToLower(strings.TrimSpace(name))
	out := []FolderFiles{}
	for _, f := range folders {
		ff := scan(f, q)
		if q != "" && len(ff.Files) == 0 && ff.Error == "" {
			continue
		}
		out = append(out, ff)
	}
	newest := func(ff FolderFiles) time.Time {
		if len(ff.Files) == 0 {
			return time.Time{}
		}
		return ff.Files[0].Modified
	}
	sort.SliceStable(out, func(i, j int) bool { return newest(out[i]).After(newest(out[j])) })
	return out
}

// scan walks one folder. It never follows a link (to a file or a folder),
// so it can't leave the folder.
func scan(f Folder, q string) FolderFiles {
	out := FolderFiles{Folder: f, Files: []File{}}
	// The folder itself may be reached through a link (on macOS /tmp is
	// one); WalkDir would not go into it, so start from the real folder.
	root, err := filepath.EvalSymlinks(f.Path)
	if err == nil {
		var st os.FileInfo
		if st, err = os.Stat(root); err == nil && !st.IsDir() {
			err = errors.New("not a folder")
		}
	}
	if err != nil {
		out.Error = "This folder is gone or can't be read."
		return out
	}
	seen := 0
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if p == root {
			return err // a root that can't be read ends the walk
		}
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir // a folder we may not read: skip it
			}
			return nil
		}
		if seen++; seen > MaxScan {
			out.Partial = true
			return fs.SkipAll
		}
		if skipName(d.Name()) || f.hidden(root, p) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() || !d.Type().IsRegular() { // links, sockets, …
			return nil
		}
		if q != "" && !strings.Contains(strings.ToLower(d.Name()), q) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		out.Files = append(out.Files, File{Path: filepath.ToSlash(rel), Name: d.Name(), Size: info.Size(), Modified: info.ModTime()})
		return nil
	})
	sort.Slice(out.Files, func(i, j int) bool {
		a, b := out.Files[i], out.Files[j]
		if !a.Modified.Equal(b.Modified) {
			return a.Modified.After(b.Modified)
		}
		return a.Path < b.Path
	})
	if len(out.Files) > MaxPerFolder {
		out.More = len(out.Files) - MaxPerFolder
		out.Files = out.Files[:MaxPerFolder]
	}
	return out
}

// checkRel cleans a path inside a folder. It refuses paths that could
// leave the folder or reach what List never shows.
func checkRel(rel string) (string, error) {
	rel = strings.TrimSpace(rel)
	if rel == "" {
		return "", errors.New("path: give a file in the folder")
	}
	if strings.Contains(rel, "\\") || strings.ContainsRune(rel, 0) || filepath.IsAbs(rel) ||
		strings.HasPrefix(rel, "/") || filepath.VolumeName(rel) != "" {
		return "", errors.New("path: give a path inside the folder, like notes/plan.md")
	}
	clean := path.Clean(rel)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", errors.New("path: give a path inside the folder, like notes/plan.md")
	}
	for _, seg := range strings.Split(clean, "/") {
		if skipName(seg) {
			return "", errors.New("path: hidden files, .git and node_modules are not shown")
		}
	}
	return clean, nil
}

// Read returns one file from one of the folders, for the app to show or
// save. folder must be the Path of a folder in the list. Links are never
// followed, and files over MaxRead are refused.
func Read(folders []Folder, folder, rel string) (Content, error) {
	var f *Folder
	for i := range folders {
		if folders[i].Path == folder {
			f = &folders[i]
			break
		}
	}
	if f == nil {
		return Content{}, errors.New("folder: this is not one of your agents' folders (it may have been removed); reload the list")
	}
	clean, err := checkRel(rel)
	if err != nil {
		return Content{}, err
	}
	root, err := filepath.EvalSymlinks(f.Path)
	if err != nil {
		return Content{}, errors.New("folder: this folder is gone or can't be read")
	}
	full := filepath.Join(root, filepath.FromSlash(clean))
	real, err := filepath.EvalSymlinks(full)
	if err != nil {
		return Content{}, fmt.Errorf("path: %s is not in the folder any more; reload the list", clean)
	}
	if real != full {
		return Content{}, fmt.Errorf("path: %s is a link or inside one, and Gotong does not open links here", clean)
	}
	if f.hidden(root, full) {
		return Content{}, fmt.Errorf("path: %s is in Gotong's own data folder, which is not shown here", clean)
	}
	// os.Root opens the file in a way that can't leave the folder, even if
	// something changes between the check above and the open.
	r, err := os.OpenRoot(root)
	if err != nil {
		return Content{}, errors.New("folder: this folder is gone or can't be read")
	}
	defer r.Close()
	fh, err := r.Open(filepath.FromSlash(clean))
	if err != nil {
		return Content{}, fmt.Errorf("path: %s can't be opened", clean)
	}
	defer fh.Close()
	st, err := fh.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return Content{}, fmt.Errorf("path: %s is not a file", clean)
	}
	if st.Size() > MaxRead {
		return Content{}, fmt.Errorf("file: %s is too big to open in the app (%.1f MB, at most %d MB); find it on the server at %s",
			path.Base(clean), float64(st.Size())/(1<<20), MaxRead>>20, full)
	}
	data, err := io.ReadAll(io.LimitReader(fh, MaxRead+1))
	if err != nil {
		return Content{}, fmt.Errorf("path: %s can't be read", clean)
	}
	if len(data) > MaxRead {
		return Content{}, fmt.Errorf("file: %s is too big to open in the app (at most %d MB)", path.Base(clean), MaxRead>>20)
	}
	return Content{
		File:   File{Path: clean, Name: path.Base(clean), Size: int64(len(data)), Modified: st.ModTime()},
		Folder: f.Path,
		Type:   detectType(data),
		Data:   encode(data),
	}, nil
}

// detectType decides what the app may do with a file, by its content: show
// an image or a PDF, show text (as plain text, never as a web page), or
// only save it.
func detectType(data []byte) string {
	switch t := http.DetectContentType(data); t {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "application/pdf":
		return t
	}
	if utf8.Valid(data) && !bytes.ContainsRune(data, 0) {
		return "text/plain"
	}
	return "application/octet-stream"
}

func encode(data []byte) string { return base64.StdEncoding.EncodeToString(data) }
