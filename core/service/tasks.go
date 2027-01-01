package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/aslamabdurrohim/gotong/core/project"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// EvTask: a coding task changed (files, kept, merged…); the payload is a
// TaskEvent. Apps reload the task's card.
const EvTask = "task:update"

// TaskEvent is the payload of EvTask.
type TaskEvent struct {
	RootID    string `json:"rootId"`
	ChannelID string `json:"channelId"`
}

// projects is how the service finds projects (the app keeps them in its
// settings) and where worktrees go.
type projects struct {
	mu        sync.Mutex
	list      func() []project.Project
	worktrees string
	locks     map[string]*sync.Mutex // task root ID -> its git work
}

// SetProjects tells the service the projects (list is called each time,
// so changes apply at once) and the folder for task worktrees.
func (s *Service) SetProjects(list func() []project.Project, worktreeDir string) {
	s.proj.mu.Lock()
	s.proj.list, s.proj.worktrees = list, worktreeDir
	s.proj.mu.Unlock()
}

// Project returns a project by name.
func (s *Service) Project(name string) (project.Project, bool) {
	s.proj.mu.Lock()
	list := s.proj.list
	s.proj.mu.Unlock()
	if list == nil || name == "" {
		return project.Project{}, false
	}
	for _, p := range list() {
		if p.Name == name {
			return p, true
		}
	}
	return project.Project{}, false
}

// SetChannelProject links a channel to a project ("" unlinks). In a
// project channel each of your messages starts a thread: a task, worked on
// in its own git worktree.
func (s *Service) SetChannelProject(channelID, name string) (Channel, error) {
	ch, err := s.changeableChannel(channelID)
	if err != nil {
		return Channel{}, err
	}
	if ch.Kind != store.KindChannel {
		return Channel{}, errors.New("only channels can have a project (not direct messages)")
	}
	if name != "" {
		if _, ok := s.Project(name); !ok {
			return Channel{}, fmt.Errorf("no project %q (Settings → Projects)", name)
		}
	}
	if err := s.st.SetChannelProject(context.Background(), ch.ID, name); err != nil {
		return Channel{}, err
	}
	ch.Project = name
	s.emit.Emit(EvChannel, ch)
	return ch, nil
}

// ProjectInUse returns an error when a project has open tasks, or (with
// channels) when a channel uses it: such a project can't be removed or
// renamed, and its folder can't change while tasks are open.
func (s *Service) ProjectInUse(name string, channels bool) error {
	if channels {
		chs, err := s.Channels()
		if err != nil {
			return err
		}
		for _, c := range chs {
			if c.Project == name {
				return fmt.Errorf("#%s uses project %s: change the channel's project first", c.Name, name)
			}
		}
	}
	ts, err := s.st.ListTasks(context.Background())
	if err != nil {
		return err
	}
	for _, t := range ts {
		if t.Project == name && t.Status == store.TaskOpen {
			return fmt.Errorf("project %s has open tasks (%q): finish or close them first", name, t.Title)
		}
	}
	return nil
}

func (s *Service) taskLock(rootID string) *sync.Mutex {
	s.proj.mu.Lock()
	defer s.proj.mu.Unlock()
	if s.proj.locks == nil {
		s.proj.locks = map[string]*sync.Mutex{}
	}
	l := s.proj.locks[rootID]
	if l == nil {
		l = &sync.Mutex{}
		s.proj.locks[rootID] = l
	}
	return l
}

// Workspace is where the running agent works on code: its task's
// worktree (made on the first change), or the project folder for reading
// before the task has one.
type Workspace struct {
	Dir     string
	Project project.Project
	Task    *store.Task // nil: no worktree yet (read only)
}

// ErrNoProject: the agent is not working in a project channel.
var ErrNoProject = errors.New("project tools only work in a channel linked to a project (channel menu → Project)")

// InProject reports whether ctx is an agent run in a project task.
func (s *Service) InProject(ctx context.Context) bool {
	conv, ok := ctx.Value(runConvKey{}).(conversation)
	return ok && conv.project != "" && conv.threadRootID != ""
}

// TaskWorkspace returns the running agent's workspace. With write, it makes
// the task's worktree if there is none yet.
func (s *Service) TaskWorkspace(ctx context.Context, write bool) (Workspace, error) {
	conv, ok := ctx.Value(runConvKey{}).(conversation)
	if !ok || conv.project == "" || conv.threadRootID == "" {
		return Workspace{}, ErrNoProject
	}
	p, ok := s.Project(conv.project)
	if !ok {
		return Workspace{}, fmt.Errorf("project %q is not set up any more (Settings → Projects)", conv.project)
	}
	l := s.taskLock(conv.threadRootID)
	l.Lock()
	defer l.Unlock()
	t, err := s.st.GetTask(ctx, conv.threadRootID)
	switch {
	case err == nil && t.Status == store.TaskOpen:
		return Workspace{Dir: t.Dir, Project: p, Task: &t}, nil
	case err == nil:
		return Workspace{}, fmt.Errorf("this task is %s: start a new thread for more work", t.Status)
	case !errors.Is(err, store.ErrNotFound):
		return Workspace{}, err
	case !write:
		return Workspace{Dir: p.Dir, Project: p}, nil
	}
	t, err = s.newTask(ctx, p, conv.channelID, conv.threadRootID)
	if err != nil {
		return Workspace{}, err
	}
	return Workspace{Dir: t.Dir, Project: p, Task: &t}, nil
}

// newTask makes a task's worktree. Caller holds the task's lock.
func (s *Service) newTask(ctx context.Context, p project.Project, channelID, rootID string) (store.Task, error) {
	s.proj.mu.Lock()
	base := s.proj.worktrees
	s.proj.mu.Unlock()
	if base == "" {
		return store.Task{}, errors.New("worktrees are not set up on this server")
	}
	root, err := s.st.GetMessage(ctx, rootID)
	if err != nil {
		return store.Task{}, err
	}
	title := taskTitle(root.Text)
	branch := project.BranchName(title, rootID)
	dir := filepath.Join(base, p.Name, strings.TrimPrefix(branch, "gotong/"))
	if _, err := os.Stat(dir); err == nil {
		return store.Task{}, fmt.Errorf("the folder %s is in use already", dir)
	}
	if err := project.AddWorktree(ctx, p, branch, dir); err != nil {
		return store.Task{}, fmt.Errorf("making the task's worktree: %w", err)
	}
	now := s.clock()
	t := store.Task{RootID: rootID, ChannelID: channelID, Project: p.Name, Title: title, Branch: branch,
		Dir: dir, Status: store.TaskOpen, CreatedAt: now, UpdatedAt: now}
	if err := s.st.SaveTask(ctx, t); err != nil {
		_ = project.RemoveWorktree(ctx, p, dir, branch, true)
		return store.Task{}, err
	}
	s.emit.Emit(EvTask, TaskEvent{RootID: rootID, ChannelID: channelID})
	return t, nil
}

// taskTitle is the first line of the message that started a task, without
// @mentions, at most 80 characters.
func taskTitle(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	words := strings.Fields(line)
	kept := words[:0]
	for _, w := range words {
		if !strings.HasPrefix(w, "@") {
			kept = append(kept, w)
		}
	}
	t := strings.Join(kept, " ")
	if len(t) > 80 {
		t = strings.TrimSpace(cutString(t, 80)) + "…"
	}
	if t == "" {
		t = "Task"
	}
	return t
}

// TaskView is a task with its changes, for the task card.
type TaskView struct {
	store.Task
	Base    string          `json:"base"`
	Changes project.Changes `json:"changes"`
	Busy    bool            `json:"busy"` // an agent is working in the task now
}

// TaskInfo returns a thread's task (ErrNotFound if the thread has none).
func (s *Service) TaskInfo(rootID string) (TaskView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	t, err := s.st.GetTask(ctx, rootID)
	if err != nil {
		return TaskView{}, err
	}
	v := TaskView{Task: t, Busy: s.taskBusy(t)}
	p, ok := s.Project(t.Project)
	if ok {
		v.Base = p.Base
	}
	if t.Status == store.TaskOpen && ok {
		l := s.taskLock(rootID)
		l.Lock()
		defer l.Unlock()
		if v.Changes, err = project.ReadChanges(ctx, t.Dir, p.Base); err != nil {
			return v, err
		}
	}
	return v, nil
}

func (s *Service) taskBusy(t store.Task) bool {
	for _, r := range s.ActiveRuns(t.ChannelID) {
		if r.ThreadRootID == t.RootID {
			return true
		}
	}
	return false
}

// taskOp runs a git step on an open task while no agent works in it.
func (s *Service) taskOp(rootID string, op func(ctx context.Context, t *store.Task, p project.Project) error) (TaskView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	t, err := s.st.GetTask(ctx, rootID)
	if err != nil {
		return TaskView{}, err
	}
	if t.Status != store.TaskOpen {
		return TaskView{}, fmt.Errorf("this task is %s already", t.Status)
	}
	p, ok := s.Project(t.Project)
	if !ok {
		return TaskView{}, fmt.Errorf("project %q is not set up any more", t.Project)
	}
	// Hold the conversation's turn lock: no agent starts in the task while
	// its files change under it.
	key := t.ChannelID + "/" + t.RootID
	s.mu.Lock()
	turn := s.takeTurnLock(key)
	s.mu.Unlock()
	defer s.dropTurnLock(key, turn)
	if s.taskBusy(t) || !turn.TryLock() {
		return TaskView{}, errors.New("an agent is working in this task now: wait for it to finish, or stop it")
	}
	defer turn.Unlock()
	l := s.taskLock(rootID)
	l.Lock()
	err = op(ctx, &t, p)
	if err == nil {
		t.UpdatedAt = s.clock()
		err = s.st.SaveTask(ctx, t)
	}
	l.Unlock()
	s.emit.Emit(EvTask, TaskEvent{RootID: t.RootID, ChannelID: t.ChannelID})
	if err != nil {
		return TaskView{}, err
	}
	return s.TaskInfo(rootID)
}

// KeepTask commits the task's changes on its branch.
func (s *Service) KeepTask(rootID string) (TaskView, error) {
	return s.taskOp(rootID, func(ctx context.Context, t *store.Task, _ project.Project) error {
		_, err := project.Keep(ctx, t.Dir, t.Title, "Gotong")
		return err
	})
}

// UndoTask throws away the changes that are not kept.
func (s *Service) UndoTask(rootID string) (TaskView, error) {
	return s.taskOp(rootID, func(ctx context.Context, t *store.Task, _ project.Project) error {
		return project.Undo(ctx, t.Dir)
	})
}

// MergeTask merges the task's branch into the project's base branch and
// removes its worktree and branch.
func (s *Service) MergeTask(rootID string) (TaskView, error) {
	return s.taskOp(rootID, func(ctx context.Context, t *store.Task, p project.Project) error {
		c, err := project.ReadChanges(ctx, t.Dir, p.Base)
		if err != nil {
			return err
		}
		if len(c.Kept) == 0 {
			return errors.New("nothing is kept yet: Keep the changes first")
		}
		if err := project.Merge(ctx, p, t.Dir, t.Branch, "Merge Gotong task: "+t.Title, "Gotong"); err != nil {
			return err
		}
		t.Status = store.TaskMerged
		return project.RemoveWorktree(ctx, p, t.Dir, t.Branch, true)
	})
}

// PushTask pushes the task's branch to origin (to open a pull request) and
// removes its worktree; the branch stays. It returns git's output.
func (s *Service) PushTask(rootID string) (TaskView, string, error) {
	var out string
	v, err := s.taskOp(rootID, func(ctx context.Context, t *store.Task, p project.Project) error {
		c, err := project.ReadChanges(ctx, t.Dir, p.Base)
		if err != nil {
			return err
		}
		if len(c.Kept) == 0 {
			return errors.New("nothing is kept yet: Keep the changes first")
		}
		if out, err = project.Push(ctx, t.Dir, t.Branch); err != nil {
			return err
		}
		t.Status = store.TaskPushed
		return project.RemoveWorktree(ctx, p, t.Dir, t.Branch, false)
	})
	return v, out, err
}

// CloseTask throws the task away: its worktree and branch are removed,
// kept changes too.
func (s *Service) CloseTask(rootID string) (TaskView, error) {
	return s.taskOp(rootID, func(ctx context.Context, t *store.Task, p project.Project) error {
		t.Status = store.TaskClosed
		return project.RemoveWorktree(ctx, p, t.Dir, t.Branch, true)
	})
}

// SyncTask merges the newest base branch into the running agent's task
// (for the agent's sync_with_base tool).
func (s *Service) SyncTask(ctx context.Context) (string, error) {
	w, err := s.TaskWorkspace(ctx, false)
	if err != nil {
		return "", err
	}
	if w.Task == nil {
		return "This task has no changes yet, so it already starts from the newest " + w.Project.Base + ".", nil
	}
	l := s.taskLock(w.Task.RootID)
	l.Lock()
	defer l.Unlock()
	out, err := project.SyncWithBase(ctx, w.Dir, w.Project.Base, "Gotong")
	s.emit.Emit(EvTask, TaskEvent{RootID: w.Task.RootID, ChannelID: w.Task.ChannelID})
	return out, err
}

// taskHint tells an agent in a project task how it works.
func taskHint(p project.Project, t *store.Task) string {
	where := "Your first file change makes the task's own git worktree and branch (from " + p.Base + ")."
	if t != nil {
		where = "You work in the task's own git worktree, on branch " + t.Branch + " (from " + p.Base + ")."
	}
	return "\n\nThis thread is a coding task in project " + p.Name + ". " + where +
		" Use the project tools (list_files, read_lines, search_code, write_file, edit_file, delete_file, run_go, task_diff, sync_with_base): " +
		"they only work in this task's folder. Other tasks can't see your changes and you can't see theirs. " +
		"The user sees your changes as a diff and chooses Keep (commit) or Undo, then Merge or Push: " +
		"never say your changes are committed, merged or pushed. Before you finish, run the checks and look at task_diff."
}

// OpenTasks returns the open coding tasks, newest first. Each has a
// worktree on the server (Files → Agent files shows its files).
func (s *Service) OpenTasks() ([]store.Task, error) {
	ts, err := s.st.ListTasks(context.Background())
	if err != nil {
		return nil, err
	}
	out := []store.Task{}
	for _, t := range ts {
		if t.Status == store.TaskOpen && t.Dir != "" {
			out = append(out, t)
		}
	}
	return out, nil
}
