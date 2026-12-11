package main

// gotong-server gotools [-readonly] <folder>: a small MCP server (stdio) that lets
// agents build and test a Go project in one folder. It runs only fixed go
// commands (no shell, no free-form commands), in that folder, with a time
// limit, and returns the output. Add it in Gotong's Tools dialog as a
// program: command = the gotong-server path, arguments = gotools <folder>.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aslamabdurrohim/gotong/core/codetools"
)

// The checks and tools live in core/codetools (the built-in project tools
// use them too).
var (
	testFilter      = codetools.TestFilter
	checkPath       = codetools.CheckPath
	checkPackages   = codetools.CheckPackages
	partialTestNote = codetools.PartialTestNote
)

const (
	searchMax    = codetools.SearchMax
	readMaxLines = codetools.ReadMaxLines
)

type goTools struct {
	dir string
	now func() time.Time
}

func (g *goTools) code() codetools.Dir { return codetools.Dir{Path: g.dir, Now: g.now} }

func (g *goTools) run(ctx context.Context, argv ...string) (string, bool) {
	return g.code().Run(ctx, argv...)
}

func (g *goTools) search(ctx context.Context, pattern, files string) (string, error) {
	return g.code().Search(ctx, pattern, files)
}

func (g *goTools) readLines(path string, from, to int) (string, error) {
	return g.code().ReadLines(path, from, to)
}

func checkGitLog(a gitLogArgs) (string, int, error) { return codetools.CheckGitLog(a.Ref, a.Count) }

type noArgs struct{}

type searchArgs struct {
	Pattern string `json:"pattern" jsonschema:"text or Go regular expression to find in the files, e.g. builderHint or func.*Send"`
	Files   string `json:"files,omitempty" jsonschema:"only files whose name matches this pattern, e.g. *.go or *_test.go; a pattern with / matches against the file's path from the project folder, with ** for any folders (default: all text files)"`
}

type readArgs struct {
	Path string `json:"path" jsonschema:"file to read, relative to the project folder, e.g. frontend/src/main.js"`
	From int    `json:"from,omitempty" jsonschema:"first line to show (1 = the first line of the file; default 1)"`
	To   int    `json:"to,omitempty" jsonschema:"last line to show (default from+199; at most 400 lines per call)"`
}

type testArgs struct {
	Run      string `json:"run,omitempty" jsonschema:"only run tests matching this pattern (go test -run), e.g. TestAdd"`
	Packages string `json:"packages,omitempty" jsonschema:"relative package pattern starting with ./, e.g. ./... or ./core/... (default: ./...)"`
}

type fmtArgs struct {
	Fix   bool     `json:"fix,omitempty" jsonschema:"true rewrites the files (gofmt -w); false only lists unformatted files"`
	Paths []string `json:"paths,omitempty" jsonschema:"files or folders to format, relative to the project (only with fix=true)"`
}

type gitLogArgs struct {
	Ref   string `json:"ref,omitempty" jsonschema:"branch or commit, e.g. origin/main, main or HEAD~5 (default: HEAD, the current branch)"`
	Count int    `json:"count,omitempty" jsonschema:"how many commits (default 15, at most 50)"`
	Fetch bool   `json:"fetch,omitempty" jsonschema:"true fetches origin first (needs the network), so origin/main is up to date"`
}

type builderArgs struct {
	Packages string `json:"packages,omitempty" jsonschema:"relative package pattern starting with ./, e.g. ./... or ./core/... (default: ./...)"`
}

type vetArgs struct {
	Packages string `json:"packages,omitempty" jsonschema:"relative package pattern starting with ./, e.g. ./... or ./core/... (default: ./...)"`
}

func goToolsCmd(args []string) {
	readOnly := len(args) > 0 && args[0] == "-readonly"
	if readOnly {
		args = args[1:]
	}
	if len(args) != 1 {
		fatal(errors.New("usage: gotong-server gotools [-readonly] <project folder>"))
	}
	dir, err := checkProjectDir(args[0])
	if err != nil {
		fatal(err)
	}
	s := newGoToolsServer(&goTools{dir: dir, now: time.Now}, readOnly)
	if err := s.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		fmt.Fprintln(os.Stderr, "gotools:", err)
		os.Exit(1)
	}
}

// newGoToolsServer makes the MCP server. readOnly (for reviewer agents)
// leaves out everything that changes the project's files: go_mod_tidy and
// gofmt's fix. go_build never writes into the folder (binaries go to a
// temporary folder), and go builds don't change go.mod (-mod=readonly is
// Go's default).
func newGoToolsServer(g *goTools, readOnly bool) *mcp.Server {
	name := "gotools"
	if readOnly {
		name = "gotools (read-only)"
	}
	s := mcp.NewServer(&mcp.Implementation{Name: name, Version: Version}, nil)
	in := " in " + g.dir
	mcp.AddTool(s, &mcp.Tool{Name: "go_build", Description: "Compile the Go project" + in + " (go build, default ./...). Returns the compiler output."},
		func(ctx context.Context, _ *mcp.CallToolRequest, a builderArgs) (*mcp.CallToolResult, any, error) {
			pkgs, err := checkPackages(a.Packages)
			if err != nil {
				return textResult(err.Error(), true), nil, nil
			}
			out, err := os.MkdirTemp("", "gotools-build-*")
			if err != nil {
				return textResult(err.Error(), true), nil, nil
			}
			defer os.RemoveAll(out)
			return g.result(ctx, "go", "build", "-o", out+string(filepath.Separator), pkgs)
		})
	mcp.AddTool(s, &mcp.Tool{Name: "go_test", Description: "Run the Go tests" + in + " (go test -count=1, default ./...). Returns the test output."},
		func(ctx context.Context, _ *mcp.CallToolRequest, a testArgs) (*mcp.CallToolResult, any, error) {
			cmd := []string{"go", "test", "-count=1"}
			if a.Run != "" {
				if !testFilter.MatchString(a.Run) {
					return textResult("run: use a test name or pattern like TestAdd or TestStore.*", true), nil, nil
				}
				cmd = append(cmd, "-run="+a.Run) // one argument: never read as another flag
			}
			pkgs, err := checkPackages(a.Packages)
			if err != nil {
				return textResult(err.Error(), true), nil, nil
			}
			text, failed := g.run(ctx, append(cmd, pkgs)...)
			return textResult(text+partialTestNote(pkgs, a.Run), failed), nil, nil
		})
	mcp.AddTool(s, &mcp.Tool{Name: "git_status", Description: "Show the git branch" + in + " and which files are changed (git status --short --branch). Read-only."},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ noArgs) (*mcp.CallToolResult, any, error) {
			return g.result(ctx, "git", "status", "--short", "--branch")
		})
	mcp.AddTool(s, &mcp.Tool{Name: "git_log", Description: "List recent commits" + in + " (git log --oneline). With fetch=true it first fetches origin, so ref origin/main shows what was merged on GitHub: check it before you start a task, it may be done already. Read-only for your files."},
		func(ctx context.Context, _ *mcp.CallToolRequest, a gitLogArgs) (*mcp.CallToolResult, any, error) {
			ref, n, err := checkGitLog(a)
			if err != nil {
				return textResult(err.Error(), true), nil, nil
			}
			prefix := ""
			if a.Fetch {
				text, failed := g.run(ctx, "git", "fetch", "--quiet", "origin")
				if failed {
					return textResult(text, true), nil, nil
				}
				prefix = "(fetched origin)\n"
			}
			text, failed := g.run(ctx, "git", "log", "--oneline", "--decorate", "-n", fmt.Sprint(n), ref, "--")
			return textResult(prefix+text, failed), nil, nil
		})
	mcp.AddTool(s, &mcp.Tool{Name: "search_code", Description: "Find text in the files" + in + " (like grep -rn). Returns file:line: text for each match, at most " + fmt.Sprint(searchMax) + "; then read_lines shows the code around a line. Read-only."},
		func(ctx context.Context, _ *mcp.CallToolRequest, a searchArgs) (*mcp.CallToolResult, any, error) {
			out, err := g.search(ctx, a.Pattern, a.Files)
			if err != nil {
				return textResult(err.Error(), true), nil, nil
			}
			return textResult(out, false), nil, nil
		})
	mcp.AddTool(s, &mcp.Tool{Name: "read_lines", Description: "Read lines from..to of one file" + in + ", with line numbers (at most " + fmt.Sprint(readMaxLines) + " lines per call). Use it to read the middle of a big file, for example around a line that search_code found. Read-only."},
		func(ctx context.Context, _ *mcp.CallToolRequest, a readArgs) (*mcp.CallToolResult, any, error) {
			out, err := g.readLines(a.Path, a.From, a.To)
			if err != nil {
				return textResult(err.Error(), true), nil, nil
			}
			return textResult(out, false), nil, nil
		})
	mcp.AddTool(s, &mcp.Tool{Name: "go_vet", Description: "Check the Go code" + in + " for common mistakes (go vet, default ./...)."},
		func(ctx context.Context, _ *mcp.CallToolRequest, a vetArgs) (*mcp.CallToolResult, any, error) {
			pkgs, err := checkPackages(a.Packages)
			if err != nil {
				return textResult(err.Error(), true), nil, nil
			}
			return g.result(ctx, "go", "vet", pkgs)
		})
	if readOnly {
		mcp.AddTool(s, &mcp.Tool{Name: "gofmt", Description: "List Go files" + in + " that are not gofmt-formatted (read-only: never changes files)."},
			func(ctx context.Context, _ *mcp.CallToolRequest, _ noArgs) (*mcp.CallToolResult, any, error) {
				return g.result(ctx, "gofmt", "-l", ".")
			})
		return s
	}
	mcp.AddTool(s, &mcp.Tool{Name: "go_mod_tidy", Description: "Download and tidy the module's dependencies" + in + " (go mod tidy). Run it after changing imports."},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ noArgs) (*mcp.CallToolResult, any, error) {
			return g.result(ctx, "go", "mod", "tidy")
		})
	mcp.AddTool(s, &mcp.Tool{Name: "gofmt", Description: "List Go files" + in + " that are not gofmt-formatted, or format them with fix=true."},
		func(ctx context.Context, _ *mcp.CallToolRequest, a fmtArgs) (*mcp.CallToolResult, any, error) {
			if a.Fix {
				if len(a.Paths) == 0 {
					return textResult("paths: give at least one file or folder to format", true), nil, nil
				}
				args := []string{"gofmt", "-l", "-w"}
				for _, p := range a.Paths {
					cp, err := checkPath(p)
					if err != nil {
						return textResult(err.Error(), true), nil, nil
					}
					args = append(args, cp)
				}
				return g.result(ctx, args...)
			}
			return g.result(ctx, "gofmt", "-l", ".")
		})
	return s
}

// checkProjectDir wants an existing absolute folder.
func checkProjectDir(p string) (string, error) {
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("gotools: %q is not an absolute path", p)
	}
	st, err := os.Stat(p)
	if err != nil {
		return "", fmt.Errorf("gotools: %w", err)
	}
	if !st.IsDir() {
		return "", fmt.Errorf("gotools: %s is not a folder", p)
	}
	return filepath.Clean(p), nil
}

func (g *goTools) result(ctx context.Context, argv ...string) (*mcp.CallToolResult, any, error) {
	text, failed := g.run(ctx, argv...)
	return textResult(text, failed), nil, nil
}

func textResult(text string, isError bool) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}, IsError: isError}
}
