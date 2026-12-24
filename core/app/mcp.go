package app

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/mcphost"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// EvTools tells the UI that the tool list or MCP servers changed (data: Info).
const EvTools = "chat:tools"

// MCPConnectTimeout is how long adding or restarting a server may take
// (an "npx" server may download its package the first time).
const MCPConnectTimeout = 90 * time.Second

// MCPServer is one configured MCP server and how it is doing.
type MCPServer struct {
	Name    string               `json:"name"`
	Config  mcphost.ServerConfig `json:"config"`
	Running bool                 `json:"running"`
	Error   string               `json:"error,omitempty"`
	Tools   []string             `json:"tools"` // model-facing names, e.g. "proton__send_email"
	Warning string               `json:"warning,omitempty"`
	// SignedIn: an OAuth server has a saved sign-in.
	SignedIn bool `json:"signedIn,omitempty"`
}

// NewServerAgent is the only agent that gets a newly added MCP server's tools.
const NewServerAgent = "assistant"

var mcpNameRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]|_[a-z0-9-]){0,31}$`)

// CurrentInfo returns the latest Info (tools and MCP status).
func (a *App) CurrentInfo() Info {
	a.infoMu.Lock()
	defer a.infoMu.Unlock()
	return a.Info
}

func (a *App) mcpPath() string { return filepath.Join(a.dir, "mcp.json") }

// MCPServers lists the servers in mcp.json, sorted by name.
func (a *App) MCPServers() ([]MCPServer, error) {
	cfg, err := mcphost.LoadConfig(a.mcpPath())
	if err != nil {
		return nil, err
	}
	info := a.CurrentInfo()
	home, _ := os.UserHomeDir()
	out := []MCPServer{}
	for name, sc := range cfg.MCPServers {
		srv := MCPServer{Name: name, Config: sc, Tools: []string{}, Warning: protectedFolderWarning(runtime.GOOS, home, sc.Args)}
		if sc.OAuth {
			srv.SignedIn = oauthSignedIn(Keychain, name)
		}
		running, serr := a.pool.Status(name)
		srv.Running = running
		if serr != nil {
			srv.Error = serr.Error()
		}
		prefix := tools.ExposedName(name, "")
		for _, t := range info.Tools {
			if strings.HasPrefix(t, prefix) {
				srv.Tools = append(srv.Tools, t)
			}
		}
		out = append(out, srv)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func validateMCP(name string, sc mcphost.ServerConfig) error {
	switch {
	case !mcpNameRE.MatchString(name):
		return errors.New("name: use 1–32 lowercase letters, digits, - or _ (it becomes part of tool names)")
	case name == "builtin":
		return errors.New(`"builtin" is reserved for Gotong's own tools`)
	case (sc.Command == "") == (sc.URL == ""):
		return errors.New("give either a program to run (command) or a URL, not both")
	case sc.URL != "" && !strings.HasPrefix(sc.URL, "https://") && !strings.HasPrefix(sc.URL, "http://"):
		return errors.New("the URL must start with https:// (or http:// for a server on this machine)")
	case strings.HasPrefix(sc.URL, "http://") && !loopbackURL(sc.URL):
		// Plain http sends the server's headers (often a token) unencrypted.
		return errors.New("URL: use https://; http:// is only for a server on this machine (localhost or 127.0.0.1)")
	case sc.OAuth && sc.URL == "":
		return errors.New("sign-in (OAuth) works only with a remote server (URL)")
	case sc.OAuth && hasHeader(sc.Headers, "Authorization"):
		return errors.New("remove the Authorization header: with sign-in, Gotong adds it itself")
	}
	return nil
}

// loopbackURL reports whether raw points to this machine.
func loopbackURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	if h == "localhost" {
		return true
	}
	ip, err := netip.ParseAddr(h)
	return err == nil && ip.Zone() == "" && ip.Unmap().IsLoopback()
}

// SaveMCPServer adds (isNew) or changes a server in mcp.json and
// (re)connects it right away. A server that fails to start is still saved;
// its error is shown so it can be fixed.
func (a *App) SaveMCPServer(name string, sc mcphost.ServerConfig, isNew bool) (MCPServer, error) {
	name = strings.TrimSpace(name)
	sc.Command = strings.TrimSpace(sc.Command)
	sc.URL = strings.TrimSpace(sc.URL)
	if err := validateMCP(name, sc); err != nil {
		return MCPServer{}, err
	}
	a.mcpMu.Lock()
	defer a.mcpMu.Unlock()
	cfg, err := mcphost.LoadConfig(a.mcpPath())
	if err != nil {
		return MCPServer{}, err
	}
	old, exists := cfg.MCPServers[name]
	if isNew && exists {
		return MCPServer{}, fmt.Errorf("a server named %q already exists", name)
	} else if !isNew && !exists {
		return MCPServer{}, fmt.Errorf("no server named %q", name)
	}
	if isNew {
		old = mcphost.ServerConfig{}
	} else if old.SafeBrowser {
		sc.SafeBrowser = true // the browser's checks stay when its settings are edited
	}
	// Secrets go to the keychain; mcp.json keeps SecretRef.
	sc.Headers, sc.Env = copyMap(sc.Headers), copyMap(sc.Env)
	if err := storeSecrets(Keychain, name, &sc, old); err != nil {
		return MCPServer{}, err
	}
	cfg.MCPServers[name] = sc
	if err := mcphost.SaveConfig(a.mcpPath(), cfg); err != nil {
		return MCPServer{}, err
	}
	if isNew && a.Service != nil {
		// A new server's tools go to @assistant only; tick it in other
		// agents' editors to give it to them (a coding agent needs no Notion).
		if err := a.Service.LimitNewServer(name, NewServerAgent); err != nil {
			return MCPServer{}, fmt.Errorf("saved, but could not keep it from the other agents: %v", err)
		}
	}
	a.restartMCP(name, sc)
	a.refreshTools()
	return a.mcpServer(name)
}

// restartMCP (re)connects a server with its secrets from the keychain.
func (a *App) restartMCP(name string, sc mcphost.ServerConfig) {
	r, err := resolveSecrets(Keychain, name, sc)
	if err != nil {
		a.pool.Remove(name, a.host)
		a.pool.Fail(name, err)
		return
	}
	_ = a.pool.Restart(context.Background(), name, r, a.host, MCPConnectTimeout)
}

func hasHeader(h map[string]string, name string) bool {
	for k := range h {
		if strings.EqualFold(k, name) {
			return true
		}
	}
	return false
}

func copyMap(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// RestartMCPServer reconnects a server (after its program was updated, or
// when it stopped).
func (a *App) RestartMCPServer(name string) (MCPServer, error) {
	a.mcpMu.Lock()
	defer a.mcpMu.Unlock()
	cfg, err := mcphost.LoadConfig(a.mcpPath())
	if err != nil {
		return MCPServer{}, err
	}
	sc, ok := cfg.MCPServers[name]
	if !ok {
		return MCPServer{}, fmt.Errorf("no server named %q", name)
	}
	a.restartMCP(name, sc)
	a.refreshTools()
	return a.mcpServer(name)
}

// DeleteMCPServer stops a server and removes it from mcp.json.
func (a *App) DeleteMCPServer(name string) error {
	a.mcpMu.Lock()
	defer a.mcpMu.Unlock()
	cfg, err := mcphost.LoadConfig(a.mcpPath())
	if err != nil {
		return err
	}
	old, ok := cfg.MCPServers[name]
	if !ok {
		return fmt.Errorf("no server named %q", name)
	}
	delete(cfg.MCPServers, name)
	if err := mcphost.SaveConfig(a.mcpPath(), cfg); err != nil {
		return err
	}
	deleteSecrets(Keychain, name, old)
	_ = Keychain.Delete(oauthKey(name)) // its sign-in, if it had one
	a.pool.Remove(name, a.host)
	a.refreshTools()
	return nil
}

// protectedFolderWarning warns when a server is given a folder that macOS
// guards (Desktop, Documents, Downloads): a background program asks for
// permission first, nobody sees the question, and the tool calls hang.
func protectedFolderWarning(goos, home string, args []string) string {
	if goos != "darwin" || home == "" {
		return ""
	}
	for _, arg := range args {
		for _, f := range []string{"Desktop", "Documents", "Downloads"} {
			dir := filepath.Join(home, f)
			if arg == dir || strings.HasPrefix(arg, dir+string(filepath.Separator)) {
				return fmt.Sprintf("%s is inside %s. macOS asks before a background program opens that folder, and nobody sees the question, so tool calls there hang. Use a folder outside Desktop, Documents and Downloads, e.g. ~/gotong-lab.", arg, f)
			}
		}
	}
	return ""
}

func (a *App) mcpServer(name string) (MCPServer, error) {
	all, err := a.MCPServers()
	if err != nil {
		return MCPServer{}, err
	}
	for _, s := range all {
		if s.Name == name {
			return s, nil
		}
	}
	return MCPServer{}, fmt.Errorf("no server named %q", name)
}

// refreshTools rebuilds Info from the live tool list and tells the UI.
func (a *App) refreshTools() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ts, listErr := a.host.List(ctx)
	a.infoMu.Lock()
	info := a.Info
	info.MCPServers = a.pool.Names()
	info.MCPErrors = map[string]string{}
	for name, e := range a.pool.ErrorsCopy() {
		info.MCPErrors[name] = e.Error()
	}
	if listErr != nil {
		info.MCPErrors["(list)"] = listErr.Error()
	}
	info.Tools = make([]string, 0, len(ts))
	for _, t := range ts {
		info.Tools = append(info.Tools, t.Name)
	}
	a.Info = info
	a.infoMu.Unlock()
	if a.emit != nil {
		a.emit.Emit(EvTools, info)
	}
}
