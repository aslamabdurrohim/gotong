package service

import (
	"embed"
	"strings"
)

// Team templates are ready-made team files that ship with Gotong. The app
// offers them in Import team; importing one works like any team file
// (Check shows what happens, nothing changes until Import).

//go:embed templates/*.md
var templateFiles embed.FS

// TeamTemplate is one ready-made team.
type TeamTemplate struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	File        string `json:"file"` // the team file (Markdown)
}

var teamTemplates = []struct{ id, file, description string }{
	{"coding-team", "templates/coding-team.md",
		"@planner writes a spec and a plan, @coder builds it in a coding task, @code-reviewer checks the change. You start each step."},
}

// TeamTemplates lists the ready-made teams.
func (s *Service) TeamTemplates() ([]TeamTemplate, error) {
	out := []TeamTemplate{}
	for _, t := range teamTemplates {
		data, err := templateFiles.ReadFile(t.file)
		if err != nil {
			return nil, err
		}
		md := string(data)
		team, err := ParseTeam(md)
		if err != nil {
			return nil, err
		}
		out = append(out, TeamTemplate{ID: t.id, Name: strings.TrimSpace(team.Name), Description: t.description, File: md})
	}
	return out, nil
}
