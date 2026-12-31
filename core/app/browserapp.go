package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/mcphost"
)

// The web browser in "Connect an app": Microsoft's Playwright MCP server
// (headless Chrome for agents), set up with safe defaults in one tap.

// BrowserID is the browser's MCP server name.
const BrowserID = "browser"

// PlaywrightMCPVersion is pinned, so an update can't change the browser's
// tools by surprise (the same version as scripts/playwright-mcp.sh).
const PlaywrightMCPVersion = "0.0.88"

// browserPolicies are @assistant's settings for the browser's tools when it
// is added. Reading a page runs at once; anything that acts on a page
// (click, type, fill in a form, run a script in it) asks first. Opening an
// address runs at once for links the agent was given (one it wrote itself
// asks first, see agent.SeenLinks), and only public web addresses open.
// Tools that are not listed ask first (the default for MCP tools).
var browserPolicies = map[string]string{
	"browser__browser_navigate":         agent.PolicyAuto,
	"browser__browser_navigate_back":    agent.PolicyAuto,
	"browser__browser_snapshot":         agent.PolicyAuto,
	"browser__browser_find":             agent.PolicyAuto,
	"browser__browser_take_screenshot":  agent.PolicyAuto,
	"browser__browser_console_messages": agent.PolicyAuto,
	"browser__browser_network_requests": agent.PolicyAuto,
	"browser__browser_network_request":  agent.PolicyAuto,
	"browser__browser_wait_for":         agent.PolicyAuto,
	"browser__browser_resize":           agent.PolicyAuto,
	"browser__browser_tabs":             agent.PolicyAuto,
	"browser__browser_close":            agent.PolicyAuto,
	"browser__browser_file_upload":      agent.PolicyDeny,
	"browser__browser_run_code_unsafe":  agent.PolicyDeny,
}

// AddCatalogApp sets up an app from "Connect an app" that needs no sign-in
// (today only the web browser). Apps with sign-in are added by the app with
// SaveMCPServer and then StartMCPSignIn.
func (a *App) AddCatalogApp(id string) (MCPServer, error) {
	if id != BrowserID {
		return MCPServer{}, fmt.Errorf("%q is not an app Gotong can add by itself", id)
	}
	sc, err := browserConfig()
	if err != nil {
		return MCPServer{}, err
	}
	s, err := a.SaveMCPServer(BrowserID, sc, true)
	if err != nil {
		return MCPServer{}, err
	}
	if err := a.setBrowserPolicies(); err != nil {
		return s, fmt.Errorf("added, but could not set @%s's browser settings: %v", NewServerAgent, err)
	}
	return s, nil
}

// setBrowserPolicies gives @assistant the browser's default settings,
// keeping any setting it already has for a browser tool.
func (a *App) setBrowserPolicies() error {
	if a.Service == nil {
		return nil
	}
	ag, ok := a.Service.Agent(NewServerAgent)
	if !ok {
		return nil
	}
	p := make(map[string]string, len(ag.ToolPolicy)+len(browserPolicies))
	for k, v := range ag.ToolPolicy {
		p[k] = v
	}
	for k, v := range browserPolicies {
		if _, set := p[k]; !set {
			p[k] = v
		}
	}
	ag.ToolPolicy = p
	_, err := a.Service.SaveAgent(ag, false)
	return err
}

// Where the browser looks for programs; tests replace these.
var (
	lookPath    = exec.LookPath
	nodeVersion = func(node string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, node, "--version").Output()
		return strings.TrimSpace(string(out)), err
	}
	findBrowser = installedBrowser
	isRoot      = func() bool { return os.Geteuid() == 0 }
)

// browserConfig is the browser's mcp.json entry: npx runs the pinned
// Playwright MCP server, headless, with a fresh profile each time (no saved
// logins), using a Chrome-like browser already on the server.
func browserConfig() (mcphost.ServerConfig, error) {
	npx, err := lookPath("npx")
	if err != nil {
		return mcphost.ServerConfig{}, errors.New("the browser needs Node.js 20 or newer on the server: install it from nodejs.org, then try again")
	}
	node, err := lookPath("node")
	if err != nil {
		return mcphost.ServerConfig{}, errors.New("the browser needs Node.js 20 or newer on the server: install it from nodejs.org, then try again")
	}
	v, err := nodeVersion(node)
	if err != nil {
		return mcphost.ServerConfig{}, fmt.Errorf("could not run %s --version: %v", node, err)
	}
	if major(v) < 20 {
		return mcphost.ServerConfig{}, fmt.Errorf("the browser needs Node.js 20 or newer; the server has %s. Update Node.js, then try again", v)
	}
	exe := findBrowser()
	if exe == "" {
		return mcphost.ServerConfig{}, errors.New(noBrowserText())
	}
	args := []string{"-y", "@playwright/mcp@" + PlaywrightMCPVersion,
		"--headless", "--isolated", "--block-service-workers",
		"--browser=chromium", "--executable-path", exe,
		"--output-dir", filepath.Join(os.TempDir(), "gotong-browser"),
		"--viewport-size", "1280x800"}
	if isRoot() {
		args = append(args, "--no-sandbox") // Chrome refuses to start as root with it
	}
	return mcphost.ServerConfig{Command: npx, Args: args, SafeBrowser: true}, nil
}

var majorRE = regexp.MustCompile(`^v?(\d+)`)

// major is the major version of "v22.3.0" (0 when it can't be read).
func major(v string) int {
	m := majorRE.FindStringSubmatch(v)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

func noBrowserText() string {
	if runtime.GOOS == "darwin" {
		return "no Chrome-like browser found on the server: install Google Chrome, Brave, Microsoft Edge or Chromium, then try again"
	}
	return "no Chrome-like browser found on the server: install one (for example: sudo apt install chromium), then try again"
}

// installedBrowser finds a Chrome-like browser on this computer. The
// browser runs with its own empty profile, never the user's.
func installedBrowser() string {
	if runtime.GOOS == "darwin" {
		home, _ := os.UserHomeDir()
		for _, app := range []string{
			"Google Chrome.app/Contents/MacOS/Google Chrome",
			"Brave Browser.app/Contents/MacOS/Brave Browser",
			"Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"Chromium.app/Contents/MacOS/Chromium",
		} {
			for _, dir := range []string{"/Applications", filepath.Join(home, "Applications")} {
				p := filepath.Join(dir, app)
				if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
					return p
				}
			}
		}
		return ""
	}
	for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge", "brave-browser"} {
		if p, err := lookPath(name); err == nil {
			return p
		}
	}
	return ""
}
