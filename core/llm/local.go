// Local model servers (Ollama, LM Studio, llama.cpp …): "local/<model>" on the
// first one, "local@<name>/<model>" on the others.

package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// LocalPrefix marks a model served by the first local OpenAI-compatible
// server (Ollama, LM Studio, llama.cpp …), for example "local/llama3.2".
// Models on another local server are "local@<name>/<model>", for example
// "local@pc2/qwen3:8b". Everything else goes to OpenRouter.
const LocalPrefix = "local/"

// localAt starts the model IDs of the other local servers.
const localAt = "local@"

// LocalServer is one local model server. The first one has no name (its
// models are local/…); the others have a short name (local@name/…).
type LocalServer struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// LocalModelPrefix is the start of the model IDs of the server named name.
func LocalModelPrefix(name string) string {
	if name == "" {
		return LocalPrefix
	}
	return localAt + name + "/"
}

// SplitLocal splits a local model ID into its server's name ("" for the
// first server) and the model's own name on that server.
func SplitLocal(model string) (server, name string, ok bool) {
	if strings.HasPrefix(model, LocalPrefix) {
		return "", model[len(LocalPrefix):], true
	}
	if rest, found := strings.CutPrefix(model, localAt); found {
		if server, name, found = strings.Cut(rest, "/"); found && server != "" && name != "" {
			return server, name, true
		}
	}
	return "", "", false
}

// LocalIdleTimeout replaces IdleTimeout for local models: loading a large
// model can take minutes before the first word, without any keep-alive.
const LocalIdleTimeout = 10 * time.Minute

// IsLocal reports whether model is served by a local server.
func IsLocal(model string) bool { _, _, ok := SplitLocal(model); return ok }

// ErrNoLocal means a local model was asked for but no address is set.
var ErrNoLocal = errors.New("local models are off: set the local models address in Settings")

// SetLocalServers sets the local model servers; the first one serves
// local/… (an empty URL there: those are off). Safe while requests run.
func (c *Client) SetLocalServers(ss []LocalServer) {
	out := make([]LocalServer, 0, len(ss))
	for _, s := range ss {
		out = append(out, LocalServer{Name: s.Name, URL: strings.TrimRight(strings.TrimSpace(s.URL), "/")})
	}
	c.keyMu.Lock()
	c.locals = out
	c.keyMu.Unlock()
}

// LocalServers returns the local model servers.
func (c *Client) LocalServers() []LocalServer {
	c.keyMu.RLock()
	defer c.keyMu.RUnlock()
	return append([]LocalServer(nil), c.locals...)
}

// SetLocalURL sets the first local server's base URL (for example
// http://127.0.0.1:11434/v1) and keeps the others. "" turns it off.
func (c *Client) SetLocalURL(u string) {
	ss := c.LocalServers()
	if len(ss) == 0 {
		ss = []LocalServer{{}}
	}
	ss[0] = LocalServer{URL: u}
	c.SetLocalServers(ss)
}

// LocalURL returns the first local server's base URL ("" = off).
func (c *Client) LocalURL() string {
	c.keyMu.RLock()
	defer c.keyMu.RUnlock()
	if len(c.locals) == 0 {
		return ""
	}
	return c.locals[0].URL
}

// localBase returns the URL of the local server named name.
func (c *Client) localBase(name string) (string, error) {
	for _, s := range c.LocalServers() {
		if s.Name == name {
			if s.URL == "" {
				break
			}
			return s.URL, nil
		}
	}
	if name == "" {
		return "", ErrNoLocal
	}
	return "", fmt.Errorf("no local model server named %q: add it in Settings → Local models", name)
}

// ListLocalModels returns the models of the first local server, with IDs
// prefixed by LocalPrefix. The server decides which support tools.
func (c *Client) ListLocalModels(ctx context.Context) ([]Model, error) {
	return c.ListLocalModelsOn(ctx, "")
}

// ListLocalModelsOn returns the models of the local server named name,
// with IDs prefixed by LocalModelPrefix(name).
func (c *Client) ListLocalModelsOn(ctx context.Context, name string) ([]Model, error) {
	base, err := c.localBase(name)
	if err != nil {
		return nil, err
	}
	ms, err := c.listModels(ctx, endpoint{base: base, local: true}, "/models")
	if err != nil {
		return nil, err
	}
	for i := range ms {
		ms[i].ID = LocalModelPrefix(name) + ms[i].ID
		if ms[i].Name == "" {
			ms[i].Name = ms[i].ID
		}
	}
	return ms, nil
}

// LocalContexts asks the first local server which models are loaded and
// with how many tokens of context; see LocalContextsOn.
func (c *Client) LocalContexts(ctx context.Context) (map[string]int, error) {
	return c.LocalContextsOn(ctx, "")
}

// LocalContextsOn asks a local server how many tokens of context each
// loaded model runs with: what it was loaded with, which is often far less
// than what the model could take (LM Studio and Ollama load 4,096 by
// default). Ollama says it in /api/ps, LM Studio in /api/v0/models
// (loaded_context_length), llama.cpp in /props (one model per server).
// Models that aren't loaded are left out; a server that says nothing gives
// an empty map and an error.
func (c *Client) LocalContextsOn(ctx context.Context, name string) (map[string]int, error) {
	m, err := c.ollamaContexts(ctx, name)
	if err == nil && len(m) > 0 {
		return m, nil
	}
	if m2, err2 := c.lmStudioContexts(ctx, name); err2 == nil && len(m2) > 0 {
		return m2, nil
	}
	if m3, err3 := c.llamaCppContexts(ctx, name); err3 == nil && len(m3) > 0 {
		return m3, nil
	}
	return m, err
}

// lmStudioContexts reads LM Studio's own model list (/api/v0/models).
func (c *Client) lmStudioContexts(ctx context.Context, name string) (map[string]int, error) {
	base, err := c.localBase(name)
	if err != nil {
		return nil, err
	}
	var out struct {
		Data []struct {
			ID                  string `json:"id"`
			State               string `json:"state"`
			LoadedContextLength int    `json:"loaded_context_length"`
		} `json:"data"`
	}
	if err := c.getLocalJSON(ctx, strings.TrimSuffix(base, "/v1"), "/api/v0/models", &out); err != nil {
		return nil, err
	}
	m := map[string]int{}
	for _, x := range out.Data {
		if x.State == "loaded" && x.LoadedContextLength > 0 {
			m[LocalModelPrefix(name)+x.ID] = x.LoadedContextLength
		}
	}
	return m, nil
}

// llamaCppContexts reads llama.cpp's /props: the context one request may
// use. A plain llama.cpp server runs one model, so it counts for the one
// model the server lists. (In router mode, with several models, the model
// list itself gives each model's context_length.)
func (c *Client) llamaCppContexts(ctx context.Context, name string) (map[string]int, error) {
	base, err := c.localBase(name)
	if err != nil {
		return nil, err
	}
	var out struct {
		Settings struct {
			NCtx int `json:"n_ctx"`
		} `json:"default_generation_settings"`
	}
	if err := c.getLocalJSON(ctx, strings.TrimSuffix(base, "/v1"), "/props", &out); err != nil {
		return nil, err
	}
	if out.Settings.NCtx <= 0 {
		return nil, nil
	}
	ms, err := c.ListLocalModelsOn(ctx, name)
	if err != nil || len(ms) != 1 {
		return nil, err
	}
	return map[string]int{ms[0].ID: out.Settings.NCtx}, nil
}

// getLocalJSON GETs a local server's own API.
func (c *Client) getLocalJSON(ctx context.Context, base, path string, out any) error {
	req, err := c.newRequest(ctx, http.MethodGet, endpoint{base: base, local: true}, path, nil)
	if err != nil {
		return err
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return readHTTPError(resp)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out)
}

// ollamaContexts reads Ollama's own /api/ps (the loaded models).
func (c *Client) ollamaContexts(ctx context.Context, name string) (map[string]int, error) {
	base, err := c.localBase(name)
	if err != nil {
		return nil, err
	}
	base = strings.TrimSuffix(base, "/v1")
	req, err := c.newRequest(ctx, http.MethodGet, endpoint{base: base, local: true}, "/api/ps", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, readHTTPError(resp)
	}
	var out struct {
		Models []struct {
			Name          string `json:"name"`
			ContextLength int    `json:"context_length"`
		} `json:"models"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("decode /api/ps: %w", err)
	}
	m := map[string]int{}
	for _, x := range out.Models {
		if x.ContextLength > 0 {
			m[LocalModelPrefix(name)+x.Name] = x.ContextLength
		}
	}
	return m, nil
}

// LocalCapabilitiesOn asks an Ollama server what a model can do (Ollama's
// own POST /api/show): for example "completion", "tools", "vision". model is
// the server's own name for it (without the local/ prefix). Other local
// servers don't have it: then err is set.
func (c *Client) LocalCapabilitiesOn(ctx context.Context, name, model string) ([]string, error) {
	base, err := c.localBase(name)
	if err != nil {
		return nil, err
	}
	base = strings.TrimSuffix(base, "/v1")
	body, _ := json.Marshal(map[string]string{"model": model})
	req, err := c.newRequest(ctx, http.MethodPost, endpoint{base: base, local: true}, "/api/show", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, readHTTPError(resp)
	}
	var out struct {
		Capabilities []string `json:"capabilities"`
	}
	// The answer also has the model's template and settings; 4 MB is plenty.
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("decode /api/show: %w", err)
	}
	return out.Capabilities, nil
}
