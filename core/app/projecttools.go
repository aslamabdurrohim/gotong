package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/codetools"
	"github.com/aslamabdurrohim/gotong/core/project"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// Project tools work in the running agent's coding task: its own git
// worktree (see core/project and service/tasks.go). They are offered only
// in project channels' threads; elsewhere they are hidden.
var ProjectTools = []string{"list_files", "read_lines", "search_code", "write_file", "edit_file",
	"delete_file", "run_go", "task_diff", "sync_with_base"}

// taskDiffMax is how much of the diff task_diff shows the agent.
const taskDiffMax = 30_000

func addProjectTools(h *tools.FuncHost, svc func() *service.Service) {
	available := func(ctx context.Context) bool {
		if agent.TurnFrom(ctx) == nil {
			return true // lists for the Tools screen and tool rules show them
		}
		s := svc()
		return s != nil && s.InProject(ctx)
	}
	// ws returns the task's folder; write makes the worktree if needed.
	ws := func(ctx context.Context, write bool) (service.Workspace, codetools.Dir, error) {
		s := svc()
		if s == nil {
			return service.Workspace{}, codetools.Dir{}, errors.New("not ready")
		}
		w, err := s.TaskWorkspace(ctx, write)
		return w, codetools.Dir{Path: w.Dir}, err
	}
	add := func(name, desc, schema string, fn func(ctx context.Context, args json.RawMessage) (string, error)) {
		t := tools.Tool{Name: name, Description: desc, InputSchema: json.RawMessage(schema)}
		if name == "run_go" {
			// Builds and tests may take codetools.Timeout; the runner's
			// own limit (60 s) would cut them off first.
			t.Timeout = codetools.Timeout + 30*time.Second
		}
		h.Add(tools.FuncTool{
			Tool:      t,
			Fn:        fn,
			Available: available,
		})
	}
	decode := func(args json.RawMessage, v any) error {
		if len(args) == 0 {
			return nil
		}
		return json.Unmarshal(args, v)
	}

	add("list_files", "List the files of this task's project (or of one folder in it), with sizes. Hidden and built folders are skipped.",
		`{"type":"object","properties":{`+
			`"path":{"type":"string","description":"a folder, relative to the project (default: the whole project)"},`+
			`"pattern":{"type":"string","description":"only names like this, e.g. *.go; with / it matches the path, ** for any folders"}}}`,
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct{ Path, Pattern string }
			if err := decode(args, &in); err != nil {
				return "", err
			}
			_, d, err := ws(ctx, false)
			if err != nil {
				return "", err
			}
			return d.ListFiles(in.Path, in.Pattern)
		})
	add("read_lines", fmt.Sprintf("Read lines from..to of one file in this task, with line numbers (at most %d lines per call).", codetools.ReadMaxLines),
		`{"type":"object","properties":{`+
			`"path":{"type":"string","description":"file, relative to the project, e.g. core/app/app.go"},`+
			`"from":{"type":"integer","description":"first line (default 1)"},`+
			`"to":{"type":"integer","description":"last line (default from+199)"}},"required":["path"]}`,
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Path     string
				From, To int
			}
			if err := decode(args, &in); err != nil {
				return "", err
			}
			_, d, err := ws(ctx, false)
			if err != nil {
				return "", err
			}
			return d.ReadLines(in.Path, in.From, in.To)
		})
	add("search_code", fmt.Sprintf("Find text in this task's files (like grep -rn): file:line: text for each match, at most %d.", codetools.SearchMax),
		`{"type":"object","properties":{`+
			`"pattern":{"type":"string","description":"text or Go regular expression"},`+
			`"files":{"type":"string","description":"only files like this, e.g. *.go; with / it matches the path, ** for any folders"}},"required":["pattern"]}`,
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct{ Pattern, Files string }
			if err := decode(args, &in); err != nil {
				return "", err
			}
			_, d, err := ws(ctx, false)
			if err != nil {
				return "", err
			}
			return d.Search(ctx, in.Pattern, in.Files)
		})
	add("write_file", "Write a whole file in this task (new file, or replace all of it). For a small change use edit_file.",
		`{"type":"object","properties":{`+
			`"path":{"type":"string","description":"file, relative to the project"},`+
			`"content":{"type":"string","description":"the whole new content"}},"required":["path","content"]}`,
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct{ Path, Content string }
			if err := decode(args, &in); err != nil {
				return "", err
			}
			_, d, err := ws(ctx, true)
			if err != nil {
				return "", err
			}
			return d.WriteFile(in.Path, in.Content)
		})
	add("edit_file", "Change part of a file in this task: replace old_text (found exactly once; copy it from read_lines without the line numbers) with new_text.",
		`{"type":"object","properties":{`+
			`"path":{"type":"string","description":"file, relative to the project"},`+
			`"old_text":{"type":"string","description":"the exact text to replace, with a few lines around it so it is found once"},`+
			`"new_text":{"type":"string","description":"the text to put there"},`+
			`"all":{"type":"boolean","description":"replace every place old_text is found"}},"required":["path","old_text","new_text"]}`,
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Path    string
				OldText string `json:"old_text"`
				NewText string `json:"new_text"`
				All     bool
			}
			if err := decode(args, &in); err != nil {
				return "", err
			}
			_, d, err := ws(ctx, true)
			if err != nil {
				return "", err
			}
			return d.EditFile(in.Path, in.OldText, in.NewText, in.All)
		})
	add("delete_file", "Delete one file in this task.",
		`{"type":"object","properties":{"path":{"type":"string","description":"file, relative to the project"}},"required":["path"]}`,
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct{ Path string }
			if err := decode(args, &in); err != nil {
				return "", err
			}
			_, d, err := ws(ctx, true)
			if err != nil {
				return "", err
			}
			return d.DeleteFile(in.Path)
		})
	add("run_go", "Run a Go command in this task's folder: build, test, vet, fmt (lists unformatted files; fix=true formats them) or mod_tidy. At most 3 minutes.",
		`{"type":"object","properties":{`+
			`"command":{"type":"string","enum":["build","test","vet","fmt","mod_tidy"]},`+
			`"packages":{"type":"string","description":"package pattern starting with ./ (default ./...)"},`+
			`"run":{"type":"string","description":"test: only tests matching this pattern"},`+
			`"fix":{"type":"boolean","description":"fmt: format the files"}},"required":["command"]}`,
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Command, Packages, Run string
				Fix                    bool
			}
			if err := decode(args, &in); err != nil {
				return "", err
			}
			write := in.Command == "mod_tidy" || (in.Command == "fmt" && in.Fix)
			_, d, err := ws(ctx, write)
			if err != nil {
				return "", err
			}
			return runGo(ctx, d, in.Command, in.Packages, in.Run, in.Fix)
		})
	add("task_diff", "Show what this task changed and is not kept yet (the diff), the kept commits, and any merge conflicts.",
		`{"type":"object","properties":{}}`,
		func(ctx context.Context, _ json.RawMessage) (string, error) {
			w, _, err := ws(ctx, false)
			if err != nil {
				return "", err
			}
			if w.Task == nil {
				return "No changes yet: this task has no files changed.", nil
			}
			c, err := project.ReadChanges(ctx, w.Dir, w.Project.Base)
			if err != nil {
				return "", err
			}
			return formatChanges(c, w.Task.Branch, w.Project.Base), nil
		})
	add("sync_with_base", "Merge the newest base branch (like main) into this task, so it has the newest code. Only when all changes are kept. On conflicts, fix the files it names.",
		`{"type":"object","properties":{}}`,
		func(ctx context.Context, _ json.RawMessage) (string, error) {
			s := svc()
			if s == nil {
				return "", errors.New("not ready")
			}
			return s.SyncTask(ctx)
		})
}

// runGo runs one fixed go command (no shell).
func runGo(ctx context.Context, d codetools.Dir, command, pkgs, run string, fix bool) (string, error) {
	text := func(out string, failed bool) (string, error) {
		if failed {
			return "", errors.New(out)
		}
		return out, nil
	}
	switch command {
	case "build", "test", "vet":
		p, err := codetools.CheckPackages(pkgs)
		if err != nil {
			return "", err
		}
		switch command {
		case "build":
			out, err := os.MkdirTemp("", "gotong-build-*")
			if err != nil {
				return "", err
			}
			defer os.RemoveAll(out)
			return text(d.Run(ctx, "go", "build", "-o", out+string(filepath.Separator), p))
		case "vet":
			return text(d.Run(ctx, "go", "vet", p))
		}
		argv := []string{"go", "test", "-count=1"}
		if run != "" {
			if !codetools.TestFilter.MatchString(run) {
				return "", errors.New("run: use a test name or pattern like TestAdd")
			}
			argv = append(argv, "-run="+run)
		}
		out, failed := d.Run(ctx, append(argv, p)...)
		return text(out+codetools.PartialTestNote(p, run), failed)
	case "fmt":
		if fix {
			return text(d.Run(ctx, "gofmt", "-l", "-w", "."))
		}
		return text(d.Run(ctx, "gofmt", "-l", "."))
	case "mod_tidy":
		return text(d.Run(ctx, "go", "mod", "tidy"))
	}
	return "", fmt.Errorf("command: use build, test, vet, fmt or mod_tidy")
}

func formatChanges(c project.Changes, branch, base string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Branch %s (from %s).\n", branch, base)
	if len(c.Kept) > 0 {
		fmt.Fprintf(&b, "Kept (committed) changes not in %s yet:\n  %s\n", base, strings.Join(c.Kept, "\n  "))
	}
	if len(c.Conflicts) > 0 {
		fmt.Fprintf(&b, "Merge conflicts to fix: %s\n", strings.Join(c.Conflicts, ", "))
	}
	if len(c.Files) == 0 {
		b.WriteString("No changes waiting to be kept.")
		return b.String()
	}
	b.WriteString("Changes waiting for the user to keep:\n")
	for _, f := range c.Files {
		if f.Binary {
			fmt.Fprintf(&b, "  %s (binary)\n", f.Path)
		} else {
			fmt.Fprintf(&b, "  %s +%d -%d\n", f.Path, f.Added, f.Removed)
		}
	}
	diff := c.Diff
	if len(diff) > taskDiffMax {
		diff = diff[:taskDiffMax] + "\n…(cut)"
	}
	b.WriteString("\n" + diff)
	return b.String()
}
