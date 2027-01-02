package app

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/llm"
)

// LocalServerStatus is one local model server and what it offers.
type LocalServerStatus struct {
	Name   string   `json:"name"`            // "" for the first server
	URL    string   `json:"url"`             // "" = off
	Models []string `json:"models"`          // IDs to use, e.g. "local/llama3.2", "local@pc2/qwen3:8b"
	Error  string   `json:"error,omitempty"` // the server could not be reached
	// Contexts: tokens of context of the models the server has loaded now
	// (Ollama only; empty for other servers or before a model is used).
	Contexts map[string]int `json:"contexts,omitempty"`
	// SmallContext lists loaded models with less context than agents with
	// tools need (SmallContextTokens).
	SmallContext []string `json:"smallContext,omitempty"`

	listed []llm.Model // what the server listed (for the model picker)
}

// LocalModels is the local model servers and what they offer. The fields
// outside Servers describe the first server (older apps read only those).
type LocalModels struct {
	LocalServerStatus
	Servers []LocalServerStatus `json:"servers"`
}

// MaxLocalServers limits the list in Settings.
const MaxLocalServers = 8

var localNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,23}$`)

// SmallContextTokens: below this, the instructions, tool list and recent
// messages of an agent with tools may not fit, and Ollama silently drops
// the start of the conversation.
const SmallContextTokens = 16000

func toLLMServers(ss []config.LocalServer) []llm.LocalServer {
	out := make([]llm.LocalServer, len(ss))
	for i, s := range ss {
		out[i] = llm.LocalServer{Name: s.Name, URL: s.URL}
	}
	return out
}

// LocalModels returns the servers and asks each for its models (at the
// same time, so one slow server doesn't hold up the others).
func (a *App) LocalModels(ctx context.Context) LocalModels {
	servers := a.LLM.LocalServers()
	if len(servers) == 0 {
		servers = []llm.LocalServer{{}}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out := LocalModels{Servers: make([]LocalServerStatus, len(servers))}
	var wg sync.WaitGroup
	for i, srv := range servers {
		wg.Add(1)
		go func(i int, srv llm.LocalServer) {
			defer wg.Done()
			out.Servers[i] = a.localStatus(ctx, srv)
		}(i, srv)
	}
	wg.Wait()
	out.LocalServerStatus = out.Servers[0]
	return out
}

func (a *App) localStatus(ctx context.Context, srv llm.LocalServer) LocalServerStatus {
	st := LocalServerStatus{Name: srv.Name, URL: srv.URL, Models: []string{}}
	if srv.URL == "" {
		return st
	}
	ms, err := a.LLM.ListLocalModelsOn(ctx, srv.Name)
	if err != nil {
		st.Error = err.Error()
		return st
	}
	st.listed = ms
	for _, m := range ms {
		st.Models = append(st.Models, m.ID)
	}
	if ctxs, err := a.LLM.LocalContextsOn(ctx, srv.Name); err == nil && len(ctxs) > 0 {
		st.Contexts = ctxs
		for _, id := range st.Models {
			if n, ok := ctxs[id]; ok && n < SmallContextTokens {
				st.SmallContext = append(st.SmallContext, id)
			}
		}
	}
	return st
}

// SetLocalModels saves the first local server's address ("" turns it off),
// keeps the others, and reports what they offer.
func (a *App) SetLocalModels(ctx context.Context, raw string) (LocalModels, error) {
	raw, err := CheckLocalURL(raw)
	if err != nil {
		return a.LocalModels(ctx), err
	}
	ss := a.settingsLocals()
	if len(ss) == 0 {
		ss = []config.LocalServer{{}}
	}
	ss[0].URL = raw
	return a.saveLocals(ctx, ss)
}

// SetLocalServers saves the whole list of local model servers: the first
// one (no name; empty address = off) and the others (a short name and an
// address each). It reports what they offer.
func (a *App) SetLocalServers(ctx context.Context, in []config.LocalServer) (LocalModels, error) {
	ss, err := CheckLocalServers(in)
	if err != nil {
		return a.LocalModels(ctx), err
	}
	return a.saveLocals(ctx, ss)
}

// CheckLocalServers tidies and checks a list of local model servers.
func CheckLocalServers(in []config.LocalServer) ([]config.LocalServer, error) {
	if len(in) == 0 {
		in = []config.LocalServer{{}}
	}
	if len(in) > MaxLocalServers {
		return nil, fmt.Errorf("at most %d local model servers", MaxLocalServers)
	}
	out := make([]config.LocalServer, 0, len(in))
	seen := map[string]bool{}
	for i, s := range in {
		u, err := CheckLocalURL(s.URL)
		if err != nil {
			return nil, err
		}
		name := strings.ToLower(strings.TrimSpace(s.Name))
		if i == 0 {
			out = append(out, config.LocalServer{URL: u}) // the first one has no name: local/…
			continue
		}
		switch {
		case !localNameRE.MatchString(name):
			return nil, fmt.Errorf("server name %q: use up to 24 lowercase letters, digits and - (for example pc2)", s.Name)
		case seen[name]:
			return nil, fmt.Errorf("two servers are named %q", name)
		case u == "":
			return nil, fmt.Errorf("server %q: give its address, or remove it", name)
		}
		seen[name] = true
		out = append(out, config.LocalServer{Name: name, URL: u})
	}
	return out, nil
}

func (a *App) settingsLocals() []config.LocalServer {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	return a.settings.Locals()
}

func (a *App) saveLocals(ctx context.Context, ss []config.LocalServer) (LocalModels, error) {
	a.settingsMu.Lock()
	if fresh, err := config.LoadSettings(a.dir); err == nil {
		a.settings = fresh
	}
	a.settings.SetLocals(ss)
	err := config.SaveSettings(a.dir, a.settings)
	a.settingsMu.Unlock()
	if err != nil {
		return a.LocalModels(ctx), err
	}
	a.LLM.SetLocalServers(toLLMServers(ss))
	a.vision.clear() // a name may now point to another server
	return a.LocalModels(ctx), nil
}

// localOptions lists the local models for the model picker (servers that
// are off or can't be reached add nothing; Settings shows why).
func (a *App) localOptions(ctx context.Context) []ModelOption {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var out []ModelOption
	for _, st := range a.LocalModels(ctx).Servers {
		where := "local, free"
		if st.Name != "" {
			where = "on " + st.Name + ", free"
		}
		opts := make([]ModelOption, len(st.listed))
		var wg sync.WaitGroup
		for i, m := range st.listed {
			wg.Add(1)
			go func(i int, m llm.Model) { // ask about each model at the same time
				defer wg.Done()
				_, name, _ := llm.SplitLocal(m.ID)
				o := ModelOption{ID: m.ID, ContextLength: m.ContextLength, Images: a.localSeesImages(ctx, m.ID), Conn: llm.ConnOf(m.ID), ConnName: localConnName(st.Name)}
				if n := st.Contexts[m.ID]; n > 0 {
					// What it is loaded with now, often far less than it could take.
					o.ContextLength = n
				}
				label := where
				if o.Images {
					label += ", sees images"
				}
				o.Name = name + " (" + label + ")"
				opts[i] = o
			}(i, m)
		}
		wg.Wait()
		out = append(out, opts...)
	}
	return out
}

// CheckLocalURL tidies and checks a local model server address ("" is
// allowed: local models off).
func CheckLocalURL(raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw != "" {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
			return "", errors.New("use an address like http://127.0.0.1:11434/v1")
		}
	}
	return raw, nil
}

// SaveLocalURL stores the local model server address in the settings file
// of dir, for a server that is not running its agents yet (no key).
func SaveLocalURL(dir, raw string) (string, error) {
	raw, err := CheckLocalURL(raw)
	if err != nil {
		return "", err
	}
	s, err := config.LoadSettings(dir)
	if err != nil {
		return "", err
	}
	ss := s.Locals()
	if len(ss) == 0 {
		ss = []config.LocalServer{{}}
	}
	ss[0].URL = raw
	s.SetLocals(ss)
	return raw, config.SaveSettings(dir, s)
}

// localConnName names a local server in the model picker's first step.
func localConnName(server string) string {
	if server == "" {
		return "Local models"
	}
	return "Local: " + server
}
