// Package mcphost connects to MCP servers (stdio or streamable HTTP) with the
// official Go SDK and exposes their tools as a tools.Host.
//
// Servers built with mark3labs/mcp-go work unchanged: both libraries speak
// the same protocol.
package mcphost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aslamabdurrohim/gotong/core/tools"
)

// ServerConfig follows the common "mcpServers" JSON shape used by other
// apps, so configs can be pasted in:
//
//	{"mcpServers": {
//	   "files":  {"command": "/path/to/server", "args": ["--root", "~"], "env": {"K": "V"}},
//	   "remote": {"url": "https://example.com/mcp", "headers": {"Authorization": "Bearer ..."}}
//	}}
type ServerConfig struct {
	Command  string            `json:"command,omitempty"`
	Args     []string          `json:"args,omitempty"`
	Env      map[string]string `json:"env,omitempty"`
	URL      string            `json:"url,omitempty"`
	Headers  map[string]string `json:"headers,omitempty"`
	Disabled bool              `json:"disabled,omitempty"`
	// OAuth: the server signs in with OAuth (a remote URL only). The
	// sign-in and its tokens are kept by Gotong, not in this file.
	OAuth bool `json:"oauth,omitempty"`
	// SafeBrowser: the browser from "Connect an app". Gotong checks each of
	// its tool calls (public web addresses only, no files; see browser.go)
	// and runs it in its own temp folder.
	SafeBrowser bool `json:"safeBrowser,omitempty"`

	// OAuthHandler signs requests for an OAuth server (set by Gotong when it
	// connects; never saved).
	OAuthHandler auth.OAuthHandler `json:"-"`
}

// Config is the whole MCP config file.
type Config struct {
	MCPServers map[string]ServerConfig `json:"mcpServers"`
}

// LoadConfig reads a config file. A missing file returns an empty config.
func LoadConfig(path string) (Config, error) {
	c := Config{MCPServers: map[string]ServerConfig{}}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("parse %s: %w", path, err)
	}
	if c.MCPServers == nil {
		c.MCPServers = map[string]ServerConfig{}
	}
	return c, nil
}

// Server is one connected MCP server. It implements tools.Host.
type Server struct {
	Name    string
	cfg     ServerConfig
	session *mcp.ClientSession
}

// Connect starts (stdio) or connects to (HTTP) one server and performs the
// MCP handshake. ctx only bounds the connection setup; a stdio process
// keeps running until Close.
func Connect(ctx context.Context, name string, cfg ServerConfig) (*Server, error) {
	client := mcp.NewClient(&mcp.Implementation{Name: "gotong", Version: "0.1.0"}, nil)

	var transport mcp.Transport
	var signIn *stopOnAuthError
	switch {
	case cfg.Command != "":
		// Not exec.CommandContext: the process must outlive the setup ctx.
		cmd := exec.Command(cfg.Command, cfg.Args...)
		cmd.Env = ChildEnv(os.Environ(), cfg.Env)
		cmd.Stderr = &prefixWriter{prefix: "[mcp:" + name + "] "}
		if cfg.SafeBrowser {
			dir, err := browserDir()
			if err != nil {
				return nil, fmt.Errorf("mcp server %q: %w", name, err)
			}
			cmd.Dir = dir
		}
		transport = &mcp.CommandTransport{Command: cmd}
	case cfg.URL != "":
		hc := &http.Client{}
		if len(cfg.Headers) > 0 {
			u, err := url.Parse(cfg.URL)
			if err != nil {
				return nil, fmt.Errorf("mcp server %q: url: %w", name, err)
			}
			hc.Transport = headerTransport{headers: cfg.Headers, scheme: u.Scheme, host: u.Host, base: http.DefaultTransport}
		}
		st := &mcp.StreamableClientTransport{Endpoint: cfg.URL, HTTPClient: hc}
		if cfg.OAuthHandler != nil {
			// The SDK keeps the connection attempt open when a sign-in
			// fails (denied, or a token the app no longer takes); stop it
			// at once instead, so the error shows now, not after a timeout.
			cctx, cancel := context.WithCancel(ctx)
			defer cancel()
			ctx = cctx
			signIn = &stopOnAuthError{OAuthHandler: cfg.OAuthHandler, cancel: cancel}
			st.OAuthHandler = signIn
		}
		transport = st
	default:
		return nil, fmt.Errorf("mcp server %q: needs either command or url", name)
	}

	session, err := client.Connect(ctx, transport, nil)
	if err != nil && signIn != nil {
		if aerr := signIn.failed(); aerr != nil {
			err = aerr // the sign-in's own error says what to do
		}
	}
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, fmt.Errorf("connect mcp server %q: %w (Gotong looks for programs in: %s; use the full path, or reinstall the server from a terminal where the program works)", name, err, os.Getenv("PATH"))
		}
		return nil, fmt.Errorf("connect mcp server %q: %w", name, err)
	}
	return &Server{Name: name, cfg: cfg, session: session}, nil
}

// stopOnAuthError cancels the connection setup when signing in fails.
type stopOnAuthError struct {
	auth.OAuthHandler
	cancel context.CancelFunc

	mu  sync.Mutex
	err error
}

func (s *stopOnAuthError) Authorize(ctx context.Context, req *http.Request, resp *http.Response) error {
	err := s.OAuthHandler.Authorize(ctx, req, resp)
	if err != nil {
		s.mu.Lock()
		s.err = err
		s.mu.Unlock()
		s.cancel()
	}
	return err
}

func (s *stopOnAuthError) failed() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// List returns all tools of the server (pagination handled by the SDK).
func (s *Server) List(ctx context.Context) ([]tools.Tool, error) {
	var out []tools.Tool
	for t, err := range s.session.Tools(ctx, nil) {
		if err != nil {
			return nil, err
		}
		schema := tools.EmptySchema
		if t.InputSchema != nil {
			b, err := json.Marshal(t.InputSchema)
			if err != nil {
				return nil, fmt.Errorf("tool %s: encode schema: %w", t.Name, err)
			}
			schema = b
		}
		out = append(out, tools.Tool{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: schema,
			Source:      s.Name,
		})
	}
	return out, nil
}

// Call runs a tool and flattens its result into text for the model.
func (s *Server) Call(ctx context.Context, name string, args json.RawMessage) (tools.Result, error) {
	if s.cfg.SafeBrowser {
		if why := checkBrowserCall(ctx, name, args); why != "" {
			return tools.Result{Text: "Not done: " + why + ".", IsError: true}, nil
		}
	}
	var arguments any
	if len(args) > 0 {
		arguments = args // json.RawMessage marshals as-is
	}
	res, err := s.session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: arguments})
	if err != nil {
		return tools.Result{}, err
	}
	if res.NeedsInput() {
		return tools.Result{
			Text:    "This tool asked for extra user input, which Gotong does not support yet.",
			IsError: true,
		}, nil
	}
	text, images := flatten(res)
	return tools.Result{Text: text, IsError: res.IsError, Images: images}, nil
}

// Limits for pictures from tools: they go to the model (which pays per
// picture) and are kept with the reply.
const (
	MaxToolImages     = 3
	MaxToolImageBytes = 4 << 20
)

var toolImageTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/webp": true, "image/gif": true}

// Close stops the server connection (and the process, for stdio).
func (s *Server) Close() error { return s.session.Close() }

// flatten turns a tool result into text for the model, and the pictures
// that come with it.
func flatten(res *mcp.CallToolResult) (string, []tools.Image) {
	var parts []string
	var images []tools.Image
	for _, c := range res.Content {
		switch v := c.(type) {
		case *mcp.TextContent:
			parts = append(parts, v.Text)
		case *mcp.ImageContent:
			switch {
			case !toolImageTypes[v.MIMEType]:
				parts = append(parts, fmt.Sprintf("[image %s, %d bytes, not shown: Gotong shows PNG, JPEG, WebP and GIF]", v.MIMEType, len(v.Data)))
			case len(v.Data) > MaxToolImageBytes:
				parts = append(parts, fmt.Sprintf("[image %s, %d bytes, not shown: larger than %d MB; take a smaller one]", v.MIMEType, len(v.Data), MaxToolImageBytes>>20))
			case len(images) >= MaxToolImages:
				parts = append(parts, fmt.Sprintf("[image %s, not shown: at most %d pictures per tool call]", v.MIMEType, MaxToolImages))
			default:
				images = append(images, tools.Image{MIME: v.MIMEType, Data: v.Data})
				parts = append(parts, fmt.Sprintf("[picture %d: %s, %d KB]", len(images), v.MIMEType, (len(v.Data)+1023)/1024))
			}
		case *mcp.AudioContent:
			parts = append(parts, fmt.Sprintf("[audio %s, not shown]", v.MIMEType))
		case *mcp.ResourceLink:
			parts = append(parts, fmt.Sprintf("[resource link %s: %s]", v.Name, v.URI))
		case *mcp.EmbeddedResource:
			if v.Resource != nil && v.Resource.Text != "" {
				parts = append(parts, v.Resource.Text)
			} else if v.Resource != nil {
				parts = append(parts, fmt.Sprintf("[embedded resource %s, not shown]", v.Resource.URI))
			}
		default:
			parts = append(parts, fmt.Sprintf("[%T content, not shown]", c))
		}
	}
	if len(parts) == 0 && res.StructuredContent != nil {
		if b, err := json.Marshal(res.StructuredContent); err == nil {
			parts = append(parts, string(b))
		}
	}
	return strings.Join(parts, "\n"), images
}

// Pool owns all configured servers. Add it to a tools.Multi with AddTo.
type Pool struct {
	mu      sync.Mutex
	servers map[string]*Server
	Errors  map[string]error // servers that failed to start
}

// Start connects to every enabled server in cfg. Servers that fail are
// recorded in Errors instead of stopping the whole app.
func Start(ctx context.Context, cfg Config, timeout time.Duration) *Pool {
	p := &Pool{servers: map[string]*Server{}, Errors: map[string]error{}}
	var wg sync.WaitGroup
	for name, sc := range cfg.MCPServers {
		if sc.Disabled {
			continue
		}
		wg.Add(1)
		go func(name string, sc ServerConfig) {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			s, err := Connect(cctx, name, sc)
			p.mu.Lock()
			defer p.mu.Unlock()
			if err != nil {
				p.Errors[name] = err
				return
			}
			p.servers[name] = s
		}(name, sc)
	}
	wg.Wait()
	return p
}

// Restart (re)connects one server and swaps it in m. A failure is recorded
// in Errors and returned; the old connection is closed either way.
func (p *Pool) Restart(ctx context.Context, name string, sc ServerConfig, m *tools.Multi, timeout time.Duration) error {
	p.Remove(name, m)
	if sc.Disabled {
		return nil
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	s, err := Connect(cctx, name, sc)
	p.mu.Lock()
	defer p.mu.Unlock()
	if err != nil {
		p.Errors[name] = err
		return err
	}
	p.servers[name] = s
	m.Add(name, s)
	return nil
}

// Remove disconnects one server and removes it from m.
func (p *Pool) Remove(name string, m *tools.Multi) {
	m.Remove(name)
	p.mu.Lock()
	s := p.servers[name]
	delete(p.servers, name)
	delete(p.Errors, name)
	p.mu.Unlock()
	if s != nil {
		_ = s.Close()
	}
}

// ErrorsCopy returns the servers that failed to start, with their errors.
func (p *Pool) ErrorsCopy() map[string]error {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make(map[string]error, len(p.Errors))
	for k, v := range p.Errors {
		out[k] = v
	}
	return out
}

// Status reports whether a server is connected, or its last error.
// Fail records why a server was not started (its config can't be used).
func (p *Pool) Fail(name string, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.Errors[name] = err
}

func (p *Pool) Status(name string) (running bool, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, running = p.servers[name]
	return running, p.Errors[name]
}

// SaveConfig writes the MCP config file (mode 0600: it can hold tokens).
func SaveConfig(path string, c Config) error {
	if c.MCPServers == nil {
		c.MCPServers = map[string]ServerConfig{}
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// AddTo registers every connected server in m, under its config name.
func (p *Pool) AddTo(m *tools.Multi) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for name, s := range p.servers {
		m.Add(name, s)
	}
}

// Names returns the connected server names.
func (p *Pool) Names() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]string, 0, len(p.servers))
	for n := range p.servers {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Close stops all servers.
func (p *Pool) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, s := range p.servers {
		_ = s.Close()
	}
}

// headerTransport adds the server's own headers (often a Bearer token)
// only to requests for the configured scheme and host, so a redirect to
// another host (or from https to http) doesn't get the token.
type headerTransport struct {
	headers      map[string]string
	scheme, host string
	base         http.RoundTripper
}

func (t headerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if !strings.EqualFold(r.URL.Scheme, t.scheme) || !strings.EqualFold(r.URL.Host, t.host) {
		return t.base.RoundTrip(r)
	}
	r = r.Clone(r.Context())
	for k, v := range t.headers {
		r.Header.Set(k, v)
	}
	return t.base.RoundTrip(r)
}

// prefixWriter forwards MCP server stderr (its logs) to our stderr with a prefix.
type prefixWriter struct{ prefix string }

func (w *prefixWriter) Write(p []byte) (int, error) {
	for _, line := range strings.Split(strings.TrimRight(string(p), "\n"), "\n") {
		fmt.Fprintln(os.Stderr, w.prefix+line)
	}
	return len(p), nil
}

// privateEnv lists Gotong's own secrets that may be in the server's
// environment. MCP servers are often third-party programs, so they don't
// get them, unless the server's own settings set them (cfg.Env).
var privateEnv = map[string]bool{"OPENROUTER_API_KEY": true, "TAVILY_API_KEY": true}

// ChildEnv is the environment for an MCP server process: the server's
// environment without Gotong's secrets, plus the server's own settings.
func ChildEnv(parent []string, own map[string]string) []string {
	env := make([]string, 0, len(parent)+len(own))
	for _, kv := range parent {
		k, _, _ := strings.Cut(kv, "=")
		if privateEnv[strings.ToUpper(k)] {
			continue
		}
		env = append(env, kv)
	}
	for k, v := range own {
		env = append(env, k+"="+v)
	}
	return env
}
