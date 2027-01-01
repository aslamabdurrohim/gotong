package codetools

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	// MaxWrite is the biggest file write_file writes (bytes).
	MaxWrite = 1 << 20
	// MaxList is the most entries ListFiles returns.
	MaxList = 500
)

// inside resolves rel (a relative path in the folder) to a full path that
// is surely inside the folder: no absolute paths, no .., no .git, and no
// link that points outside. The file itself may not exist yet.
func (g Dir) inside(rel string, forWrite bool) (string, string, error) {
	if strings.TrimSpace(rel) == "" {
		return "", "", errors.New("path: give a file, relative to the project folder")
	}
	clean, err := CheckPath(rel)
	if err != nil {
		return "", "", errors.New("path" + strings.TrimPrefix(err.Error(), "paths"))
	}
	clean = filepath.ToSlash(clean)
	for _, seg := range strings.Split(clean, "/") {
		// EqualFold: macOS and Windows treat .GIT as .git.
		if strings.EqualFold(seg, ".git") {
			return "", "", errors.New("path: files in .git can't be changed or read")
		}
	}
	root, err := filepath.EvalSymlinks(g.Path)
	if err != nil {
		return "", "", err
	}
	full := filepath.Join(root, filepath.FromSlash(clean))
	// The deepest folder that exists must resolve inside the root.
	dir := filepath.Dir(full)
	for {
		if _, err := os.Lstat(dir); err == nil {
			break
		}
		if dir == root || dir == filepath.Dir(dir) {
			break
		}
		dir = filepath.Dir(dir)
	}
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", "", err
	}
	if r, err := filepath.Rel(root, realDir); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("path: %s leaves the project folder", clean)
	}
	if forWrite {
		if st, err := os.Lstat(full); err == nil && st.Mode()&fs.ModeSymlink != 0 {
			return "", "", fmt.Errorf("path: %s is a link; change the file it points to instead", clean)
		}
	}
	return full, clean, nil
}

// WriteFile writes a whole file (made with its folders if new). It returns
// a short note, like "wrote notes.md (12 lines, new file)".
func (g Dir) WriteFile(rel, content string) (string, error) {
	if len(content) > MaxWrite {
		return "", fmt.Errorf("content: %d bytes is too big (at most %d)", len(content), MaxWrite)
	}
	full, clean, err := g.inside(rel, true)
	if err != nil {
		return "", err
	}
	what := "changed"
	if st, err := os.Stat(full); errors.Is(err, os.ErrNotExist) {
		what = "new file"
	} else if err == nil && st.IsDir() {
		return "", fmt.Errorf("path: %s is a folder", clean)
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return "", err
	}
	mode := os.FileMode(0o644)
	if st, err := os.Stat(full); err == nil {
		mode = st.Mode().Perm()
	}
	if err := os.WriteFile(full, []byte(content), mode); err != nil {
		return "", err
	}
	return fmt.Sprintf("Wrote %s (%d lines, %s).", clean, strings.Count(content, "\n")+boolInt(content != "" && !strings.HasSuffix(content, "\n")), what), nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// EditFile replaces old with new in a file. old must be found exactly once
// (or all may be true to replace every one).
func (g Dir) EditFile(rel, old, new string, all bool) (string, error) {
	if old == "" {
		return "", errors.New("old_text: give the exact text to replace (copy it from read_lines, without the line numbers)")
	}
	full, clean, err := g.inside(rel, true)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return "", fmt.Errorf("path: %s not found (use write_file for a new file)", clean)
	}
	text := string(data)
	n := strings.Count(text, old)
	switch {
	case n == 0:
		return "", fmt.Errorf("old_text was not found in %s: read the lines again and copy the text exactly (spaces and tabs too)", clean)
	case n > 1 && !all:
		return "", fmt.Errorf("old_text is in %s %d times: add more lines around it so it is found once, or set all=true", clean, n)
	}
	if all {
		text = strings.ReplaceAll(text, old, new)
	} else {
		text = strings.Replace(text, old, new, 1)
	}
	if len(text) > MaxWrite {
		return "", fmt.Errorf("the file would be too big (at most %d bytes)", MaxWrite)
	}
	// The file can be gone by now (another agent, a checkout): say so
	// instead of crashing on a nil file info.
	st, err := os.Stat(full)
	if err != nil {
		return "", fmt.Errorf("%s changed while editing: read it again and try again", clean)
	}
	if err := os.WriteFile(full, []byte(text), st.Mode().Perm()); err != nil {
		return "", err
	}
	return fmt.Sprintf("Edited %s (%d place(s)).", clean, map[bool]int{true: n, false: 1}[all]), nil
}

// DeleteFile removes one file (not a folder).
func (g Dir) DeleteFile(rel string) (string, error) {
	full, clean, err := g.inside(rel, true)
	if err != nil {
		return "", err
	}
	st, err := os.Lstat(full)
	if err != nil {
		return "", fmt.Errorf("path: %s not found", clean)
	}
	if st.IsDir() {
		return "", fmt.Errorf("path: %s is a folder; delete its files one by one", clean)
	}
	if err := os.Remove(full); err != nil {
		return "", err
	}
	return "Deleted " + clean + ".", nil
}

// ListFiles lists the files under a folder of the project (rel "" is the
// whole project), with sizes. Built and hidden folders are skipped, like in
// Search. pattern (optional) filters names like Search's files argument.
func (g Dir) ListFiles(rel, pattern string) (string, error) {
	start := g.Path
	shown := "."
	if strings.TrimSpace(rel) != "" && rel != "." {
		full, clean, err := g.inside(rel, false)
		if err != nil {
			return "", err
		}
		for _, seg := range strings.Split(clean, "/") {
			if strings.HasPrefix(seg, ".") {
				return "", fmt.Errorf("path: hidden folders (%s) are not listed", seg)
			}
		}
		start, shown = full, clean
	}
	if pattern != "" && strings.Contains(pattern, "/") {
		if err := checkPathPattern(pattern); err != nil {
			return "", err
		}
	}
	root, err := filepath.EvalSymlinks(g.Path)
	if err != nil {
		return "", err
	}
	start, err = filepath.EvalSymlinks(start)
	if err != nil {
		return "", fmt.Errorf("path: %s not found", shown)
	}
	var lines []string
	more := false
	err = filepath.WalkDir(start, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != start && (skipDirs[d.Name()] || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		r, _ := filepath.Rel(root, path)
		if pattern != "" && !matchFile(pattern, d.Name(), r) {
			return nil
		}
		if len(lines) == MaxList {
			more = true
			return filepath.SkipAll
		}
		size := ""
		if info, err := d.Info(); err == nil {
			size = humanBytes(info.Size())
		}
		lines = append(lines, filepath.ToSlash(r)+"  "+size)
		return nil
	})
	if err != nil {
		return "", err
	}
	if len(lines) == 0 {
		return "No files in " + shown + ".", nil
	}
	sort.Strings(lines)
	out := strings.Join(lines, "\n")
	if more {
		out += fmt.Sprintf("\n(stopped at %d files; list a folder or use a pattern)", MaxList)
	}
	return out, nil
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}
