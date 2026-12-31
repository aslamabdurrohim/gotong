// Package doctor checks a Gotong server's data folder and names a fix for
// each problem it knows how to repair. It reads files only: nothing changes
// until Apply is called with a fix ID, and callers always ask the owner
// first (the CLI asks y/N; later the app shows an approval card).
//
// Fixes are a fixed list on purpose. mcp.json decides which programs Gotong
// runs and settings.json holds the limits, so a repair never edits them
// freely: it puts back a copy that worked, or moves a broken file aside.
// Keys and tokens are never read into a report.
package doctor

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/config"
)

// Status of one check.
type Status string

const (
	OK      Status = "ok"
	Warn    Status = "warning"
	Problem Status = "problem"
)

// Finding is the result of one check.
type Finding struct {
	ID     string `json:"id"`
	Status Status `json:"status"`
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
	Fix    *Fix   `json:"fix,omitempty"`
}

// Fix is a repair doctor can make, with what it changes, in plain words.
type Fix struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Change string `json:"change"`
}

// Env is where and how doctor looks. Dir is required; the hooks that need
// the database or the keychain come from the caller (nil skips the check).
type Env struct {
	Dir       string
	BackupDir string                       // default <Dir>/backups
	HealthURL string                       // e.g. http://127.0.0.1:8787/healthz; "" skips
	KeySet    func() bool                  // the OpenRouter key is set (never its value)
	DBCheck   func(path string) error      // quick integrity check of the database
	LookPath  func(string) (string, error) // default exec.LookPath
	FreeBytes func(dir string) (uint64, error)
	Now       func() time.Time
}

// LastGoodDir holds copies of settings.json and mcp.json from the last
// successful start.
const LastGoodDir = "last-good"

// Files whose last good copy is kept.
var lastGoodFiles = []string{"settings.json", "mcp.json", "agents.json"}

func (e Env) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func (e Env) backupDir() string {
	if e.BackupDir != "" {
		return e.BackupDir
	}
	return filepath.Join(e.Dir, "backups")
}

// Run does every check, in a fixed order.
func Run(e Env) []Finding {
	var out []Finding
	add := func(f Finding) { out = append(out, f) }
	add(checkFolder(e))
	settings, sf := checkSettings(e)
	add(sf)
	add(checkMCP(e))
	for _, f := range checkMCPPrograms(e) {
		add(f)
	}
	add(checkJSON(e, "devices.json", "Paired devices file (devices.json)"))
	add(checkAgentsFile(e))
	add(checkKey(e, settings))
	add(checkDB(e))
	add(checkDisk(e))
	add(checkBackups(e))
	add(checkServer(e))
	return out
}

// Worst is the most serious status in fs.
func Worst(fs []Finding) Status {
	w := OK
	for _, f := range fs {
		if f.Status == Problem {
			return Problem
		}
		if f.Status == Warn {
			w = Warn
		}
	}
	return w
}

func checkFolder(e Env) Finding {
	f := Finding{ID: "data-folder", Title: "Data folder"}
	st, err := os.Stat(e.Dir)
	switch {
	case err != nil:
		f.Status, f.Detail = Problem, fmt.Sprintf("%s can't be read: %v. Check GOTONG_HOME, or start the server once.", e.Dir, err)
	case !st.IsDir():
		f.Status, f.Detail = Problem, e.Dir+" is not a folder."
	case st.Mode().Perm()&0o077 != 0:
		f.Status = Warn
		f.Detail = fmt.Sprintf("%s can be read by other users of this computer (permissions %o). It holds your chats and keys.", e.Dir, st.Mode().Perm())
		f.Fix = &Fix{ID: "data-perms", Label: "Make the data folder private", Change: fmt.Sprintf("permissions %o → 700", st.Mode().Perm())}
	default:
		f.Status, f.Detail = OK, e.Dir
	}
	return f
}

// checkSettings reads settings.json like the server does.
func checkSettings(e Env) (config.Settings, Finding) {
	f := Finding{ID: "settings-json", Title: "Settings file (settings.json)"}
	s, err := config.LoadSettings(e.Dir)
	if err != nil {
		f.Status, f.Detail = Problem, err.Error()+". The server ignores it and runs with default settings (limits, local models, Telegram, projects), and saving a setting in the app would replace the file."
		f.Fix = restoreFix(e, "settings.json")
		return config.Settings{}, f
	}
	f.Status, f.Detail = OK, presence(e, "settings.json", "not there yet: defaults are used")
	return s, f
}

// mcpFile is the part of mcp.json doctor needs (the full shape lives in
// mcphost, which doctor doesn't import).
type mcpFile struct {
	MCPServers map[string]struct {
		Command  string `json:"command"`
		URL      string `json:"url"`
		Disabled bool   `json:"disabled"`
	} `json:"mcpServers"`
}

func readMCP(dir string) (mcpFile, bool, error) {
	var m mcpFile
	b, err := os.ReadFile(filepath.Join(dir, "mcp.json"))
	if errors.Is(err, os.ErrNotExist) {
		return m, false, nil
	}
	if err != nil {
		return m, true, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return m, true, fmt.Errorf("parse mcp.json: %w", err)
	}
	return m, true, nil
}

func checkMCP(e Env) Finding {
	f := Finding{ID: "mcp-json", Title: "MCP servers file (mcp.json)"}
	m, there, err := readMCP(e.Dir)
	if err != nil {
		f.Status, f.Detail = Problem, err.Error()+". The server can't start with it."
		f.Fix = restoreFix(e, "mcp.json")
		return f
	}
	f.Status = OK
	if !there {
		f.Detail = "not there yet: no MCP servers"
	} else {
		f.Detail = fmt.Sprintf("%d MCP server(s)", len(m.MCPServers))
	}
	return f
}

// checkMCPPrograms: each MCP server that starts a program must find it.
func checkMCPPrograms(e Env) []Finding {
	m, _, err := readMCP(e.Dir)
	if err != nil {
		return nil // checkMCP reports it
	}
	look := e.LookPath
	if look == nil {
		look = lookPath
	}
	names := make([]string, 0, len(m.MCPServers))
	for n := range m.MCPServers {
		names = append(names, n)
	}
	sort.Strings(names)
	var out []Finding
	for _, n := range names {
		s := m.MCPServers[n]
		if s.Disabled || s.Command == "" {
			continue
		}
		f := Finding{ID: "mcp-program:" + n, Title: fmt.Sprintf("MCP server %q", n)}
		if _, err := look(s.Command); err != nil {
			// The service may have a different PATH than this terminal.
			f.Status = Warn
			f.Detail = fmt.Sprintf("its program %q was not found here (%v). If the server reports this MCP server as failed, install the program or turn the server off in Tools.", s.Command, err)
			f.Fix = MCPOffFix(n)
		} else {
			f.Status, f.Detail = OK, "program "+s.Command+" found"
		}
		out = append(out, f)
	}
	return out
}

func checkJSON(e Env, name, title string) Finding {
	f := Finding{ID: strings.TrimSuffix(name, ".json") + "-json", Title: title}
	b, err := os.ReadFile(filepath.Join(e.Dir, name))
	switch {
	case errors.Is(err, os.ErrNotExist):
		f.Status, f.Detail = OK, "not there yet"
	case err != nil:
		f.Status, f.Detail = Problem, err.Error()
	case !json.Valid(b):
		f.Status, f.Detail = Problem, name+" is not valid JSON."
		if name == "devices.json" {
			f.Fix = &Fix{ID: "aside:devices.json", Label: "Move the broken devices.json aside",
				Change: "devices.json is removed (backed up first in doctor-backups/). Every phone and computer must pair again (a new pairing code on the setup page)."}
		}
	default:
		f.Status, f.Detail = OK, ""
	}
	return f
}

// agents.json is read only on the very first start.
func checkAgentsFile(e Env) Finding {
	f := Finding{ID: "agents-json", Title: "Starting agents file (agents.json)"}
	if _, err := os.Stat(filepath.Join(e.Dir, "agents.json")); errors.Is(err, os.ErrNotExist) {
		f.Status, f.Detail = OK, "not there: a new server starts with @assistant"
		return f
	}
	if _, err := config.LoadAgents(e.Dir); err != nil {
		f.Status, f.Detail = Problem, err.Error()+". The server can't start with it."
		f.Fix = restoreFix(e, "agents.json")
		return f
	}
	f.Status, f.Detail = OK, "agents for the very first start (later the agents live in the database)"
	return f
}

func checkKey(e Env, s config.Settings) Finding {
	f := Finding{ID: "openrouter-key", Title: "OpenRouter key"}
	if e.KeySet == nil {
		f.Status, f.Detail = OK, "not checked"
		return f
	}
	switch {
	case e.KeySet():
		f.Status, f.Detail = OK, "set (never shown)"
	case s.AnyLocal():
		f.Status, f.Detail = OK, "not set; local models are on"
	default:
		f.Status = Problem
		f.Detail = "not set, and no local models: agents can't answer. Set it on the setup page (gotong-server setup), from a paired device (Settings → Models → Providers), or with gotong-server set-key."
	}
	return f
}

func checkDB(e Env) Finding {
	f := Finding{ID: "database", Title: "Database (gotong.db)"}
	path := config.DBPath(e.Dir)
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		f.Status, f.Detail = OK, "not there yet: made on the first start"
		return f
	}
	if e.DBCheck == nil {
		f.Status, f.Detail = OK, "not checked"
		return f
	}
	if err := e.DBCheck(path); err != nil {
		f.Status = Problem
		f.Detail = fmt.Sprintf("the quick check failed: %v. Stop the server and restore the newest backup from %s (see docs/server-setup.md).", err, e.backupDir())
		f.Fix = dbRestoreFix(e)
		return f
	}
	f.Status, f.Detail = OK, "quick check passed"
	return f
}

const (
	diskWarn    = 1 << 30   // 1 GB
	diskProblem = 200 << 20 // 200 MB
)

func checkDisk(e Env) Finding {
	f := Finding{ID: "disk", Title: "Free disk space"}
	free := e.FreeBytes
	if free == nil {
		free = freeBytes
	}
	n, err := free(e.Dir)
	switch {
	case err != nil:
		f.Status, f.Detail = OK, "not checked: "+err.Error()
	case n < diskProblem:
		f.Status, f.Detail = Problem, fmt.Sprintf("only %s free. The database and backups can't grow; delete old files or make the disk bigger.", size(n))
	case n < diskWarn:
		f.Status, f.Detail = Warn, fmt.Sprintf("%s free. Backups and files will fill it soon.", size(n))
	default:
		f.Status, f.Detail = OK, size(n)+" free"
	}
	return f
}

func checkBackups(e Env) Finding {
	f := Finding{ID: "backups", Title: "Backups"}
	if _, err := os.Stat(config.DBPath(e.Dir)); errors.Is(err, os.ErrNotExist) {
		f.Status, f.Detail = OK, "nothing to back up yet"
		return f
	}
	files, _ := filepath.Glob(filepath.Join(e.backupDir(), "gotong-*.db"))
	var newest time.Time
	for _, p := range files {
		if st, err := os.Stat(p); err == nil && st.ModTime().After(newest) {
			newest = st.ModTime()
		}
	}
	switch age := e.now().Sub(newest); {
	case newest.IsZero():
		f.Status, f.Detail = Warn, "no backup yet in "+e.backupDir()+". The server makes one a day; Settings → Backups → Back up now makes one at once."
	case age > 48*time.Hour:
		f.Status, f.Detail = Warn, fmt.Sprintf("the newest is %d days old. Daily backups may be off (-backup-keep 0) or failing: look in the server log.", int(age.Hours()/24))
	default:
		f.Status, f.Detail = OK, fmt.Sprintf("%d, newest %s", len(files), newest.Format("2006-01-02 15:04"))
	}
	return f
}

// serverStopped: doctor runs from the command line (HealthURL is set) and
// the server doesn't answer there. Only then may the database be swapped.
func serverStopped(e Env) bool {
	if e.HealthURL == "" {
		return false // the running server itself
	}
	c := &http.Client{Timeout: 3 * time.Second}
	res, err := c.Get(e.HealthURL)
	if err != nil {
		return true
	}
	res.Body.Close()
	return false
}

func checkServer(e Env) Finding {
	f := Finding{ID: "server", Title: "Server"}
	if e.HealthURL == "" {
		f.Status, f.Detail = OK, "not checked"
		return f
	}
	c := &http.Client{Timeout: 3 * time.Second}
	res, err := c.Get(e.HealthURL)
	if err != nil {
		f.Status, f.Detail = Warn, "not answering at "+e.HealthURL+" (fine if you stopped it). To start it: bash install.sh, or look at its log."
		return f
	}
	defer res.Body.Close()
	var h struct {
		Ready   bool   `json:"ready"`
		Version string `json:"version"`
	}
	_ = json.NewDecoder(res.Body).Decode(&h)
	if !h.Ready {
		f.Status, f.Detail = Warn, "running ("+h.Version+") but not ready: it waits for an OpenRouter key or a local models address."
		return f
	}
	f.Status, f.Detail = OK, "running, version "+h.Version
	return f
}

func presence(e Env, name, missing string) string {
	if _, err := os.Stat(filepath.Join(e.Dir, name)); errors.Is(err, os.ErrNotExist) {
		return missing
	}
	return ""
}

func size(n uint64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	default:
		return fmt.Sprintf("%d MB", n>>20)
	}
}
