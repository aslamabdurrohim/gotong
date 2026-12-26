package backend

import (
	"context"

	"github.com/aslamabdurrohim/gotong/core/app"
	"github.com/aslamabdurrohim/gotong/core/codeagent"

	"github.com/aslamabdurrohim/gotong/core/project"
	"github.com/aslamabdurrohim/gotong/core/service"
)

// ---- projects and coding tasks ----

// Projects lists the projects (git folders agents work on).
func (c *Backend) Projects() ([]project.Project, error) {
	a, err := c.appCore()
	if err != nil {
		return nil, err
	}
	return a.Projects(), nil
}

// SaveProject adds a project, or changes the one called oldName.
func (c *Backend) SaveProject(p project.Project, oldName string) ([]project.Project, error) {
	a, err := c.appCore()
	if err != nil {
		return nil, err
	}
	return a.SaveProject(context.Background(), p, oldName)
}

// ClaudeCode returns the Claude Code settings (coding tasks can hand jobs
// to claude -p) and checks the program when it is on.
func (c *Backend) ClaudeCode() (app.ClaudeCodeStatus, error) {
	a, err := c.appCore()
	if err != nil {
		return app.ClaudeCodeStatus{}, err
	}
	return a.ClaudeCode(context.Background()), nil
}

// SetClaudeCode saves the Claude Code settings.
func (c *Backend) SetClaudeCode(s codeagent.Settings) (app.ClaudeCodeStatus, error) {
	a, err := c.appCore()
	if err != nil {
		return app.ClaudeCodeStatus{}, err
	}
	return a.SetClaudeCode(context.Background(), s)
}

// DeleteProject removes a project (its folder stays).
func (c *Backend) DeleteProject(name string) ([]project.Project, error) {
	a, err := c.appCore()
	if err != nil {
		return nil, err
	}
	return a.DeleteProject(name)
}

// SetChannelProject links a channel to a project ("" unlinks).
func (c *Backend) SetChannelProject(channelID, name string) (service.Channel, error) {
	s, err := c.svc()
	if err != nil {
		return service.Channel{}, err
	}
	return s.SetChannelProject(channelID, name)
}

// Task returns a thread's coding task with its changes.
func (c *Backend) Task(rootID string) (service.TaskView, error) {
	s, err := c.svc()
	if err != nil {
		return service.TaskView{}, err
	}
	return s.TaskInfo(rootID)
}

// KeepTask commits the task's changes on its branch.
func (c *Backend) KeepTask(rootID string) (service.TaskView, error) {
	s, err := c.svc()
	if err != nil {
		return service.TaskView{}, err
	}
	return s.KeepTask(rootID)
}

// UndoTask throws away the changes that are not kept.
func (c *Backend) UndoTask(rootID string) (service.TaskView, error) {
	s, err := c.svc()
	if err != nil {
		return service.TaskView{}, err
	}
	return s.UndoTask(rootID)
}

// MergeTask merges the task into the project's base branch.
func (c *Backend) MergeTask(rootID string) (service.TaskView, error) {
	s, err := c.svc()
	if err != nil {
		return service.TaskView{}, err
	}
	return s.MergeTask(rootID)
}

// PushResult is PushTask's answer: the task and git's output.
type PushResult struct {
	Task   service.TaskView `json:"task"`
	Output string           `json:"output"`
}

// PushTask pushes the task's branch to origin.
func (c *Backend) PushTask(rootID string) (PushResult, error) {
	s, err := c.svc()
	if err != nil {
		return PushResult{}, err
	}
	v, out, err := s.PushTask(rootID)
	return PushResult{Task: v, Output: out}, err
}

// CloseTask throws the task away (worktree and branch removed).
func (c *Backend) CloseTask(rootID string) (service.TaskView, error) {
	s, err := c.svc()
	if err != nil {
		return service.TaskView{}, err
	}
	return s.CloseTask(rootID)
}

// CodingAgents lists the coding agents other than Claude Code (Codex, …)
// with their settings, and checks the programs that are on.
func (c *Backend) CodingAgents() ([]app.CodingAgentStatus, error) {
	a, err := c.appCore()
	if err != nil {
		return nil, err
	}
	return a.CodingAgents(context.Background()), nil
}

// SetCodingAgent saves one coding agent's settings ("codex", …).
func (c *Backend) SetCodingAgent(id string, s codeagent.Settings) (app.CodingAgentStatus, error) {
	a, err := c.appCore()
	if err != nil {
		return app.CodingAgentStatus{}, err
	}
	return a.SetCodingAgent(context.Background(), id, s)
}
