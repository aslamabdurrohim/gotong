package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/codeagent"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/project"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// ClaudeCodeTool is the tool that hands a coding job to Claude Code.
const ClaudeCodeTool = "claude_code"

// ClaudeCodeStatus is Settings → Projects → Claude Code: the settings and,
// when it is on, the program's version (or why it can't run).
type ClaudeCodeStatus struct {
	codeagent.Settings
	Version string `json:"version,omitempty"`
	Problem string `json:"problem,omitempty"`
}

// claudeCode returns the saved settings (off when none are saved).
func (a *App) claudeCode() codeagent.Settings {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	if a.settings.ClaudeCode == nil {
		return codeagent.Settings{}
	}
	return *a.settings.ClaudeCode
}

// ClaudeCode returns the Claude Code settings, and checks the program when
// it is on.
func (a *App) ClaudeCode(ctx context.Context) ClaudeCodeStatus {
	s, _ := a.claudeCode().Normal()
	st := ClaudeCodeStatus{Settings: s}
	if s.Enabled {
		st.Version, st.Problem = checkClaude(ctx, s.Command)
	}
	return st
}

func checkClaude(ctx context.Context, command string) (string, string) {
	v, err := codeagent.Version(ctx, command)
	if err != nil {
		return "", err.Error()
	}
	return v, ""
}

// SetClaudeCode saves the Claude Code settings. Turning it on checks that
// the program runs (claude --version) on the server.
func (a *App) SetClaudeCode(ctx context.Context, s codeagent.Settings) (ClaudeCodeStatus, error) {
	s, err := s.Normal()
	if err != nil {
		return a.ClaudeCode(ctx), err
	}
	st := ClaudeCodeStatus{Settings: s}
	if s.Enabled {
		st.Version, st.Problem = checkClaude(ctx, s.Command)
		if st.Problem != "" {
			return a.ClaudeCode(ctx), errors.New(st.Problem)
		}
	}
	a.settingsMu.Lock()
	if fresh, err := config.LoadSettings(a.dir); err == nil {
		a.settings = fresh
	}
	a.settings.ClaudeCode = &s
	err = config.SaveSettings(a.dir, a.settings)
	a.settingsMu.Unlock()
	return st, err
}

// addClaudeCodeTool adds claude_code: an agent in a coding task gives a job
// to Claude Code, which works in the task's own folder. Offered only in
// project threads and only while Claude Code is on.
// dataDir is Gotong's data folder; Claude Code may never read or change it
// (it holds secrets.json and the database).
func addClaudeCodeTool(h *tools.FuncHost, svc func() *service.Service, settings func() codeagent.Settings, dataDir string) {
	addCodingTool(h, svc, codeagent.Claude, settings, dataDir,
		"Hand a coding job to Claude Code, a strong coding agent, which works in this task's folder on its own "+
			"and comes back with a short report. Use it for changes that touch several files or need careful work; "+
			"for a one-line fix, edit_file is quicker. Give the whole job in one message: what to change, why, "+
			"which files if you know them, and how to check it. Claude Code reads and edits the task's files"+
			" (it runs commands only if the user allowed that); its changes join this task's diff like yours. "+
			"It can take several minutes. Afterwards look at task_diff and run the checks yourself.")
}

// addCodingTool adds the tool that hands a job to provider p, offered in
// project threads while p is on in Settings → Projects.
func addCodingTool(h *tools.FuncHost, svc func() *service.Service, p codeagent.Provider, settings func() codeagent.Settings, dataDir, description string) {
	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name:        p.ToolName(),
			Description: description,
			InputSchema: json.RawMessage(`{"type":"object","properties":{` +
				`"job":{"type":"string","description":"the whole coding job for ` + p.Name + `, in plain words"}},"required":["job"]}`),
			// The runner's 60-second limit would stop it; Run keeps to the
			// user's own time limit (at most an hour).
			Timeout: time.Duration(codeagent.MaxMinutes)*time.Minute + time.Minute,
		},
		Available: func(ctx context.Context) bool {
			if agent.TurnFrom(ctx) == nil {
				return true // lists for the Tools screen and tool rules show it
			}
			s := svc()
			return s != nil && s.InProject(ctx) && settings().Enabled
		},
		Fn: func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct{ Job string }
			if len(args) > 0 {
				if err := json.Unmarshal(args, &in); err != nil {
					return "", err
				}
			}
			cs := settings()
			s := svc()
			if s == nil {
				return "", errors.New("not ready")
			}
			if !cs.Enabled {
				_, err := p.Run(ctx, cs, "", "") // the "turned off" error
				return "", err
			}
			w, err := s.TaskWorkspace(ctx, true)
			if err != nil {
				return "", err
			}
			r, err := p.Run(ctx, cs, w.Dir, in.Job, dataDir)
			files := changedFiles(ctx, w)
			if err != nil {
				if files != "" {
					return "", fmt.Errorf("%v\n%s", err, files)
				}
				return "", err
			}
			return codingReport(p.Name, r, files), nil
		},
	})
}

// changedFiles lists what the task has changed and not kept yet.
func changedFiles(ctx context.Context, w service.Workspace) string {
	c, err := project.ReadChanges(ctx, w.Dir, w.Project.Base)
	if err != nil || len(c.Files) == 0 {
		return "No files changed in this task yet."
	}
	var b strings.Builder
	b.WriteString("Files changed in this task (not kept yet):")
	for _, f := range c.Files {
		if f.Binary {
			fmt.Fprintf(&b, "\n  %s (binary)", f.Path)
		} else {
			fmt.Fprintf(&b, "\n  %s +%d -%d", f.Path, f.Added, f.Removed)
		}
	}
	if len(c.Conflicts) > 0 {
		fmt.Fprintf(&b, "\nMerge conflicts: %s", strings.Join(c.Conflicts, ", "))
	}
	return b.String()
}

func codingReport(name string, r codeagent.Result, files string) string {
	var b strings.Builder
	state := "finished"
	if r.Failed {
		state = "stopped without finishing"
	}
	steps := ""
	switch {
	case r.Turns == 1:
		steps = " (1 step)"
	case r.Turns > 1:
		steps = fmt.Sprintf(" (%d steps)", r.Turns)
	}
	fmt.Fprintf(&b, "%s %s after %s%s.\n\nIts report:\n%s\n\n%s\n\n",
		name, state, r.Elapsed.Round(time.Second), steps, r.Answer, files)
	b.WriteString("Check the changes with task_diff and run the checks before you tell the user it works.")
	return b.String()
}
