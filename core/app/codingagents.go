package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/aslamabdurrohim/gotong/core/codeagent"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// CodingAgentStatus is one coding agent in Settings → Projects (other than
// Claude Code, which keeps ClaudeCodeStatus): what it is, its settings and,
// when it is on, the program's version or why it can't run.
type CodingAgentStatus struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Sandboxed bool   `json:"sandboxed"` // commands always run, in its own sandbox
	NoShell   bool   `json:"noShell"`   // files only: it runs no commands
	ModelHint string `json:"modelHint"`
	ShellNote string `json:"shellNote,omitempty"`
	Login     string `json:"login"`
	codeagent.Settings
	Version string `json:"version,omitempty"`
	Problem string `json:"problem,omitempty"`
}

// codingAgent returns the saved settings of provider id (off when none).
func (a *App) codingAgent(id string) codeagent.Settings {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	return a.settings.CodingAgents[id]
}

func (a *App) codingStatus(ctx context.Context, p codeagent.Provider, s codeagent.Settings) CodingAgentStatus {
	if s.Command == "" {
		s.Command = p.Command
	}
	if n, err := s.Normal(); err == nil {
		s = n
	}
	if p.Sandboxed || p.NoShell {
		s.AllowShell = false // not a choice: its sandbox decides, or it runs no commands
	}
	st := CodingAgentStatus{ID: p.ID, Name: p.Name, Sandboxed: p.Sandboxed, NoShell: p.NoShell, ModelHint: p.ModelHint, ShellNote: p.ShellNote, Login: p.Login, Settings: s}
	if s.Enabled {
		if v, err := p.Version(ctx, s.Command); err != nil {
			st.Problem = err.Error()
		} else {
			st.Version = v
		}
	}
	return st
}

// CodingAgents lists the coding agents other than Claude Code, with their
// settings, and checks the programs that are on.
func (a *App) CodingAgents(ctx context.Context) []CodingAgentStatus {
	var out []CodingAgentStatus
	for _, p := range codeagent.Providers() {
		out = append(out, a.codingStatus(ctx, p, a.codingAgent(p.ID)))
	}
	return out
}

// SetCodingAgent saves one coding agent's settings. Turning it on checks
// that the program runs (--version) on the server.
func (a *App) SetCodingAgent(ctx context.Context, id string, s codeagent.Settings) (CodingAgentStatus, error) {
	p, ok := codeagent.ProviderByID(id)
	if !ok {
		return CodingAgentStatus{}, fmt.Errorf("%w %q", codeagent.ErrUnknownProvider, id)
	}
	if s.Command == "" {
		s.Command = p.Command
	}
	s, err := s.Normal()
	if err != nil {
		return a.codingStatus(ctx, p, a.codingAgent(id)), err
	}
	if p.Sandboxed || p.NoShell {
		s.AllowShell = false
	}
	st := a.codingStatus(ctx, p, s)
	if s.Enabled && st.Problem != "" {
		return a.codingStatus(ctx, p, a.codingAgent(id)), errors.New(st.Problem)
	}
	a.settingsMu.Lock()
	if fresh, err := config.LoadSettings(a.dir); err == nil {
		a.settings = fresh
	}
	if a.settings.CodingAgents == nil {
		a.settings.CodingAgents = map[string]codeagent.Settings{}
	}
	a.settings.CodingAgents[id] = s
	err = config.SaveSettings(a.dir, a.settings)
	a.settingsMu.Unlock()
	return st, err
}

// addCodingAgentTools adds one tool per provider (codex, …), like
// claude_code, offered in project threads while that provider is on.
func addCodingAgentTools(h *tools.FuncHost, svc func() *service.Service, settings func(id string) codeagent.Settings, dataDir string) {
	for _, p := range codeagent.Providers() {
		p := p
		addCodingTool(h, svc, p, func() codeagent.Settings { return settings(p.ID) }, dataDir, codingToolDescription(p))
	}
}

func codingToolDescription(p codeagent.Provider) string {
	how := "it reads and edits the task's files (it runs commands only if the user allowed that)"
	if p.NoShell {
		how = "it only reads and edits the task's files; it runs no commands, so run the checks yourself afterwards"
	}
	if p.Sandboxed {
		how = "it reads and edits the task's files and runs commands in its own sandbox (no network, writes only in the task's folder)"
	}
	return fmt.Sprintf("Hand a coding job to %s, a coding agent on the user's own subscription, which works in this task's folder "+
		"on its own and comes back with a short report. Use it for changes that touch several files or need careful work; "+
		"for a one-line fix, edit_file is quicker. Give the whole job in one message: what to change, why, which files if you "+
		"know them, and how to check it. %s; its changes join this task's diff like yours. It can take several minutes. "+
		"Afterwards look at task_diff and run the checks yourself.", p.Name, capitalize(how))
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return string(s[0]-32) + s[1:]
}
