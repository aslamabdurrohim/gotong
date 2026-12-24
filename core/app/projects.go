package app

import (
	"context"
	"fmt"

	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/project"
)

// projects returns the projects from the settings (the service calls it).
func (a *App) projects() []project.Project {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	out := make([]project.Project, 0, len(a.settings.Projects))
	for _, p := range a.settings.Projects {
		out = append(out, project.Project{Name: p.Name, Dir: p.Dir, Base: p.Base, Preview: p.Preview, PreviewSetup: p.PreviewSetup})
	}
	return out
}

// Projects lists the projects (Settings → Projects).
func (a *App) Projects() []project.Project { return a.projects() }

// MaxProjects is how many projects can be set up.
const MaxProjects = 30

// SaveProject adds a project, or changes the one named oldName. The folder
// must be a git repository on the server.
func (a *App) SaveProject(ctx context.Context, p project.Project, oldName string) ([]project.Project, error) {
	p, err := project.Check(ctx, p)
	if err != nil {
		return a.projects(), err
	}
	list := a.projects()
	idx := -1
	for i, x := range list {
		if x.Name == oldName && oldName != "" {
			idx = i
		} else if x.Name == p.Name {
			return list, fmt.Errorf("there is a project called %s already", p.Name)
		}
	}
	if oldName != "" && idx < 0 {
		return list, fmt.Errorf("no project %q", oldName)
	}
	if idx >= 0 {
		old := list[idx]
		if old.Name != p.Name || old.Dir != p.Dir || old.Base != p.Base {
			// Renaming breaks channel links; a new folder or base breaks
			// open tasks' worktrees.
			if err := a.Service.ProjectInUse(old.Name, old.Name != p.Name); err != nil {
				return list, err
			}
		}
		list[idx] = p
	} else {
		if len(list) >= MaxProjects {
			return list, fmt.Errorf("at most %d projects", MaxProjects)
		}
		list = append(list, p)
	}
	return a.saveProjects(list)
}

// DeleteProject removes a project that no channel uses and that has no
// open tasks. Its folder is not touched.
func (a *App) DeleteProject(name string) ([]project.Project, error) {
	list := a.projects()
	kept := list[:0]
	for _, p := range list {
		if p.Name != name {
			kept = append(kept, p)
		}
	}
	if len(kept) == len(list) {
		return list, fmt.Errorf("no project %q", name)
	}
	if err := a.Service.ProjectInUse(name, true); err != nil {
		return a.projects(), err
	}
	return a.saveProjects(kept)
}

func (a *App) saveProjects(list []project.Project) ([]project.Project, error) {
	a.settingsMu.Lock()
	if fresh, err := config.LoadSettings(a.dir); err == nil {
		a.settings = fresh
	}
	a.settings.Projects = make([]config.Project, 0, len(list))
	for _, p := range list {
		a.settings.Projects = append(a.settings.Projects, config.Project{Name: p.Name, Dir: p.Dir, Base: p.Base,
			Preview: p.Preview, PreviewSetup: p.PreviewSetup})
	}
	err := config.SaveSettings(a.dir, a.settings)
	a.settingsMu.Unlock()
	return a.projects(), err
}
