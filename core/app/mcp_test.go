package app

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/mcphost"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// emits records event names. Background work (a sign-in) emits too, so it locks.
type emits struct {
	mu    sync.Mutex
	names []string
}

func (e *emits) Emit(name string, _ any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.names = append(e.names, name)
}

func (e *emits) list() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.names...)
}

func testApp(t *testing.T) (*App, *emits) {
	dir := t.TempDir()
	host := tools.NewMulti()
	host.Add("builtin", tools.Builtins())
	ev := &emits{}
	a := &App{dir: dir, host: host, emit: ev, pool: mcphost.Start(context.Background(), mcphost.Config{}, time.Second)}
	a.refreshTools()
	return a, ev
}

func TestValidateMCP(t *testing.T) {
	ok := mcphost.ServerConfig{Command: "npx"}
	for _, bad := range []string{"", "Bad", "has space", "builtin", "a__b", strings.Repeat("x", 40)} {
		if validateMCP(bad, ok) == nil {
			t.Errorf("name %q accepted", bad)
		}
	}
	if validateMCP("everything", ok) != nil || validateMCP("deep-wiki_2", mcphost.ServerConfig{URL: "https://x.dev/mcp"}) != nil {
		t.Error("good config refused")
	}
	if validateMCP("x", mcphost.ServerConfig{}) == nil || validateMCP("x", mcphost.ServerConfig{Command: "a", URL: "https://b"}) == nil {
		t.Error("needs exactly one of command or URL")
	}
	if validateMCP("x", mcphost.ServerConfig{URL: "ftp://x"}) == nil {
		t.Error("ftp URL accepted")
	}
	// http:// only for this machine; the token would go out unencrypted.
	for _, u := range []string{"http://localhost:3000/mcp", "http://127.0.0.1:8080/mcp", "http://[::1]:9/mcp"} {
		if err := validateMCP("x", mcphost.ServerConfig{URL: u}); err != nil {
			t.Errorf("%s refused: %v", u, err)
		}
	}
	for _, u := range []string{"http://example.com/mcp", "http://100.64.1.2/mcp", "http://localhost.evil.com/mcp", "http://[::1%25lo]/mcp"} {
		if validateMCP("x", mcphost.ServerConfig{URL: u}) == nil {
			t.Errorf("%s accepted", u)
		}
	}
}

func TestMCPServerLifecycle(t *testing.T) {
	a, ev := testApp(t)
	missing := filepath.Join(t.TempDir(), "no-such-mcp-server")
	srv, err := a.SaveMCPServer("broken", mcphost.ServerConfig{Command: missing}, true)
	if err != nil {
		t.Fatal(err)
	}
	if srv.Running || srv.Error == "" {
		t.Fatalf("a server that can't start should be saved with its error: %+v", srv)
	}
	if _, err := a.SaveMCPServer("broken", mcphost.ServerConfig{Command: missing}, true); err == nil {
		t.Fatal("duplicate name accepted")
	}
	if info := a.CurrentInfo(); info.MCPErrors["broken"] == "" {
		t.Fatalf("error not in Info: %+v", info.MCPErrors)
	}
	if len(ev.names) == 0 || ev.names[len(ev.names)-1] != EvTools {
		t.Fatalf("no %s event: %v", EvTools, ev.names)
	}
	st, err := os.Stat(filepath.Join(a.dir, "mcp.json"))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("mcp.json mode %v (it can hold tokens)", st.Mode().Perm())
	}
	// Turning it off keeps it in the file without trying to start it.
	srv, err = a.SaveMCPServer("broken", mcphost.ServerConfig{Command: missing, Disabled: true}, false)
	if err != nil || srv.Running || srv.Error != "" {
		t.Fatalf("disabled: %+v %v", srv, err)
	}
	if err := a.DeleteMCPServer("broken"); err != nil {
		t.Fatal(err)
	}
	if list, _ := a.MCPServers(); len(list) != 0 {
		t.Fatalf("still listed: %+v", list)
	}
	if err := a.DeleteMCPServer("broken"); err == nil {
		t.Fatal("deleting a missing server should fail")
	}
	if tl := a.CurrentInfo().Tools; len(tl) == 0 || !strings.HasPrefix(tl[0], "builtin__") {
		t.Fatalf("built-in tools lost: %v", tl)
	}
}

func TestProtectedFolderWarning(t *testing.T) {
	home := "/Users/a"
	cases := []struct {
		goos string
		args []string
		warn bool
	}{
		{"darwin", []string{"-y", "pkg", "/Users/a/Downloads/lab"}, true},
		{"darwin", []string{"gotools", "/Users/a/Documents"}, true},
		{"darwin", []string{"/Users/a/gotong-lab/x"}, false},
		{"darwin", []string{"/Users/a/DownloadsX/x"}, false},
		{"linux", []string{"/Users/a/Downloads/lab"}, false},
	}
	for _, c := range cases {
		if got := protectedFolderWarning(c.goos, home, c.args) != ""; got != c.warn {
			t.Errorf("%s %v: warn=%v", c.goos, c.args, got)
		}
	}
}
