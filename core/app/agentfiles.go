package app

import (
	"os"
	"path/filepath"

	"github.com/aslamabdurrohim/gotong/core/agentfiles"
)

// AgentFolders lists the folders your agents work in (Files → Agent
// files): the folders the MCP servers work in, the projects' git folders
// and open coding tasks' worktrees. The list is made fresh each time, so
// a removed project or a closed task is gone at once.
func (a *App) AgentFolders() []agentfiles.Folder {
	out := []agentfiles.Folder{}
	seen := map[string]bool{}
	add := func(kind, label, dir string) {
		if dir == "" || !filepath.IsAbs(dir) {
			return
		}
		dir = filepath.Clean(dir)
		if seen[dir] {
			return
		}
		seen[dir] = true
		out = append(out, agentfiles.Folder{Kind: kind, Label: label, Path: dir, Hide: []string{a.dir}})
	}
	if a.Service != nil {
		if ts, err := a.Service.OpenTasks(); err == nil {
			for _, t := range ts {
				add(agentfiles.KindTask, t.Project+": "+t.Title, t.Dir)
			}
		}
	}
	for _, p := range a.projects() {
		add(agentfiles.KindProject, p.Name, p.Dir)
	}
	home, _ := os.UserHomeDir()
	for _, d := range agentfiles.CollapseFolders(agentfiles.WorkspaceFolders(a.dir, home)) {
		add(agentfiles.KindWorkspace, filepath.Base(d), d)
	}
	return out
}

// ListAgentFiles lists the files in the agents' folders, newest first and
// grouped by folder. name keeps only files whose name has it.
func (a *App) ListAgentFiles(name string) []agentfiles.FolderFiles {
	return agentfiles.List(a.AgentFolders(), name)
}

// GetAgentFile reads one file from an agent folder, to show or save it.
// It only reads: nothing in the folders can be changed from the app.
func (a *App) GetAgentFile(folder, path string) (agentfiles.Content, error) {
	return agentfiles.Read(a.AgentFolders(), folder, path)
}
