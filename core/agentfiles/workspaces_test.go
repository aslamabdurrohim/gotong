package agentfiles

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/mcphost"
)

// Work folders come from folders and data files in a server's arguments
// and environment, never from its program: not the command (for the
// built-in tools, the gotong-server binary), not a script it runs.
func TestWorkspaceFoldersSkipPrograms(t *testing.T) {
	home := t.TempDir()
	data := filepath.Join(home, "data")
	mk := func(rel string, mode os.FileMode) string {
		p := filepath.Join(home, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte("x"), mode); err != nil {
			t.Fatal(err)
		}
		return p
	}
	os.MkdirAll(data, 0o700)
	notes := filepath.Join(home, "notes")
	os.MkdirAll(notes, 0o755)
	bin := mk("tools/gotong-server", 0o755)
	script := mk("mcp/weather/index.js", 0o644)
	runner := mk("mcp/runner/run", 0o755)
	memory := mk("memory/memory.json", 0o644)
	cfg := mcphost.Config{MCPServers: map[string]mcphost.ServerConfig{
		"gotools": {Command: bin, Args: []string{"gotools", notes}},
		"weather": {Command: "node", Args: []string{script}},
		"runner":  {Command: "sh", Args: []string{runner}},
		"memory":  {Command: "npx", Args: []string{"-y", "server-memory"}, Env: map[string]string{"MEMORY_FILE_PATH": memory}},
	}}
	if err := mcphost.SaveConfig(filepath.Join(data, "mcp.json"), cfg); err != nil {
		t.Fatal(err)
	}
	got := WorkspaceFolders(data, home)
	sort.Strings(got)
	want := []string{filepath.Dir(memory), notes}
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("folders = %v, want %v", got, want)
	}
}
