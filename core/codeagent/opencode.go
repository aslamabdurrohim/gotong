package codeagent

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// OpenCode is the OpenCode CLI (`opencode`), which runs on whatever model
// accounts the user signed in to with `opencode auth login`.
//
// OpenCode has no sandbox of its own on a local machine, so Gotong runs it
// files only, with rules checked against its source:
//
//   - `opencode run --standalone`: a private server for this job, so the
//     rules below apply (a background service would keep its own);
//   - OPENCODE_CONFIG_CONTENT, which loads above the user's and the
//     project's config files: deny everything, then allow reading, editing
//     and searching. OpenCode's last matching rule wins, and outside-folder
//     access (external_directory), commands, web and MCP tools stay denied.
//     The same rules go on the build agent, because a config file's agent
//     rules come after the general ones;
//   - OPENCODE_DISABLE_PROJECT_CONFIG: the task folder's own opencode.json
//     and plugins are not loaded (agents can write them);
//   - a headless run rejects anything that would ask.
var OpenCode = Provider{
	ID: "opencode", Name: "OpenCode", Command: "opencode", NoShell: true,
	ModelHint: "provider/model, as opencode models lists",
	Login:     "run opencode auth login once on the server and sign in to your model account",
	args:      opencodeArgs,
	parse:     parseOpenCode,
	dropEnv: []string{"OPENCODE_CONFIG", "OPENCODE_CONFIG_DIR", "OPENCODE_SERVER_URL",
		"OPENCODE_SERVER_PASSWORD", "OPENCODE_CONFIG_PROJECT_DISABLE"},
	setEnv: []string{
		"OPENCODE_DISABLE_PROJECT_CONFIG=1",
		"OPENCODE_DISABLE_AUTOUPDATE=1",
		"OPENCODE_CONFIG_CONTENT=" + opencodeConfig,
	},
}

// opencodeRules: deny everything, then allow the file tools. The last
// matching rule wins.
var opencodeRules = []map[string]string{
	{"action": "*", "resource": "*", "effect": "deny"},
	{"action": "read", "resource": "*", "effect": "allow"},
	{"action": "edit", "resource": "*", "effect": "allow"},
	{"action": "glob", "resource": "*", "effect": "allow"},
	{"action": "grep", "resource": "*", "effect": "allow"},
	{"action": "list", "resource": "*", "effect": "allow"},
	{"action": "external_directory", "resource": "*", "effect": "deny"},
}

var opencodeConfig = func() string {
	b, err := json.Marshal(map[string]any{
		"$schema":       "https://opencode.ai/config.json",
		"permissions":   opencodeRules,
		"agents":        map[string]any{"build": map[string]any{"permissions": opencodeRules}},
		"default_agent": "build",
		"share":         "disabled",
		"update":        "disable",
		"automations":   false,
	})
	if err != nil {
		panic(err)
	}
	return string(b)
}()

// opencodeWorkspaceFiles are a folder's own OpenCode files that can run
// programs. OPENCODE_DISABLE_PROJECT_CONFIG already skips them; Gotong
// refuses them too, in case an OpenCode version reads them anyway.
var opencodeWorkspaceFiles = []string{
	"opencode.json", "opencode.jsonc", ".opencode/opencode.json", ".opencode/opencode.jsonc",
	".opencode/plugin", ".opencode/plugins",
}

func opencodeArgs(s Settings, dir string, _ []string, job string) ([]string, error) {
	for _, f := range opencodeWorkspaceFiles {
		if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(f))); err == nil {
			return nil, fmt.Errorf("the task has its own OpenCode file %s, which can run programs; Gotong doesn't run OpenCode with it. Remove it from the task and try again", f)
		}
	}
	args := []string{"run", "--standalone", "--format", "json", "--archived", "--agent", "build"}
	if s.Model != "" {
		args = append(args, "--model", s.Model)
	}
	// The job is the message argument; one that starts with "-" would be
	// read as a flag, so it gets a word in front.
	if strings.HasPrefix(job, "-") {
		job = "Job: " + job
	}
	return append(args, job), nil
}

// parseOpenCode reads the JSON lines `opencode run --format json` prints:
// "text" parts carry new text (deltas), "tool_use" is one tool step, and
// "error" means the run failed. The answer is the last message's text.
func parseOpenCode(out []byte) (Result, error) {
	var r Result
	var last string
	texts := map[string]*strings.Builder{}
	seen := false
	var problem string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var ev struct {
			Type string `json:"type"`
			Part struct {
				MessageID string `json:"messageID"`
				Text      string `json:"text"`
			} `json:"part"`
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal([]byte(line), &ev) != nil || ev.Type == "" {
			continue
		}
		seen = true
		switch ev.Type {
		case "text":
			b := texts[ev.Part.MessageID]
			if b == nil {
				b = &strings.Builder{}
				texts[ev.Part.MessageID] = b
			}
			if ev.Part.MessageID != last && b.Len() > 0 {
				b.WriteString("\n\n") // a new text part of an earlier message
			}
			b.WriteString(ev.Part.Text)
			last = ev.Part.MessageID
		case "tool_use":
			r.Turns++
		case "error":
			problem = strings.TrimSpace(ev.Error.Message)
			if problem == "" {
				problem = "an error"
			}
		}
	}
	if !seen {
		return Result{}, errors.New("OpenCode's answer is not its JSON events")
	}
	if b := texts[last]; b != nil {
		r.Answer = strings.TrimSpace(b.String())
	}
	if problem != "" {
		r.Failed = true
		r.Answer = strings.TrimSpace(r.Answer + "\n\n(stopped: " + problem + ")")
	}
	return r, nil
}
