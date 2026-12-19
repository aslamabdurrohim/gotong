package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aslamabdurrohim/gotong/core/doctor"
	"github.com/aslamabdurrohim/gotong/core/mcphost"
	"github.com/aslamabdurrohim/gotong/core/secrets"
)

func memKeychain(t *testing.T) *secrets.Mem {
	t.Helper()
	old := Keychain
	m := &secrets.Mem{}
	Keychain = m
	t.Cleanup(func() { Keychain = old })
	return m
}

func TestIsSecretName(t *testing.T) {
	for _, n := range []string{"Authorization", "X-API-Key", "GITHUB_PERSONAL_ACCESS_TOKEN", "DB_PASSWORD", "Cookie", "client_secret"} {
		if !IsSecretName(n) {
			t.Errorf("%s should be a secret", n)
		}
	}
	for _, n := range []string{"X-MCP-Toolsets", "PATH", "NODE_ENV", "Accept", "HOME"} {
		if IsSecretName(n) {
			t.Errorf("%s should not be a secret", n)
		}
	}
}

func TestStoreAndResolveSecrets(t *testing.T) {
	ks := memKeychain(t)
	sc := mcphost.ServerConfig{URL: "https://api.example.com/mcp",
		Headers: map[string]string{"Authorization": "Bearer t0ken", "X-MCP-Toolsets": "issues"}}
	if err := storeSecrets(ks, "github", &sc, mcphost.ServerConfig{}); err != nil {
		t.Fatal(err)
	}
	if sc.Headers["Authorization"] != SecretRef || sc.Headers["X-MCP-Toolsets"] != "issues" {
		t.Fatalf("headers = %v", sc.Headers)
	}
	if v, _ := ks.Get("mcp-github-header-authorization"); v != "Bearer t0ken" {
		t.Fatalf("keychain = %q", v)
	}
	r, err := resolveSecrets(ks, "github", sc)
	if err != nil || r.Headers["Authorization"] != "Bearer t0ken" || sc.Headers["Authorization"] != SecretRef {
		t.Fatalf("resolve: %v %v (stored copy %v)", r.Headers, err, sc.Headers)
	}

	// Saving the form again with the mask (SecretRef) keeps the token.
	again := mcphost.ServerConfig{URL: sc.URL, Headers: map[string]string{"Authorization": SecretRef}}
	if err := storeSecrets(ks, "github", &again, sc); err != nil {
		t.Fatal(err)
	}
	if v, _ := ks.Get("mcp-github-header-authorization"); v != "Bearer t0ken" {
		t.Errorf("token changed: %q", v)
	}
	// A removed header removes its secret; a ref with nothing saved is an error.
	none := mcphost.ServerConfig{URL: sc.URL}
	storeSecrets(ks, "github", &none, again)
	if _, err := ks.Get("mcp-github-header-authorization"); err == nil {
		t.Error("removed header's secret is still saved")
	}
	if err := storeSecrets(ks, "github", &again, none); err == nil || !strings.Contains(err.Error(), "type it again") {
		t.Errorf("ref without a saved value: %v", err)
	}
	if _, err := resolveSecrets(ks, "github", again); err == nil || !strings.Contains(err.Error(), "Open Tools → github") {
		t.Errorf("resolve missing: %v", err)
	}
	if got := MissingMCPSecrets("github", again); strings.Join(got, ",") != "Authorization" {
		t.Errorf("missing = %v", got)
	}
	// A non-secret header can't be a ref.
	bad := mcphost.ServerConfig{URL: sc.URL, Headers: map[string]string{"Accept": SecretRef}}
	if err := storeSecrets(ks, "github", &bad, none); err == nil {
		t.Error("a ref for a plain header was accepted")
	}
}

func TestMoveSecretsOut(t *testing.T) {
	ks := memKeychain(t)
	dir := t.TempDir()
	plain := `{"mcpServers":{"github":{"url":"https://api.example.com/mcp","headers":{"Authorization":"Bearer t0ken"}},` +
		`"files":{"command":"npx","env":{"GITHUB_TOKEN":"ghp_x","NODE_ENV":"production"}}}}`
	os.WriteFile(filepath.Join(dir, "mcp.json"), []byte(plain), 0o600)
	os.MkdirAll(filepath.Join(dir, doctor.LastGoodDir), 0o700)
	os.WriteFile(filepath.Join(dir, doctor.LastGoodDir, "mcp.json"), []byte(plain), 0o600)
	b := filepath.Join(dir, doctor.BackupDir, "20261219-000000.000")
	os.MkdirAll(b, 0o700)
	os.WriteFile(filepath.Join(b, "mcp.json"), []byte(plain), 0o600)

	if err := moveSecretsOut(ks, dir); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(dir, "mcp.json"), filepath.Join(dir, doctor.LastGoodDir, "mcp.json"), filepath.Join(b, "mcp.json")} {
		data, _ := os.ReadFile(p)
		if strings.Contains(string(data), "t0ken") || strings.Contains(string(data), "ghp_x") {
			t.Errorf("%s still has a token:\n%s", p, data)
		}
		if !strings.Contains(string(data), "production") {
			t.Errorf("%s lost a plain value:\n%s", p, data)
		}
	}
	if v, _ := ks.Get("mcp-files-env-GITHUB_TOKEN"); v != "ghp_x" {
		t.Errorf("env token = %q", v)
	}
	cfg, _ := mcphost.LoadConfig(filepath.Join(dir, "mcp.json"))
	r, bad := resolveConfig(ks, cfg)
	if len(bad) != 0 || r.MCPServers["github"].Headers["Authorization"] != "Bearer t0ken" {
		t.Errorf("resolve: %v %v", r.MCPServers["github"], bad)
	}
	// Running it again changes nothing.
	if err := moveSecretsOut(ks, dir); err != nil {
		t.Fatal(err)
	}
	// Without a working keychain, mcp.json stays as it was.
	dir2 := t.TempDir()
	os.WriteFile(filepath.Join(dir2, "mcp.json"), []byte(plain), 0o600)
	if err := moveSecretsOut(&secrets.Mem{FailWith: os.ErrPermission}, dir2); err == nil {
		t.Error("no error without a keychain")
	}
	if data, _ := os.ReadFile(filepath.Join(dir2, "mcp.json")); !strings.Contains(string(data), "t0ken") {
		t.Error("mcp.json changed although the keychain failed")
	}
}
