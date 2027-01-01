// Package childenv builds the environment for programs Gotong starts: MCP
// servers, watchers' commands, coding agents, git, previews. They get the
// server's own environment without Gotong's secrets, so a third-party
// program can't read them.
package childenv

import "strings"

// secret reports whether the variable named k (upper case) is one of
// Gotong's own: its keys and every GOTONG_* setting (GOTONG_TOKEN is a
// device token for gotong-cli).
func secret(k string) bool {
	return k == "OPENROUTER_API_KEY" || k == "TAVILY_API_KEY" || strings.HasPrefix(k, "GOTONG_")
}

// Secret reports whether a variable is one of Gotong's secrets (any case).
func Secret(name string) bool { return secret(strings.ToUpper(name)) }

// Without returns parent ("KEY=value" entries, as from os.Environ) without
// Gotong's secrets and without the extra names given (any case).
func Without(parent []string, extra ...string) []string {
	drop := make(map[string]bool, len(extra))
	for _, e := range extra {
		drop[strings.ToUpper(e)] = true
	}
	out := make([]string, 0, len(parent))
	for _, kv := range parent {
		k, _, _ := strings.Cut(kv, "=")
		k = strings.ToUpper(k)
		if secret(k) || drop[k] {
			continue
		}
		out = append(out, kv)
	}
	return out
}
