package app

// MCP servers' secrets (an Authorization header, a GITHUB_TOKEN env value)
// live in the keychain, like the OpenRouter key: mcp.json keeps only
// SecretRef in their place. So the token is not in mcp.json, not in
// backups, exports or doctor's copies of mcp.json, and not sent to the
// apps (the form shows •••• and keeps the saved value unless you type a
// new one).
//
// Analogy: mcp.json is the address book; the keys to each door are in the
// safe, and the book only says "key in the safe".

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/doctor"
	"github.com/aslamabdurrohim/gotong/core/mcphost"
	"github.com/aslamabdurrohim/gotong/core/secrets"
)

// SecretRef stands for a value kept in the keychain.
const SecretRef = "${keychain}"

// secretWords: a header or env name with one of these holds a secret.
var secretWords = []string{"auth", "token", "key", "secret", "password", "passwd", "cookie", "credential", "session"}

// IsSecretName says whether a header or env variable name holds a secret
// (Authorization, X-API-Key, GITHUB_PERSONAL_ACCESS_TOKEN…).
func IsSecretName(name string) bool {
	n := strings.ToLower(name)
	for _, w := range secretWords {
		if strings.Contains(n, w) {
			return true
		}
	}
	return false
}

func secretKey(server, kind, field string) string {
	if kind == "header" {
		field = strings.ToLower(field) // header names ignore case
	}
	return "mcp-" + server + "-" + kind + "-" + field
}

// storeSecrets moves sc's secret values into the keychain and puts
// SecretRef in their place. A SecretRef value keeps the saved secret (it
// must exist). Secrets that old had and sc no longer has are deleted.
func storeSecrets(ks secrets.Store, server string, sc *mcphost.ServerConfig, old mcphost.ServerConfig) error {
	for _, part := range []struct {
		kind     string
		now, was map[string]string
	}{{"header", sc.Headers, old.Headers}, {"env", sc.Env, old.Env}} {
		for k, v := range part.now {
			if !IsSecretName(k) {
				if v == SecretRef {
					return fmt.Errorf("%s %s: type its value", part.kind, k)
				}
				continue
			}
			key := secretKey(server, part.kind, k)
			if v == SecretRef {
				if _, err := ks.Get(key); err != nil {
					return fmt.Errorf("%s %s: its saved value is missing; type it again", part.kind, k)
				}
				continue
			}
			if err := ks.Set(key, v); err != nil {
				return fmt.Errorf("%s %s: could not save it in the keychain: %v", part.kind, k, err)
			}
			part.now[k] = SecretRef
		}
		for k := range part.was {
			if _, still := part.now[k]; !still && IsSecretName(k) {
				_ = ks.Delete(secretKey(server, part.kind, k))
			}
		}
	}
	return nil
}

// deleteSecrets removes a deleted server's secrets.
func deleteSecrets(ks secrets.Store, server string, sc mcphost.ServerConfig) {
	for k := range sc.Headers {
		if IsSecretName(k) {
			_ = ks.Delete(secretKey(server, "header", k))
		}
	}
	for k := range sc.Env {
		if IsSecretName(k) {
			_ = ks.Delete(secretKey(server, "env", k))
		}
	}
}

// resolveSecrets returns sc ready to connect: SecretRef values taken from the
// keychain, and an OAuth server's saved sign-in attached. The config on disk
// is not changed.
func resolveSecrets(ks secrets.Store, server string, sc mcphost.ServerConfig) (mcphost.ServerConfig, error) {
	r, err := resolveHeaderSecrets(ks, server, sc)
	if err != nil || !sc.OAuth {
		return r, err
	}
	h, err := savedOAuthHandler(ks, server, sc)
	if err != nil {
		return sc, err
	}
	r.OAuthHandler = h
	return r, nil
}

// resolveHeaderSecrets fills in the headers' and env values' secrets.
func resolveHeaderSecrets(ks secrets.Store, server string, sc mcphost.ServerConfig) (mcphost.ServerConfig, error) {
	fill := func(kind string, m map[string]string) (map[string]string, error) {
		if m == nil {
			return nil, nil
		}
		out := make(map[string]string, len(m))
		for k, v := range m {
			if v == SecretRef {
				s, err := ks.Get(secretKey(server, kind, k))
				if err != nil {
					return nil, fmt.Errorf("MCP server %s: the saved value of %s %s is missing (maybe the server came from a backup). Open Tools → %s and type it again", server, kind, k, server)
				}
				v = s
			}
			out[k] = v
		}
		return out, nil
	}
	var err error
	if sc.Headers, err = fill("header", sc.Headers); err != nil {
		return sc, err
	}
	if sc.Env, err = fill("env", sc.Env); err != nil {
		return sc, err
	}
	return sc, nil
}

// resolveConfig resolves every server. A server whose secret is missing is
// left off (Disabled) and its error returned by name.
func resolveConfig(ks secrets.Store, cfg mcphost.Config) (mcphost.Config, map[string]error) {
	out := mcphost.Config{MCPServers: map[string]mcphost.ServerConfig{}}
	bad := map[string]error{}
	for name, sc := range cfg.MCPServers {
		r, err := resolveSecrets(ks, name, sc)
		if err != nil {
			bad[name] = err
			r = sc
			r.Disabled = true
		}
		out.MCPServers[name] = r
	}
	return out, bad
}

// moveSecretsOut runs at start: plain secrets in mcp.json (from before,
// or written by hand) go to the keychain, and the copies doctor keeps
// (last-good, doctor-backups) lose theirs too. If the keychain doesn't
// work, mcp.json stays as it is.
func moveSecretsOut(ks secrets.Store, dir string) error {
	path := filepath.Join(dir, "mcp.json")
	cfg, err := mcphost.LoadConfig(path)
	if err != nil {
		return err
	}
	changed := false
	for name, sc := range cfg.MCPServers {
		if !hasPlainSecret(sc) {
			continue
		}
		if err := storeSecrets(ks, name, &sc, sc); err != nil {
			return fmt.Errorf("MCP server %s: %v", name, err)
		}
		cfg.MCPServers[name] = sc
		changed = true
	}
	if changed {
		if err := mcphost.SaveConfig(path, cfg); err != nil {
			return err
		}
		log.Printf("moved MCP servers' secrets from mcp.json to the keychain")
	}
	// doctor's copies: same placeholders, so an undo still finds the secret.
	copies, _ := filepath.Glob(filepath.Join(dir, doctor.BackupDir, "*", "mcp.json"))
	copies = append(copies, filepath.Join(dir, doctor.LastGoodDir, "mcp.json"))
	for _, p := range copies {
		c, err := mcphost.LoadConfig(p)
		if err != nil {
			continue
		}
		dirty := false
		for name, sc := range c.MCPServers {
			if hasPlainSecret(sc) {
				blankSecrets(&sc)
				c.MCPServers[name] = sc
				dirty = true
			}
		}
		if dirty {
			if err := mcphost.SaveConfig(p, c); err != nil && !errors.Is(err, os.ErrNotExist) {
				log.Printf("warning: could not remove secrets from %s: %v", p, err)
			}
		}
	}
	return nil
}

func hasPlainSecret(sc mcphost.ServerConfig) bool {
	for _, m := range []map[string]string{sc.Headers, sc.Env} {
		for k, v := range m {
			if IsSecretName(k) && v != SecretRef {
				return true
			}
		}
	}
	return false
}

func blankSecrets(sc *mcphost.ServerConfig) {
	for _, m := range []map[string]string{sc.Headers, sc.Env} {
		for k := range m {
			if IsSecretName(k) {
				m[k] = SecretRef
			}
		}
	}
}

// MissingMCPSecrets lists the headers and env values of a server whose
// saved secret is not in the keychain (after a restore on a new machine).
func MissingMCPSecrets(server string, sc mcphost.ServerConfig) []string {
	var out []string
	for _, part := range []struct {
		kind string
		m    map[string]string
	}{{"header", sc.Headers}, {"env", sc.Env}} {
		for k, v := range part.m {
			if v != SecretRef {
				continue
			}
			if _, err := Keychain.Get(secretKey(server, part.kind, k)); err != nil {
				out = append(out, k)
			}
		}
	}
	sort.Strings(out)
	return out
}
