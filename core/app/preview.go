package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/codetools"
	"github.com/aslamabdurrohim/gotong/core/mcphost"
	"github.com/aslamabdurrohim/gotong/core/project"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// Previews: in a coding task, an agent starts the project's web page from
// the task's own folder (the project's preview command), opens it with the
// web browser, clicks through it and takes screenshots. The browser may
// open a preview's local address only while it runs.

const (
	// PreviewLife is how long a preview runs before Gotong stops it.
	PreviewLife = 30 * time.Minute
	// MaxPreviews is how many previews may run at once on the server.
	MaxPreviews = 3
	// previewStartWait is how long the page may take to answer.
	previewStartWait = 90 * time.Second
	// previewSetupTime is the longest the setup command (npm ci) may take.
	previewSetupTime = 10 * time.Minute
)

// previewFolderCheck is how often a running preview checks that its task's
// folder is still there.
var previewFolderCheck = 20 * time.Second

type previewSet struct {
	mu    sync.Mutex
	m     map[string]*preview // per task (its thread's first message)
	setup map[string]bool     // tasks whose setup command ran
}

type preview struct {
	cmd     *exec.Cmd
	cancel  context.CancelFunc // stops cmd and the programs it started
	port    int
	done    chan struct{}
	out     *tailBuffer
	timer   *time.Timer
	started time.Time
}

// origins are the local addresses of a preview on port.
func previewOrigins(port int) []string {
	p := strconv.Itoa(port)
	return []string{"http://127.0.0.1:" + p, "http://localhost:" + p, "http://[::1]:" + p}
}

func previewURL(port int) string { return "http://localhost:" + strconv.Itoa(port) + "/" }

// startPreview starts the task's preview, or returns the running one.
func (a *App) startPreview(ctx context.Context, w service.Workspace) (string, error) {
	if w.Task == nil {
		return "", errors.New("the task has no folder yet")
	}
	if w.Project.Preview == "" {
		return "", fmt.Errorf("project %s has no preview command: set one in Settings → Projects", w.Project.Name)
	}
	key := w.Task.RootID
	set := &a.previews
	set.mu.Lock()
	if set.m == nil {
		set.m, set.setup = map[string]*preview{}, map[string]bool{}
	}
	if p := set.m[key]; p != nil {
		set.mu.Unlock()
		return fmt.Sprintf("The preview already runs at %s (started %s ago).", previewURL(p.port), time.Since(p.started).Round(time.Second)), nil
	}
	if len(set.m) >= MaxPreviews {
		set.mu.Unlock()
		return "", fmt.Errorf("%d previews run already on this server; stop one first (stop_preview in its task)", MaxPreviews)
	}
	needSetup := w.Project.PreviewSetup != "" && !set.setup[key]
	set.mu.Unlock()

	if needSetup {
		if out, err := runSetup(ctx, w.Dir, w.Project.PreviewSetup); err != nil {
			return "", fmt.Errorf("the preview setup (%s) failed: %v\n%s", w.Project.PreviewSetup, err, out)
		}
		set.mu.Lock()
		set.setup[key] = true
		set.mu.Unlock()
	}

	port, err := freePort()
	if err != nil {
		return "", err
	}
	args := project.PreviewArgs(w.Project.Preview, port)
	// Its own context: the preview outlives this tool call.
	pctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(pctx, args[0], args[1:]...)
	cmd.Dir = w.Dir
	// The project's code runs here: it gets no keys from the server.
	cmd.Env = append(codetools.RunEnv(os.Environ()), "PORT="+strconv.Itoa(port), "HOST=127.0.0.1", "BROWSER=none", "CI=1")
	out := &tailBuffer{max: 6000}
	cmd.Stdout, cmd.Stderr = out, out
	ownGroup(cmd)
	if err := cmd.Start(); err != nil {
		cancel()
		return "", fmt.Errorf("could not start %s: %v", args[0], err)
	}
	p := &preview{cmd: cmd, cancel: cancel, port: port, done: make(chan struct{}), out: out, started: time.Now()}
	go func() {
		_ = cmd.Wait()
		close(p.done)
	}()
	if err := waitForPort(ctx, port, p.done); err != nil {
		stopProcess(p)
		return "", fmt.Errorf("%v. What it printed:\n%s", err, out.String())
	}

	set.mu.Lock()
	if len(set.m) >= MaxPreviews || set.m[key] != nil { // another call won meanwhile
		set.mu.Unlock()
		stopProcess(p)
		return "", errors.New("another preview started meanwhile; try again")
	}
	set.m[key] = p
	p.timer = time.AfterFunc(PreviewLife, func() { a.stopPreview(key) })
	set.mu.Unlock()
	for _, o := range previewOrigins(port) {
		mcphost.AllowPreview(o)
	}
	// It stops by itself too (it crashed, or the command ended), and when
	// the task's folder is gone (the task was merged, undone or closed).
	go func() {
		<-p.done
		a.forgetPreview(key, p)
	}()
	every := previewFolderCheck // read here: tests change it
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-p.done:
				return
			case <-t.C:
				if _, err := os.Stat(w.Dir); errors.Is(err, os.ErrNotExist) {
					a.stopPreview(key)
					return
				}
			}
		}
	}()
	return fmt.Sprintf("The preview runs at %s. Open it with the web browser's tools (browser_navigate), "+
		"look at it with browser_snapshot and browser_take_screenshot, and say what works and what doesn't. "+
		"It stops after %d minutes, or now with stop_preview. If you change files, a dev server usually reloads by itself; "+
		"otherwise stop and start it again.", previewURL(port), int(PreviewLife.Minutes())), nil
}

// stopPreview stops the task's preview. It reports whether one ran.
func (a *App) stopPreview(key string) bool {
	a.previews.mu.Lock()
	p := a.previews.m[key]
	a.previews.mu.Unlock()
	if p == nil {
		return false
	}
	stopProcess(p)
	a.forgetPreview(key, p)
	return true
}

func (a *App) forgetPreview(key string, p *preview) {
	a.previews.mu.Lock()
	if a.previews.m[key] == p {
		delete(a.previews.m, key)
	}
	a.previews.mu.Unlock()
	if p.timer != nil {
		p.timer.Stop()
	}
	for _, o := range previewOrigins(p.port) {
		mcphost.ForgetPreview(o)
	}
}

// stopAllPreviews stops every preview (the server is stopping).
func (a *App) stopAllPreviews() {
	a.previews.mu.Lock()
	keys := make([]string, 0, len(a.previews.m))
	for k := range a.previews.m {
		keys = append(keys, k)
	}
	a.previews.mu.Unlock()
	for _, k := range keys {
		a.stopPreview(k)
	}
}

func stopProcess(p *preview) {
	p.cancel() // CommandContext then kills it (its whole group on unix)
	select {
	case <-p.done:
	case <-time.After(5 * time.Second):
	}
}

func runSetup(ctx context.Context, dir, command string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, previewSetupTime)
	defer cancel()
	args := project.PreviewArgs(command, 0)
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Env = append(codetools.RunEnv(os.Environ()), "CI=1")
	out := &tailBuffer{max: 6000}
	cmd.Stdout, cmd.Stderr = out, out
	ownGroup(cmd)
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		err = fmt.Errorf("it took longer than %d minutes", int(previewSetupTime.Minutes()))
	}
	return out.String(), err
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("no free port: %v", err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// waitForPort waits until something answers on the port (IPv4 or IPv6:
// some dev servers listen on "localhost" = ::1 only).
func waitForPort(ctx context.Context, port int, done <-chan struct{}) error {
	deadline := time.Now().Add(previewStartWait)
	p := strconv.Itoa(port)
	for {
		for _, addr := range []string{"127.0.0.1:" + p, "[::1]:" + p} {
			if c, err := net.DialTimeout("tcp", addr, 300*time.Millisecond); err == nil {
				c.Close()
				return nil
			}
		}
		select {
		case <-done:
			return errors.New("the preview command ended before the page answered")
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the page did not answer on port %d within %d seconds; does the command use {port} (or $PORT)?", port, int(previewStartWait.Seconds()))
		}
	}
}

// tailBuffer keeps the last max bytes written to it.
type tailBuffer struct {
	mu  sync.Mutex
	max int
	b   []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if len(t.b) > t.max {
		t.b = append([]byte(nil), t.b[len(t.b)-t.max:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := strings.TrimSpace(string(t.b))
	if s == "" {
		return "(nothing)"
	}
	return s
}

// addPreviewTools adds start_preview and stop_preview: in coding tasks of
// projects that have a preview command.
func (a *App) addPreviewTools(h *tools.FuncHost, svc func() *service.Service) {
	ws := func(ctx context.Context, write bool) (service.Workspace, error) {
		s := svc()
		if s == nil {
			return service.Workspace{}, errors.New("not ready")
		}
		return s.TaskWorkspace(ctx, write)
	}
	available := func(ctx context.Context) bool {
		if agent.TurnFrom(ctx) == nil {
			return true // lists for the Tools screen and tool rules show them
		}
		w, err := ws(ctx, false)
		return err == nil && w.Project.Preview != ""
	}
	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name: "start_preview",
			Description: "Start this task's web page from the task's folder (the project's preview command), to test it " +
				"with the web browser's tools. Returns its address, like http://localhost:41234/. Runs at most 30 minutes.",
			InputSchema: tools.EmptySchema,
			Timeout:     previewSetupTime + previewStartWait + 30*time.Second,
		},
		Available: available,
		Fn: func(ctx context.Context, _ json.RawMessage) (string, error) {
			w, err := ws(ctx, true)
			if err != nil {
				return "", err
			}
			return a.startPreview(ctx, w)
		},
	})
	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name:        "stop_preview",
			Description: "Stop this task's web page (started with start_preview).",
			InputSchema: tools.EmptySchema,
		},
		Available: available,
		Fn: func(ctx context.Context, _ json.RawMessage) (string, error) {
			w, err := ws(ctx, false)
			if err != nil {
				return "", err
			}
			if w.Task == nil || !a.stopPreview(w.Task.RootID) {
				return "No preview runs for this task.", nil
			}
			return "Stopped the preview.", nil
		},
	})
}
