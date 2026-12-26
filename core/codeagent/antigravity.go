package codeagent

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Antigravity is Google's Antigravity CLI (`agy`), the successor of Gemini
// CLI for personal Google plans, signed in once with a Google account.
//
// Antigravity keeps most of its safety settings in the user's own
// ~/.gemini/antigravity-cli/settings.json, with few per-run flags, and it
// is closed source, so Gotong runs it in the narrowest way it can check:
//
//   - `--mode accept-edits`: edits in the task's folder go ahead; commands,
//     files outside the folder and web pages would need approval, and a
//     headless run refuses what needs approval (files only, no shell
//     choice);
//   - `--sandbox`: a command the user's own rules allow runs in Antigravity's
//     terminal sandbox (the folder only, no network);
//   - Gotong refuses to run when the user's settings would loosen that
//     (outside-folder access on, "always proceed", wildcard or unsandboxed
//     allow rules, the task's folder trusted), or when the task's folder has
//     its own hooks, MCP servers or plugins, which agents can write.
var Antigravity = Provider{
	ID: "antigravity", Name: "Antigravity CLI", Command: "agy", NoShell: true, ModelHint: "a name from agy models",
	Login: "run agy once on the server and sign in with your Google account",
	args:  antigravityArgs,
	parse: parseAntigravity,
	// With a key set, Antigravity uses the Gemini API (billed per use), not
	// the user's Google plan.
	dropEnv: []string{"GEMINI_API_KEY", "GOOGLE_API_KEY", "AGY_ADC_AUTH"},
}

// antigravitySettings is Antigravity's settings file.
func antigravitySettings() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
}

// antigravityWorkspaceFiles are a folder's own Antigravity files that can
// run programs (hooks, MCP servers, plugins).
var antigravityWorkspaceFiles = []string{
	".agents/hooks.json", ".agent/hooks.json",
	".agents/mcp_config.json", ".agent/mcp_config.json", ".agents/mcp.json", ".agent/mcp.json",
	".agents/plugins.json", ".agent/plugins.json",
	".gemini/settings.json",
}

func antigravityArgs(s Settings, dir string, _ []string, job string) ([]string, error) {
	if err := antigravityCheck(antigravitySettings(), dir); err != nil {
		return nil, err
	}
	for _, f := range antigravityWorkspaceFiles {
		if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(f))); err == nil {
			return nil, fmt.Errorf("the task has its own Antigravity file %s, which can run programs; Gotong doesn't run Antigravity CLI with it. Remove it from the task and try again", f)
		}
	}
	args := []string{"--mode", "accept-edits", "--sandbox", "--output-format", "json"}
	if s.Model != "" {
		args = append(args, "--model", s.Model)
	}
	// The job goes in the flag's own argument, so text that starts with "-"
	// can't be read as another flag.
	return append(args, "--prompt="+job), nil
}

// riskyAllow matches allow rules that would let Antigravity reach past the
// task's folder: any wildcard file or command rule, any rule that runs a
// command outside the sandbox.
var riskyAllow = regexp.MustCompile(`^\s*(unsandboxed\(|(read_file|write_file|command|read_url)\(\s*(\*|/)\s*\))`)

// antigravityCheck refuses settings that would loosen Gotong's rules.
func antigravityCheck(path, dir string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil // the defaults keep it in the folder
	}
	if err != nil {
		return fmt.Errorf("Antigravity CLI: could not read %s: %w", path, err)
	}
	var st struct {
		AllowNonWorkspaceAccess *bool    `json:"allowNonWorkspaceAccess"`
		ToolPermission          string   `json:"toolPermission"`
		TrustedWorkspaces       []string `json:"trustedWorkspaces"`
		Permissions             struct {
			Allow []string `json:"allow"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(stripJSONComments(data), &st); err != nil {
		return fmt.Errorf("Antigravity CLI: could not read %s (%v), so Gotong can't check it is safe; fix the file and try again", path, err)
	}
	fix := " in " + path + ", so Gotong doesn't run it for tasks. Change that and try again"
	switch {
	case st.AllowNonWorkspaceAccess != nil && *st.AllowNonWorkspaceAccess:
		return errors.New("Antigravity CLI may read and write files outside the task (allowNonWorkspaceAccess is on)" + fix)
	case st.ToolPermission == "always-proceed":
		return errors.New("Antigravity CLI runs every tool without asking (toolPermission is always-proceed)" + fix)
	}
	for _, r := range st.Permissions.Allow {
		if riskyAllow.MatchString(r) {
			return fmt.Errorf("Antigravity CLI has the allow rule %q, which reaches past the task's folder or its sandbox%s", r, fix)
		}
	}
	for _, t := range st.TrustedWorkspaces {
		for _, d := range []string{filepath.Clean(dir), realPath(dir)} {
			for _, p := range []string{filepath.Clean(t), realPath(t)} {
				if p != "" && filepath.IsAbs(p) && within(d, p) {
					return fmt.Errorf("Antigravity CLI trusts the folder %s, so it would use the task's own Antigravity settings, which agents can write. Remove it from trustedWorkspaces in %s and try again", t, path)
				}
			}
		}
	}
	return nil
}

// stripJSONComments removes // and /* */ comments outside strings
// (Antigravity accepts them in its settings file).
func stripJSONComments(b []byte) []byte {
	var out []byte
	inStr, esc := false, false
	for i := 0; i < len(b); i++ {
		c := b[i]
		if inStr {
			out = append(out, c)
			switch {
			case esc:
				esc = false
			case c == '\\':
				esc = true
			case c == '"':
				inStr = false
			}
			continue
		}
		switch {
		case c == '"':
			inStr = true
			out = append(out, c)
		case c == '/' && i+1 < len(b) && b[i+1] == '/':
			for i < len(b) && b[i] != '\n' {
				i++
			}
			if i < len(b) {
				out = append(out, '\n')
			}
		case c == '/' && i+1 < len(b) && b[i+1] == '*':
			i += 2
			for i+1 < len(b) && !(b[i] == '*' && b[i+1] == '/') {
				i++
			}
			i++
		default:
			out = append(out, c)
		}
	}
	return out
}

// parseAntigravity reads the JSON envelope `agy --output-format json` prints
// when the run ends.
func parseAntigravity(out []byte) (Result, error) {
	start := strings.LastIndex(string(out), "\n{")
	text := strings.TrimSpace(string(out))
	if start >= 0 {
		text = strings.TrimSpace(string(out[start:]))
	}
	var env struct {
		Status   string          `json:"status"`
		Response string          `json:"response"`
		Error    json.RawMessage `json:"error"`
		NumTurns int             `json:"num_turns"`
	}
	if err := json.Unmarshal([]byte(text), &env); err != nil || env.Status == "" {
		return Result{}, errors.New("Antigravity CLI's answer is not its JSON result")
	}
	r := Result{Answer: strings.TrimSpace(env.Response), Turns: env.NumTurns, Failed: !strings.EqualFold(env.Status, "SUCCESS")}
	if r.Failed {
		problem := env.Status
		var msg string
		var obj struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(env.Error, &msg) == nil && msg != "" {
			problem = msg
		} else if json.Unmarshal(env.Error, &obj) == nil && obj.Message != "" {
			problem = obj.Message
		}
		if r.Answer == "" {
			r.Answer = "(stopped: " + problem + ")"
		} else {
			r.Answer += "\n\n(stopped: " + problem + ")"
		}
	}
	return r, nil
}
