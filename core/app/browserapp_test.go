package app

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/mcphost"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// fakeBrowserHost makes browserConfig see the given programs.
func fakeBrowserHost(t *testing.T, node, browser string, root bool) {
	t.Helper()
	oldLook, oldVer, oldFind, oldRoot := lookPath, nodeVersion, findBrowser, isRoot
	t.Cleanup(func() { lookPath, nodeVersion, findBrowser, isRoot = oldLook, oldVer, oldFind, oldRoot })
	lookPath = func(name string) (string, error) {
		if node == "" {
			return "", exec.ErrNotFound
		}
		return "/nowhere/bin/" + name, nil // never starts: the path doesn't exist
	}
	nodeVersion = func(string) (string, error) { return node, nil }
	findBrowser = func() string { return browser }
	isRoot = func() bool { return root }
}

func TestBrowserConfig(t *testing.T) {
	fakeBrowserHost(t, "v22.3.0", "/Applications/Brave Browser.app/Contents/MacOS/Brave Browser", false)
	sc, err := browserConfig()
	if err != nil {
		t.Fatal(err)
	}
	if sc.Command != "/nowhere/bin/npx" || !sc.SafeBrowser || sc.URL != "" {
		t.Fatalf("config = %+v", sc)
	}
	for _, want := range []string{"@playwright/mcp@" + PlaywrightMCPVersion, "--headless", "--isolated", "--block-service-workers",
		"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser"} {
		if !slices.Contains(sc.Args, want) {
			t.Errorf("args %v miss %q", sc.Args, want)
		}
	}
	if slices.Contains(sc.Args, "--no-sandbox") {
		t.Error("--no-sandbox only as root")
	}
	if validateMCP(BrowserID, sc) != nil {
		t.Error("the browser's own config is refused")
	}

	fakeBrowserHost(t, "v22.3.0", "/usr/bin/chromium", true)
	if sc, _ := browserConfig(); !slices.Contains(sc.Args, "--no-sandbox") {
		t.Error("as root, Chrome needs --no-sandbox")
	}

	for _, c := range []struct{ node, browser, want string }{
		{"", "/usr/bin/chromium", "Node.js 20 or newer"},
		{"v18.19.0", "/usr/bin/chromium", "the server has v18.19.0"},
		{"v22.3.0", "", "no Chrome-like browser"},
	} {
		fakeBrowserHost(t, c.node, c.browser, false)
		if _, err := browserConfig(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: err = %v", c, err)
		}
	}
}

func TestAddCatalogAppBrowser(t *testing.T) {
	memKeychain(t)
	fakeBrowserHost(t, "v24.1.0", "/usr/bin/chromium", false)
	a, _ := testApp(t)
	svc, err := service.New(&agent.Runner{}, store.NewMem(), []agent.Agent{
		{Handle: "assistant", Model: "m", ToolPolicy: map[string]string{"browser__browser_click": agent.PolicyAuto}},
		{Handle: "writer", Model: "m"},
	}, "assistant", service.EmitterFunc(func(string, any) {}))
	if err != nil {
		t.Fatal(err)
	}
	a.Service = svc

	if _, err := a.AddCatalogApp("notion"); err == nil {
		t.Error("an app with sign-in is added by the app, not here")
	}
	srv, err := a.AddCatalogApp(BrowserID)
	if err != nil {
		t.Fatal(err)
	}
	if !srv.Config.SafeBrowser || srv.Error == "" { // the fake npx can't start
		t.Fatalf("server = %+v", srv)
	}
	if _, err := a.AddCatalogApp(BrowserID); err == nil {
		t.Error("added twice")
	}

	as, _ := svc.Agent("assistant")
	for tool, want := range map[string]string{
		"browser__browser_snapshot":        agent.PolicyAuto,
		"browser__browser_navigate":        agent.PolicyAuto,
		"browser__browser_type":            agent.PolicyAsk,  // not listed: MCP tools ask
		"browser__browser_click":           agent.PolicyAuto, // the agent's own setting stays
		"browser__browser_file_upload":     agent.PolicyDeny,
		"browser__browser_run_code_unsafe": agent.PolicyDeny,
	} {
		if got := as.PolicyFor(tool); got != want {
			t.Errorf("@assistant %s = %s, want %s", tool, got, want)
		}
	}
	w, _ := svc.Agent("writer")
	if w.PolicyFor("browser__browser_snapshot") != agent.PolicyDeny {
		t.Error("other agents don't get the browser")
	}

	// Editing the browser in the MCP form keeps its checks.
	sc := srv.Config
	sc.SafeBrowser = false
	sc.Disabled = true
	if srv, err = a.SaveMCPServer(BrowserID, sc, false); err != nil || !srv.Config.SafeBrowser {
		t.Fatalf("after edit: %+v, %v", srv.Config, err)
	}

	list, _ := a.MCPCatalog()
	if list[0].ID != BrowserID || list[0].Kind != "local" || !list[0].Added {
		t.Errorf("catalog[0] = %+v", list[0])
	}
}

func TestMajorVersion(t *testing.T) {
	for v, want := range map[string]int{"v22.3.0": 22, "20.1": 20, "v9": 9, "": 0, "node": 0} {
		if got := major(v); got != want {
			t.Errorf("major(%q) = %d", v, got)
		}
	}
}

// TestBrowserReal starts the real browser (npx downloads Playwright MCP the
// first time) and opens a public page. It needs Node.js, a Chrome-like
// browser and the internet; it is skipped without them and in -short runs.
func TestBrowserReal(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	sc, err := browserConfig()
	if err != nil {
		t.Skip(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, err := mcphost.Connect(ctx, BrowserID, sc)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	list, err := s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range list {
		names = append(names, "browser__"+tl.Name)
	}
	for _, p := range []string{"browser__browser_navigate", "browser__browser_snapshot", "browser__browser_click"} {
		if !slices.Contains(names, p) {
			t.Fatalf("tools %v miss %s (policies in browserPolicies may be out of date)", names, p)
		}
	}
	for p := range browserPolicies {
		if !slices.Contains(names, p) {
			t.Errorf("browserPolicies has %s, which this version doesn't have", p)
		}
	}

	call := func(tool string, args any) (string, bool) {
		b, _ := json.Marshal(args)
		r, err := s.Call(ctx, tool, b)
		if err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		return r.Text, r.IsError
	}
	if out, bad := call("browser_navigate", map[string]string{"url": "https://example.com"}); bad {
		t.Fatalf("navigate: %s", out)
	}
	if out, _ := call("browser_snapshot", map[string]any{}); !strings.Contains(out, "Example Domain") {
		t.Fatalf("snapshot: %.500s", out)
	}
	// A screenshot comes back as a picture (#163), not only as text.
	b, _ := json.Marshal(map[string]any{})
	shot, err := s.Call(ctx, "browser_take_screenshot", b)
	if err != nil || shot.IsError || len(shot.Images) != 1 || shot.Images[0].MIME != "image/png" || len(shot.Images[0].Data) < 1000 {
		t.Errorf("screenshot: %v %q images=%d", err, shot.Text, len(shot.Images))
	}
	for _, c := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"browser_navigate", map[string]any{"url": "http://127.0.0.1:8080/"}, "this computer"},
		{"browser_navigate", map[string]any{"url": "file:///etc/passwd"}, "only opens http"},
		{"browser_tabs", map[string]any{"action": "new", "url": "http://localhost/"}, "this computer"},
		{"browser_take_screenshot", map[string]any{"filename": "../x.png"}, "filename"},
		{"browser_file_upload", map[string]any{"paths": []string{"/etc/hosts"}}, "upload"},
	} {
		out, bad := call(c.tool, c.args)
		if !bad || !strings.Contains(out, c.want) {
			t.Errorf("%s %v: %v %s", c.tool, c.args, bad, out)
		}
	}
	if err := ctx.Err(); err != nil {
		t.Fatal(errors.New("timed out"))
	}
}
