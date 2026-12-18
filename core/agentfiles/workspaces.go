package agentfiles

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/mcphost"
)

// WorkspaceFolders finds the folders the MCP servers work in: absolute
// paths in their command, arguments and environment (a file counts as its
// folder). Only folders inside home are taken, never home itself or
// Gotong's own folders. Backups (gotong-server backup) and the Agent files
// tab use the same list.
func WorkspaceFolders(dataDir, home string) []string {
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
			// A data file (a memory server's memory.json, a database):
			// its folder is the work folder. A program or script is not:
			// its folder holds the server's own files.
			if isProgram(p, st) {
				return
			}
			p = filepath.Dir(p)
		}
		if WorkspaceAllowed(p, home, dataDir) == nil {
			out = append(out, p)
		}
	}
	// The command is the server's program (for the built-in tools, the
	// gotong-server binary itself), never a work folder.
	for _, sc := range cfg.MCPServers {
		for _, a := range sc.Args {
			add(a)
		}
		for _, v := range sc.Env {
			add(v)
		}
	}
	return out
}

// isProgram reports whether the file p is a program or script rather than
// data: it can be run, or its name says it is code.
func isProgram(p string, st os.FileInfo) bool {
	if st.Mode()&0o111 != 0 {
		return true
	}
	switch strings.ToLower(filepath.Ext(p)) {
	case ".js", ".mjs", ".cjs", ".ts", ".mts", ".cts", ".py", ".rb", ".pl", ".php",
		".sh", ".bash", ".zsh", ".ps1", ".bat", ".cmd", ".exe", ".jar", ".go", ".lua":
		return true
	}
	return false
}

// WorkspaceAllowed reports whether p may be used as a workspace: a folder
// inside home, but not home itself, not Gotong's own folders, and not a
// hidden or system folder at the top of home (~/.ssh, ~/.config,
// ~/Library, …). Restoring files there could change how the computer or
// other programs behave, so a backup file may not put them there.
func WorkspaceAllowed(p, home, dataDir string) error {
	p = filepath.Clean(p)
	if home == "" || !Inside(p, home) {
		return fmt.Errorf("%s is not inside the home folder (%s)", p, home)
	}
	// Not Gotong's own folders: the data folder itself (a workspace may
	// sit inside it, e.g. on Linux where it is the service's home), its
	// backups, or the installed program.
	if p == dataDir || Inside(dataDir, p) ||
		p == filepath.Join(dataDir, "backups") || Inside(p, filepath.Join(dataDir, "backups")) {
		return fmt.Errorf("%s is Gotong's own data folder", p)
	}
	rel, _ := filepath.Rel(home, p)
	top := strings.SplitN(filepath.ToSlash(rel), "/", 2)[0]
	if strings.HasPrefix(top, ".") || strings.EqualFold(top, "Library") || strings.EqualFold(top, "AppData") {
		return fmt.Errorf("%s is in a hidden or system folder (~/%s)", p, top)
	}
	return nil
}

// CollapseFolders removes duplicates and folders inside other ones in the
// list, and returns the rest sorted.
func CollapseFolders(dirs []string) []string {
	sort.Strings(dirs)
	var out []string
	for _, d := range dirs {
		d = filepath.Clean(d)
		keep := true
		for _, o := range out {
			if d == o || Inside(d, o) {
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

// Inside reports whether p is inside dir (not dir itself).
func Inside(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}
