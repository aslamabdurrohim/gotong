// RPC methods for agents: their settings, notes, knowledge, About me, skills,
// teams and limits.

package backend

import (
	"context"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/app"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// TeamTemplates lists the ready-made teams (team files) Gotong ships with.
func (c *Backend) TeamTemplates() ([]service.TeamTemplate, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.TeamTemplates()
}

// Activity returns what an agent did in the last 7 days: totals and runs,
// with why runs failed or stopped.
func (c *Backend) Activity(handle string) (service.AgentActivity, error) {
	s, err := c.svc()
	if err != nil {
		return service.AgentActivity{}, err
	}
	return s.Activity(handle, time.Now())
}

// SaveAgent creates (isNew) or updates an agent.
func (c *Backend) SaveAgent(a agent.Agent, isNew bool) (agent.Agent, error) {
	s, err := c.svc()
	if err != nil {
		return a, err
	}
	return s.SaveAgent(a, isNew)
}

// DeleteAgent removes an agent (its old messages stay).
func (c *Backend) DeleteAgent(handle string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.DeleteAgent(handle)
}

// Models lists OpenRouter models that support tools, for the model picker.
func (c *Backend) Models() ([]app.ModelOption, error) {
	c.mu.Lock()
	core := c.core
	c.mu.Unlock()
	if core == nil {
		return nil, errNotReady
	}
	return core.Models(context.Background())
}

// DefaultModel is pre-filled for new agents.
func (c *Backend) DefaultModel() string { return config.DefaultModel() }

// Usage summarises tokens and cost for the Usage view.
func (c *Backend) Usage() (service.UsageReport, error) {
	s, err := c.svc()
	if err != nil {
		return service.UsageReport{}, err
	}
	return s.Usage(time.Now())
}

// Notes returns an agent's saved notes.
func (c *Backend) Notes(handle string) ([]store.Note, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.Notes(handle)
}

// AddNote saves a note for an agent.
func (c *Backend) AddNote(handle, text string) (store.Note, error) {
	s, err := c.svc()
	if err != nil {
		return store.Note{}, err
	}
	return s.AddNote(handle, text)
}

// NoteHistory returns an agent's memory history, newest first.
func (c *Backend) NoteHistory(handle string) ([]store.NoteChange, error) {
	s, err := c.Svc()
	if err != nil {
		return nil, err
	}
	return s.NoteHistory(handle, 100)
}

// UndoNoteChange reverses one change in an agent's memory history.
func (c *Backend) UndoNoteChange(handle, changeID string) (store.NoteChange, error) {
	s, err := c.Svc()
	if err != nil {
		return store.NoteChange{}, err
	}
	return s.UndoNoteChange(handle, changeID)
}

// DeleteNote removes one of an agent's notes.
func (c *Backend) DeleteNote(handle, id string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.DeleteNote(handle, id)
}

// ExportAgents returns all agents as JSON.
func (c *Backend) ExportAgents() (string, error) {
	s, err := c.svc()
	if err != nil {
		return "", err
	}
	return s.ExportAgents()
}

// ImportAgents creates or updates agents from JSON.
func (c *Backend) ImportAgents(data string) (int, error) {
	s, err := c.svc()
	if err != nil {
		return 0, err
	}
	return s.ImportAgents(data)
}

// Documents lists an agent's knowledge files.
func (c *Backend) Documents(handle string) ([]store.Document, error) {
	s, err := c.svc()
	if err != nil {
		return nil, err
	}
	return s.Documents(handle)
}

// AddDocument saves a text file as knowledge for an agent.
func (c *Backend) AddDocument(handle, name, text string) (store.Document, error) {
	s, err := c.svc()
	if err != nil {
		return store.Document{}, err
	}
	return s.AddDocument(handle, name, text)
}

// DeleteDocument removes a knowledge file.
func (c *Backend) DeleteDocument(id string) error {
	s, err := c.svc()
	if err != nil {
		return err
	}
	return s.DeleteDocument(id)
}

// AboutMe returns the user's About me text, which agents read.
func (c *Backend) AboutMe() (string, error) {
	a, err := c.appCore()
	if err != nil {
		return "", err
	}
	return a.AboutMe(), nil
}

// SetAboutMe saves the About me text ("" clears it).
func (c *Backend) SetAboutMe(text string) (string, error) {
	a, err := c.appCore()
	if err != nil {
		return "", err
	}
	return a.SetAboutMe(text)
}

// TeamLimits returns the limits on agents passing work to each other.
func (c *Backend) TeamLimits() (app.TeamLimits, error) {
	a, err := c.appCore()
	if err != nil {
		return app.TeamLimits{}, err
	}
	return a.TeamLimits(), nil
}

// SetTeamLimits changes them (hand-offs and cost per message).
func (c *Backend) SetTeamLimits(l app.TeamLimits) (app.TeamLimits, error) {
	a, err := c.appCore()
	if err != nil {
		return app.TeamLimits{}, err
	}
	return a.SetTeamLimits(l)
}

// ExportTeam writes all agents, skills, channels and routines as one
// Markdown team file.
func (c *Backend) ExportTeam(name string) (string, error) {
	svc, err := c.Svc()
	if err != nil {
		return "", err
	}
	return svc.ExportTeam(name)
}

// ImportTeam reads a team file (JSON, or an older Markdown one); with
// apply false it only previews.
func (c *Backend) ImportTeam(text string, apply bool) (service.TeamReport, error) {
	svc, err := c.Svc()
	if err != nil {
		return service.TeamReport{}, err
	}
	return svc.ImportTeam(text, apply)
}

// Skills lists skills with the agents that may use them.
func (c *Backend) Skills() ([]service.SkillView, error) {
	svc, err := c.svc()
	if err != nil {
		return nil, err
	}
	return svc.Skills()
}

// SaveSkill adds (isNew) or changes a skill and sets the agents that may use it.
func (c *Backend) SaveSkill(sk service.Skill, isNew bool, agents []string) (service.SkillView, error) {
	svc, err := c.svc()
	if err != nil {
		return service.SkillView{}, err
	}
	return svc.SaveSkill(sk, isNew, agents)
}

// DeleteSkill removes a skill from Gotong and from every agent.
func (c *Backend) DeleteSkill(id string) error {
	svc, err := c.svc()
	if err != nil {
		return err
	}
	return svc.DeleteSkill(id)
}

// ParseSkill reads a SKILL.md file's text (for importing), with warnings
// about anything risky in it. Nothing is saved.
func (c *Backend) ParseSkill(markdown string) (service.SkillView, error) {
	return service.ImportSkill(markdown)
}

// SkillMarkdown writes a skill as SKILL.md text (for exporting).
func (c *Backend) SkillMarkdown(sk service.Skill) string {
	return service.SkillMarkdown(sk)
}
