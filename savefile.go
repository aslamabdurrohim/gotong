package main

// Saving files on desktop. The web view ignores <a download> links, so the
// window asks Go instead: SaveStart shows the normal Save window, the file
// is written in pieces (SaveWrite), and SaveEnd moves it into place. A file
// is first written next to the target under a hidden name, so a cancelled
// or failed save never leaves half a file under the chosen name.

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type saveJob struct {
	f    *os.File
	tmp  string
	path string
}

var (
	savesMu sync.Mutex
	saves   = map[string]*saveJob{}
)

// SaveStart asks where to save a file named name. It returns "" when the
// user cancels, otherwise an id for SaveWrite, SaveEnd and SaveCancel.
func (c *ChatService) SaveStart(name string) (string, error) {
	dlg := c.wails.Dialog.SaveFile().
		SetFilename(saveFileName(name)).
		CanCreateDirectories(true)
	if home, err := os.UserHomeDir(); err == nil {
		if dl := filepath.Join(home, "Downloads"); isDir(dl) {
			dlg.SetDirectory(dl)
		}
	}
	if w := c.wails.Window.Current(); w != nil {
		dlg.AttachToWindow(w)
	}
	path, err := dlg.PromptForSingleSelection()
	if err != nil || path == "" {
		return "", err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".part-*")
	if err != nil {
		return "", err
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b)
	savesMu.Lock()
	saves[id] = &saveJob{f: f, tmp: f.Name(), path: path}
	savesMu.Unlock()
	return id, nil
}

// SaveWrite adds a piece (base64) to the file.
func (c *ChatService) SaveWrite(id, data string) error {
	j := saveJobByID(id, false)
	if j == nil {
		return errors.New("this save was stopped")
	}
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return err
	}
	_, err = j.f.Write(b)
	return err
}

// SaveEnd finishes the file and returns where it was saved.
func (c *ChatService) SaveEnd(id string) (string, error) {
	j := saveJobByID(id, true)
	if j == nil {
		return "", errors.New("this save was stopped")
	}
	if err := j.f.Close(); err != nil {
		_ = os.Remove(j.tmp)
		return "", err
	}
	if err := os.Rename(j.tmp, j.path); err != nil {
		_ = os.Remove(j.tmp)
		return "", err
	}
	return j.path, nil
}

// SaveCancel stops a save and removes the unfinished file.
func (c *ChatService) SaveCancel(id string) {
	if j := saveJobByID(id, true); j != nil {
		_ = j.f.Close()
		_ = os.Remove(j.tmp)
	}
}

func saveJobByID(id string, remove bool) *saveJob {
	savesMu.Lock()
	defer savesMu.Unlock()
	j := saves[id]
	if remove {
		delete(saves, id)
	}
	return j
}

// saveFileName keeps only the base name and drops characters that Finder or
// Windows won't accept.
func saveFileName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '-'
		}
		return r
	}, name)
	name = strings.Trim(name, " .")
	if name == "" {
		return "download"
	}
	return name
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}
