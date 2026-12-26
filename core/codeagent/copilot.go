package codeagent

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Copilot is GitHub Copilot CLI (`copilot`), on the user's Copilot plan
// (signed in once with /login, or through the GitHub CLI's sign-in).
//
// Its rules are command-line flags:
//
//   - the job goes in on standard input, which runs one prompt and exits;
//   - --available-tools: the model sees only the file tools (view, create,
//     edit, grep, glob), plus the shell tools when the user allows
//     commands; no web fetch or search, no memory, no sub-agents, no MCP
//     tools (an MCP server's tools are not on the list);
//   - --allow-tool=write lets it edit files; Copilot keeps file access to
//     the working folder (--disallow-temp-dir also drops the temp folder);
//   - --deny-tool=url and memory always; shell too unless commands are
//     allowed; then --allow-tool=shell with --sandbox, so commands run in
//     Copilot's OS sandbox (only the working folder and developer tools);
//   - --disable-builtin-mcps: no GitHub MCP server acting with the sign-in.
//
// A folder's own Copilot settings (.github/copilot, hooks, agents) are
// used only in folders the user trusts, so Gotong refuses to run when
// Copilot trusts the task's folder.
var Copilot = Provider{
	ID: "copilot", Name: "Copilot CLI", Command: "copilot", ModelHint: "auto",
	Login: "run copilot once on the server and type /login (a GitHub account with Copilot)",
	args:  copilotArgs,
	parse: parseCopilot,
	// A token here would take over from the user's sign-in, and commands
	// would get it too.
	dropEnv: []string{"COPILOT_GITHUB_TOKEN", "GH_TOKEN", "GITHUB_TOKEN"},
}

// copilotFileTools are the tools Copilot may use; copilotShellTools are
// added when the user allows commands.
var (
	copilotFileTools  = []string{"view", "create", "edit", "grep", "glob"}
	copilotShellTools = []string{"bash", "read_bash", "write_bash", "stop_bash", "list_bash"}
)

// copilotHome is Copilot's folder ($COPILOT_HOME, or ~/.copilot).
func copilotHome() string {
	if h := strings.TrimSpace(os.Getenv("COPILOT_HOME")); h != "" {
		return h
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".copilot")
}

func copilotArgs(s Settings, dir string, _ []string, _ string) ([]string, error) {
	if p, ok := copilotTrusts(copilotHome(), dir); ok {
		return nil, fmt.Errorf("Copilot CLI trusts the folder %s, so it would use the task's own Copilot settings and hooks, which agents can write. "+
			"Remove it from trustedFolders in %s and try again", p, filepath.Join(copilotHome(), "config.json"))
	}
	tools := append([]string(nil), copilotFileTools...)
	if s.AllowShell {
		tools = append(tools, copilotShellTools...)
	}
	args := []string{
		"--output-format", "json",
		"--available-tools=" + strings.Join(tools, ","),
		"--allow-tool=write",
		"--deny-tool=url",
		"--deny-tool=memory",
		"--disable-builtin-mcps",
		"--disallow-temp-dir",
		"--no-ask-user",
		"--no-auto-update",
	}
	if s.AllowShell {
		args = append(args, "--allow-tool=shell", "--sandbox")
	} else {
		args = append(args, "--deny-tool=shell")
	}
	if s.Model != "" {
		args = append(args, "--model", s.Model)
	}
	return args, nil
}

// copilotTrusts reports a trusted folder (config.json's trustedFolders)
// that holds dir or is dir.
func copilotTrusts(home, dir string) (string, bool) {
	data, err := os.ReadFile(filepath.Join(home, "config.json"))
	if err != nil {
		return "", false
	}
	var cfg struct {
		TrustedFolders []string `json:"trustedFolders"`
	}
	if json.Unmarshal(data, &cfg) != nil {
		return "", false
	}
	for _, t := range cfg.TrustedFolders {
		for _, d := range []string{filepath.Clean(dir), realPath(dir)} {
			for _, p := range []string{filepath.Clean(t), realPath(t)} {
				if p != "" && filepath.IsAbs(p) && within(d, p) {
					return t, true
				}
			}
		}
	}
	return "", false
}

// copilotEvent is the part of a `copilot --output-format json` line we read.
type copilotEvent struct {
	Type     string `json:"type"`
	ExitCode *int   `json:"exitCode"`
	Data     struct {
		Content json.RawMessage `json:"content"`
		Success *bool           `json:"success"`
		Error   struct {
			Message string `json:"message"`
		} `json:"error"`
	} `json:"data"`
}

// copilotText reads a message's content: a string, or a list of strings
// or {"text": …} parts.
func copilotText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []json.RawMessage
	if json.Unmarshal(raw, &parts) != nil {
		return ""
	}
	var b strings.Builder
	for _, p := range parts {
		var t string
		if json.Unmarshal(p, &t) != nil {
			var obj struct {
				Text string `json:"text"`
			}
			json.Unmarshal(p, &obj)
			t = obj.Text
		}
		b.WriteString(t)
	}
	return b.String()
}

// parseCopilot reads Copilot's JSON lines: the last assistant message with
// text is the answer, each finished tool call is a step, and a result line
// with a nonzero exit code means it stopped without finishing.
func parseCopilot(out []byte) (Result, error) {
	var r Result
	seen := false
	for _, line := range bytes.Split(out, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 || line[0] != '{' {
			continue
		}
		var ev copilotEvent
		if json.Unmarshal(line, &ev) != nil {
			continue
		}
		seen = true
		switch ev.Type {
		case "assistant.message":
			if t := strings.TrimSpace(copilotText(ev.Data.Content)); t != "" {
				r.Answer = t
			}
		case "tool.execution_complete":
			r.Turns++
		case "result":
			if ev.ExitCode != nil && *ev.ExitCode != 0 {
				r.Failed = true
			}
		}
	}
	if !seen {
		return Result{}, errors.New("Copilot CLI's answer is not JSON lines")
	}
	return r, nil
}
