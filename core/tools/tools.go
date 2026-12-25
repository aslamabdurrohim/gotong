// Package tools defines the ToolHost abstraction agents use to call tools,
// independent of where the tools live (MCP servers, built-in Go functions).
package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Tool is a tool an agent can call.
type Tool struct {
	Name        string          // name exposed to the model (unique within a Host)
	Description string          //
	InputSchema json.RawMessage // JSON Schema object for the arguments
	Source      string          // where it comes from, e.g. MCP server name or "builtin"
	// Timeout, if longer than the runner's default, is how long one call
	// of this tool may take (for tools that run builds or other programs).
	Timeout time.Duration `json:"-"`
}

// Result is the outcome of a tool call, already flattened to text for the model.
type Result struct {
	Text    string
	IsError bool // the tool ran but reported a failure
	// Images the tool returned (a browser screenshot). The model gets them
	// in a message after the tool results, when it can see pictures; the
	// app shows them on the tool's card.
	Images []Image
}

// Image is a picture a tool returned.
type Image struct {
	MIME string // image/png, image/jpeg, image/webp or image/gif
	Data []byte
}

// Host lists and calls tools. Think of it as a USB hub: the agent does not
// care which device (MCP server, built-in function) a tool is plugged into.
type Host interface {
	List(ctx context.Context) ([]Tool, error)
	Call(ctx context.Context, name string, args json.RawMessage) (Result, error)
}

// EmptySchema is used when a tool declares no input schema.
var EmptySchema = json.RawMessage(`{"type":"object","properties":{}}`)

// ---- Built-in Go functions ----------------------------------------------

// FuncTool is a tool implemented as a Go function.
type FuncTool struct {
	Tool
	Fn func(ctx context.Context, args json.RawMessage) (string, error)
	// WithImages, if set, is used in place of Fn: for tools that return
	// pictures too (make_picture).
	WithImages func(ctx context.Context, args json.RawMessage) (Result, error)
	// Available, if set, hides the tool from List when it returns false
	// (for example tools that only make sense in some conversations).
	Available func(ctx context.Context) bool
}

// FuncHost serves tools implemented in Go. A returned error becomes
// Result{IsError: true}, so the model can see it and react.
type FuncHost struct {
	mu    sync.RWMutex
	tools map[string]FuncTool
}

// NewFuncHost creates a FuncHost with the given tools.
func NewFuncHost(ts ...FuncTool) *FuncHost {
	h := &FuncHost{tools: map[string]FuncTool{}}
	for _, t := range ts {
		h.Add(t)
	}
	return h
}

// Add registers (or replaces) a tool.
func (h *FuncHost) Add(t FuncTool) {
	if t.Source == "" {
		t.Source = "builtin"
	}
	if len(t.InputSchema) == 0 {
		t.InputSchema = EmptySchema
	}
	h.mu.Lock()
	h.tools[t.Name] = t
	h.mu.Unlock()
}

// Remove unregisters a tool; it disappears from the next List.
func (h *FuncHost) Remove(name string) {
	h.mu.Lock()
	delete(h.tools, name)
	h.mu.Unlock()
}

// Has reports whether a tool is registered.
func (h *FuncHost) Has(name string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	_, ok := h.tools[name]
	return ok
}

func (h *FuncHost) List(ctx context.Context) ([]Tool, error) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]Tool, 0, len(h.tools))
	for _, t := range h.tools {
		if t.Available != nil && !t.Available(ctx) {
			continue
		}
		out = append(out, t.Tool)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (h *FuncHost) Call(ctx context.Context, name string, args json.RawMessage) (Result, error) {
	h.mu.RLock()
	t, ok := h.tools[name]
	h.mu.RUnlock()
	if !ok {
		return Result{}, fmt.Errorf("unknown tool %q", name)
	}
	if t.WithImages != nil {
		r, err := t.WithImages(ctx, args)
		if err != nil {
			return Result{Text: err.Error(), IsError: true}, nil
		}
		return r, nil
	}
	text, err := t.Fn(ctx, args)
	if err != nil {
		return Result{Text: err.Error(), IsError: true}, nil
	}
	return Result{Text: text}, nil
}

// Builtins returns a few harmless tools, useful to test tool calling
// without any MCP server.
func Builtins() *FuncHost {
	return NewFuncHost(FuncTool{
		Tool: Tool{
			Name:        "current_time",
			Description: "Get the current date and time. Optionally pass an IANA time zone like Asia/Jakarta.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"timezone":{"type":"string","description":"IANA time zone, e.g. Asia/Jakarta"}}}`),
		},
		Fn: func(_ context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Timezone string `json:"timezone"`
			}
			_ = json.Unmarshal(args, &in)
			loc := time.Local
			if in.Timezone != "" {
				l, err := time.LoadLocation(in.Timezone)
				if err != nil {
					return "", fmt.Errorf("unknown time zone %q", in.Timezone)
				}
				loc = l
			}
			return time.Now().In(loc).Format("Monday, 2 January 2006 15:04:05 MST"), nil
		},
	})
}

// ---- Combining hosts ------------------------------------------------------

// Multi combines several named hosts into one. Tool names are prefixed with
// the host name ("github__create_issue") so two servers can expose tools
// with the same name. Names are sanitized to fit the OpenAI/OpenRouter rule
// ^[a-zA-Z0-9_-]{1,64}$.
type Multi struct {
	mu     sync.RWMutex
	hosts  map[string]Host
	routes map[string]route // exposed name -> host + original name
}

type route struct {
	host     string
	original string
}

// NewMulti creates an empty Multi host.
func NewMulti() *Multi {
	return &Multi{hosts: map[string]Host{}, routes: map[string]route{}}
}

// Add registers a host under a name.
func (m *Multi) Add(name string, h Host) {
	m.mu.Lock()
	m.hosts[name] = h
	m.mu.Unlock()
}

// Remove unregisters a host; its tools disappear from the next List.
func (m *Multi) Remove(name string) {
	m.mu.Lock()
	delete(m.hosts, name)
	for n, r := range m.routes {
		if r.host == name {
			delete(m.routes, n)
		}
	}
	m.mu.Unlock()
}

// List lists tools of all hosts. A failing host is skipped and reported in
// the returned error, while the tools of healthy hosts are still returned.
func (m *Multi) List(ctx context.Context) ([]Tool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	names := make([]string, 0, len(m.hosts))
	for n := range m.hosts {
		names = append(names, n)
	}
	sort.Strings(names)

	var out []Tool
	var errs []string
	routes := map[string]route{}
	for _, hn := range names {
		ts, err := m.hosts[hn].List(ctx)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", hn, err))
			continue
		}
		for _, t := range ts {
			exposed := ExposedName(hn, t.Name)
			if _, dup := routes[exposed]; dup {
				continue
			}
			routes[exposed] = route{host: hn, original: t.Name}
			if t.Source == "" {
				t.Source = hn
			}
			t.Name = exposed
			out = append(out, t)
		}
	}
	// Keep earlier routes of hosts that are still here: a tool can be
	// hidden from one list (FuncTool.Available) while another run, which
	// listed it, still calls it.
	for name, r := range m.routes {
		if _, ok := routes[name]; !ok && m.hosts[r.host] != nil {
			routes[name] = r
		}
	}
	m.routes = routes
	if len(errs) > 0 {
		return out, fmt.Errorf("some tool servers failed: %s", strings.Join(errs, "; "))
	}
	return out, nil
}

// Call routes a call to the right host. List must have been called first.
func (m *Multi) Call(ctx context.Context, name string, args json.RawMessage) (Result, error) {
	m.mu.RLock()
	r, ok := m.routes[name]
	var h Host
	if ok {
		h = m.hosts[r.host]
	}
	m.mu.RUnlock()
	if !ok || h == nil {
		return Result{}, fmt.Errorf("unknown tool %q", name)
	}
	return h.Call(ctx, r.original, args)
}

var invalidName = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

// ExposedName builds the model-facing tool name "<host>__<tool>".
func ExposedName(host, tool string) string {
	n := invalidName.ReplaceAllString(host, "_") + "__" + invalidName.ReplaceAllString(tool, "_")
	if len(n) > 64 {
		n = n[:64]
	}
	return n
}
