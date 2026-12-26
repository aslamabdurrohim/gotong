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

// Grok is xAI's Grok Build CLI (`grok`), which took over the Cursor CLI,
// signed in once with the user's account.
//
// Grok Build's source is public, so these rules are checked against it:
//
//   - `--sandbox strict`: the whole program and its commands can read only
//     the task's folder, system paths and ~/.grok, and write only the task's
//     folder, ~/.grok/sessions and temp folders (Landlock on Linux, Seatbelt
//     on macOS). Commands get no network on Linux; on macOS Grok Build does
//     not block their network, which Settings says;
//   - `--permission-mode bypassPermissions` so nothing waits for a click,
//     inside that sandbox;
//   - web, image and video tools removed, MCP tools denied; without the
//     shell choice the terminal tool is removed too;
//   - telemetry and trace upload off for the run;
//   - Gotong refuses a task folder Grok Build trusts (trust turns on a
//     folder's own hooks, MCP servers and plugins), and a task folder that
//     has such files, because agents can write them.
var Grok = Provider{
	ID: "grok", Name: "Grok Build", Command: "grok", ModelHint: "grok-build",
	Login:     "run grok login once on the server and sign in with your xAI account",
	ShellNote: "Commands run in Grok Build's strict sandbox: only the task's folder. On Linux they get no network; on macOS Grok Build does not block their network.",
	args:      grokArgs,
	parse:     parseGrok,
	// With a key set, Grok Build bills the API account, not the plan; with
	// folder trust off, a folder's own hooks would run.
	dropEnv: []string{"XAI_API_KEY", "GROK_API_KEY", "GROK_FOLDER_TRUST", "GROK_CONFIG"},
	setEnv:  []string{"GROK_TELEMETRY_ENABLED=false", "GROK_TELEMETRY_TRACE_UPLOAD=false"},
}

// grokHome is Grok Build's folder (GROK_HOME or ~/.grok).
func grokHome() string {
	if h := os.Getenv("GROK_HOME"); h != "" {
		return h
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".grok")
}

// grokWorkspaceFiles are a folder's own files that make Grok Build run
// programs (hooks, MCP and LSP servers, plugins) or change its rules.
var grokWorkspaceFiles = []string{
	".grok/config.toml", ".grok/hooks", ".grok/plugins", ".grok/lsp.json", ".grok/sandbox.toml",
	".claude/settings.json", ".claude/settings.local.json", ".mcp.json",
	".cursor/hooks.json", ".cursor/mcp.json",
}

// grokNoTools are tools a Gotong job never needs: they reach the internet
// or make media on the account.
var grokNoTools = []string{"web_search", "web_fetch", "image_gen", "image_edit", "video_gen", "image_to_video"}

func grokArgs(s Settings, dir string, _ []string, job string) ([]string, error) {
	home := grokHome()
	if err := grokCheck(home, dir); err != nil {
		return nil, err
	}
	for _, f := range grokWorkspaceFiles {
		if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(f))); err == nil {
			return nil, fmt.Errorf("the task has its own %s, which can make Grok Build run programs or change its rules; Gotong doesn't run Grok Build with it. Remove it from the task and try again", f)
		}
	}
	off := append([]string{}, grokNoTools...)
	if !s.AllowShell {
		off = append(off, "run_terminal_cmd")
	}
	// No --tools allowlist: Grok Build keeps every tool when an allowlist
	// names one it doesn't know, so the denylist is the safe way.
	args := []string{
		"--output-format", "json", "--no-auto-update",
		"--sandbox", "strict", "--permission-mode", "bypassPermissions",
		"--disallowed-tools", strings.Join(off, ","),
		"--deny", "MCPTool", "--deny", "WebFetch",
		"--cwd", dir,
	}
	if s.Model != "" {
		args = append(args, "--model", s.Model)
	}
	// The job goes in the flag's own argument, so text that starts with "-"
	// can't be read as another flag.
	return append(args, "--single="+job), nil
}

var grokTrustOff = regexp.MustCompile(`(?m)^\s*\[folder_trust\][^\[]*?^\s*enabled\s*=\s*false`)

// grokCheck refuses settings that would turn on the task folder's own files.
func grokCheck(home, dir string) error {
	if home == "" {
		return nil
	}
	if b, err := os.ReadFile(filepath.Join(home, "config.toml")); err == nil && grokTrustOff.Match(b) {
		return fmt.Errorf("Grok Build has folder trust turned off ([folder_trust] enabled = false in %s), so it would run a task's own hooks and MCP servers, which agents can write. Turn it back on and try again", filepath.Join(home, "config.toml"))
	}
	path := filepath.Join(home, "trusted_folders.toml")
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("Grok Build: could not read %s: %w", path, err)
	}
	for _, m := range quoted.FindAllStringSubmatch(string(b), -1) {
		t := m[1]
		if !filepath.IsAbs(t) {
			continue
		}
		for _, d := range []string{filepath.Clean(dir), realPath(dir)} {
			for _, p := range []string{filepath.Clean(t), realPath(t)} {
				if p != "" && d != "" && within(d, p) {
					return fmt.Errorf("Grok Build trusts the folder %s, so it would run the task's own hooks and MCP servers, which agents can write. Remove it from %s (or run /hooks-untrust there) and try again", t, path)
				}
			}
		}
	}
	return nil
}

// quoted finds TOML strings (basic or literal) on one line.
var quoted = regexp.MustCompile(`["']([^"'\n]*)["']`)

// parseGrok reads the JSON object `grok --output-format json` prints at the
// end (or its error object).
func parseGrok(out []byte) (Result, error) {
	text := strings.TrimSpace(string(out))
	if i := strings.LastIndex(text, "\n{"); i >= 0 {
		text = strings.TrimSpace(text[i:])
	}
	var v struct {
		Type       string `json:"type"`
		Message    string `json:"message"`
		Text       string `json:"text"`
		StopReason string `json:"stopReason"`
		NumTurns   int    `json:"num_turns"`
	}
	if err := json.Unmarshal([]byte(text), &v); err != nil || (v.Type != "error" && v.StopReason == "" && v.Text == "") {
		return Result{}, errors.New("Grok Build's answer is not its JSON result")
	}
	if v.Type == "error" {
		return Result{Answer: "(stopped: " + strings.TrimSpace(v.Message) + ")", Failed: true}, nil
	}
	r := Result{Answer: strings.TrimSpace(v.Text), Turns: v.NumTurns}
	if v.StopReason != "" && v.StopReason != "end_turn" {
		r.Failed = true
		r.Answer = strings.TrimSpace(r.Answer + "\n\n(stopped: " + v.StopReason + ")")
	}
	return r, nil
}
