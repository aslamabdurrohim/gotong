package service

import (
	"embed"
	"strings"
)

// Team templates are ready-made team files that ship with Gotong. The app
// offers them in Import team; importing one works like any team file
// (Check shows what happens, nothing changes until Import).

//go:embed templates/*.json
var templateFiles embed.FS

// TeamTemplate is one ready-made team.
type TeamTemplate struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	File        string `json:"file"` // the team file (JSON)
}

var teamTemplates = []struct{ id, file, description string }{
	{"coding-team", "templates/coding-team.json",
		"@planner writes a spec and a plan, @coder builds it in a coding task, @code-reviewer checks the change. You start each step."},
	// Everyday teams: one agent each, a cheap model, its own channel.
	{"personal-assistant", "templates/personal-assistant.json",
		"@pa keeps your to-do list and writes you a short brief every morning at 07:00 (turn it on in Scheduled). In #today."},
	{"researcher", "templates/researcher.json",
		"@researcher searches the web, reads the best pages and answers with sources. Needs a web search key (Settings → Web search). In #research."},
	{"writer", "templates/drafter.json",
		"@drafter writes emails and messages in your language and style: one draft and a shorter one. In #drafts."},
	{"money-tracker", "templates/money-tracker.json",
		"@money keeps a log of what you spend (\"coffee 25k\") and sums it up every Sunday at 20:00 (turn it on in Scheduled). In #money."},
}

// TeamTemplates lists the ready-made teams.
func (s *Service) TeamTemplates() ([]TeamTemplate, error) {
	out := []TeamTemplate{}
	for _, t := range teamTemplates {
		data, err := templateFiles.ReadFile(t.file)
		if err != nil {
			return nil, err
		}
		text := string(data)
		team, err := ParseTeam(text)
		if err != nil {
			return nil, err
		}
		out = append(out, TeamTemplate{ID: t.id, Name: strings.TrimSpace(team.Name), Description: t.description, File: text})
	}
	return out, nil
}
