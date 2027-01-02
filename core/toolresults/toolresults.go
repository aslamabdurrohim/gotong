// Package toolresults keeps tool results that are too long to send to the
// model in full (a big MCP answer, a long web page). The agent gets the
// start and a name, and reads the rest in pieces (read_saved_result).
//
// Analogy: a long printout goes in a tray by the desk instead of on it; the
// agent reads it a page at a time, and the tray is emptied now and then.
package toolresults

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Limits. A saved result is only needed for the task at hand, so old ones
// go, and a tool that keeps returning huge answers can't fill the disk.
const (
	MaxFileBytes  = 10 << 20           // one saved result (the rest is dropped, with a note)
	MaxTotalBytes = 200 << 20          // all saved results; the oldest go first
	MaxAge        = 7 * 24 * time.Hour // older ones go in the daily cleanup
	// ReadChars is the most one read_saved_result call returns.
	ReadChars = 40_000
)

// Dir is the folder in the data folder (it is not in backups: backups
// copy a fixed list of files).
const Dir = "tool-results"

var nameRE = regexp.MustCompile(`^tr_[0-9a-f]{12}$`)

// NameRE finds saved results' names in text (the runner offers the read
// tool when a conversation mentions one).
var NameRE = regexp.MustCompile(`\btr_[0-9a-f]{12}\b`)

// ErrNotFound: no saved result with that name (a wrong name, or cleaned up).
var ErrNotFound = errors.New("no saved result with that name: it may be older than 7 days and gone. Call the tool again")

// Store keeps saved results in a folder. The zero value is not usable; use
// New.
type Store struct {
	dir string
	Now func() time.Time // for tests
	mu  sync.Mutex
}

// New returns a store in dataDir/tool-results (made when first needed).
func New(dataDir string) *Store {
	return &Store{dir: filepath.Join(dataDir, Dir), Now: time.Now}
}

// Save keeps text and returns its name. Text past MaxFileBytes is dropped
// (cut at a character boundary), with a note at the end. It then cleans
// up, so the folder stays under MaxTotalBytes.
func (s *Store) Save(agent, tool, text string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return "", err
	}
	if len(text) > MaxFileBytes {
		cut := MaxFileBytes
		for cut > 0 && !utf8.RuneStart(text[cut]) {
			cut--
		}
		text = text[:cut] + fmt.Sprintf("\n…(the rest, %d more bytes, was not kept: a saved result keeps at most %d MB)", len(text)-cut, MaxFileBytes>>20)
	}
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	name := "tr_" + hex.EncodeToString(b)
	// Who and which tool go in a first line for a person who opens the
	// file; Read skips it.
	head := fmt.Sprintf("# saved result of %s for @%s, %s\n", tool, agent, s.Now().UTC().Format(time.RFC3339))
	if err := os.WriteFile(s.path(name), []byte(head+text), 0o600); err != nil {
		return "", err
	}
	s.cleanLocked()
	return name, nil
}

// Read returns up to n characters (at most ReadChars) of a saved result,
// from character start on, and the result's length in characters.
func (s *Store) Read(name string, start, n int) (string, int, error) {
	if !nameRE.MatchString(name) { // a name, never a path
		return "", 0, ErrNotFound
	}
	raw, err := os.ReadFile(s.path(name))
	if errors.Is(err, fs.ErrNotExist) {
		return "", 0, ErrNotFound
	}
	if err != nil {
		return "", 0, err
	}
	text := string(raw)
	if i := strings.IndexByte(text, '\n'); i >= 0 && strings.HasPrefix(text, "# saved result") {
		text = text[i+1:]
	}
	runes := []rune(text)
	total := len(runes)
	if n <= 0 || n > ReadChars {
		n = ReadChars
	}
	if start < 0 {
		start = 0
	}
	if start >= total {
		return "", total, nil
	}
	end := min(start+n, total)
	return string(runes[start:end]), total, nil
}

// Clean removes saved results older than MaxAge, then the oldest ones
// until the rest fit in MaxTotalBytes. The server calls it once a day.
func (s *Store) Clean() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cleanLocked()
}

func (s *Store) cleanLocked() {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return
	}
	type file struct {
		path string
		size int64
		mod  time.Time
	}
	var files []file
	var total int64
	now := s.Now()
	for _, e := range entries {
		name := strings.TrimSuffix(e.Name(), ".txt")
		if e.IsDir() || !nameRE.MatchString(name) || !strings.HasSuffix(e.Name(), ".txt") {
			continue // only our own files are ever removed
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		p := filepath.Join(s.dir, e.Name())
		if now.Sub(info.ModTime()) > MaxAge {
			_ = os.Remove(p)
			continue
		}
		files = append(files, file{p, info.Size(), info.ModTime()})
		total += info.Size()
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod.Before(files[j].mod) })
	for i := 0; total > MaxTotalBytes && i < len(files); i++ {
		if os.Remove(files[i].path) == nil {
			total -= files[i].size
		}
	}
}

func (s *Store) path(name string) string { return filepath.Join(s.dir, name+".txt") }

// Folder is where the saved results are (for the Files page).
func (s *Store) Folder() string { return s.dir }
