// The model client: one Client for OpenRouter, local servers, Anthropic and
// the providers added in Settings (see conns.go, anthropic.go, local.go).

package llm

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// DefaultBaseURL is OpenRouter's API root.
const DefaultBaseURL = "https://openrouter.ai/api/v1"

// Client talks to OpenRouter. The zero value is not usable; set at least APIKey.
type Client struct {
	BaseURL  string       // defaults to DefaultBaseURL
	APIKey   string       // OpenRouter key (sk-or-...)
	AppTitle string       // optional attribution header (X-OpenRouter-Title / X-Title)
	AppURL   string       // optional attribution header (HTTP-Referer)
	HTTP     *http.Client // defaults to a client with no overall timeout (streams can be long)

	MaxRetries    int           // retries before the stream starts; default 2
	MaxRetryAfter time.Duration // cap on waiting for Retry-After; default 30s

	// IdleTimeout stops a request when no data arrived for this long
	// (OpenRouter sends keep-alive comments while a model is thinking, so
	// silence means a stuck connection). Default DefaultIdleTimeout.
	IdleTimeout time.Duration

	// ReadsPDFs reports whether a model reads PDFs itself (OpenRouter's
	// "file" input). Those models get the PDF as it is (paid as input
	// tokens), so they also see pictures and layout. Other models, or all
	// when this is nil, get the free text reader (FreePDFEngine).
	ReadsPDFs func(model string) bool
	// PDFEngine is the reader for the other models (default FreePDFEngine).
	PDFEngine func() string

	// AnthropicURL is the Anthropic API root (default DefaultAnthropicURL;
	// tests use a fake server).
	AnthropicURL string

	// PriceOf gives a Chat Completions provider's price for a model (the
	// provider sends no cost). nil or not found: the cost counts as 0.
	PriceOf func(provider, model string) (ChatPrice, bool)

	keyMu     sync.RWMutex
	newKey    string          // set by SetAPIKey while requests may be running
	keySet    bool            // SetAPIKey was called (newKey wins, also when empty)
	claudeKey string          // the Anthropic API key, for claude/… models
	conns     map[string]Conn // set by SetConns: connections by ID
	locals    []LocalServer   // set by SetLocalServers; none = local models are off
}

// ErrNoKey: an OpenRouter model was asked for while the server runs with
// local models only (no OpenRouter key yet).
var ErrNoKey = errors.New("no OpenRouter key: add one on the server's setup page, or give this agent a local model (local/…)")

// SetAPIKey replaces the key for the next requests. Safe while requests run.
func (c *Client) SetAPIKey(key string) {
	c.keyMu.Lock()
	c.newKey, c.keySet = key, true
	c.keyMu.Unlock()
}

// HasKey reports whether an OpenRouter key is set. Without one, only local
// models can run.
func (c *Client) HasKey() bool { return c.apiKey() != "" }

func (c *Client) apiKey() string {
	c.keyMu.RLock()
	defer c.keyMu.RUnlock()
	if c.keySet {
		return c.newKey
	}
	return c.APIKey
}

// DefaultIdleTimeout is used when Client.IdleTimeout is zero.
const DefaultIdleTimeout = 2 * time.Minute

// ErrIdle means the connection went silent and the request was stopped.
var ErrIdle = errors.New("no data from OpenRouter")

func (c *Client) baseURL() string {
	if c.BaseURL != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return DefaultBaseURL
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

// endpoint is where one request goes: OpenRouter, or the local server.
type endpoint struct {
	base, key string
	local     bool
}

func (c *Client) openRouter() endpoint { return endpoint{base: c.baseURL(), key: c.apiKey()} }

func (c *Client) newRequest(ctx context.Context, method string, ep endpoint, path string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, ep.base+path, body)
	if err != nil {
		return nil, err
	}
	if ep.key != "" {
		req.Header.Set("Authorization", "Bearer "+ep.key)
	}
	if ep.local {
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		return req, nil // no OpenRouter headers for a local server
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.AppURL != "" {
		req.Header.Set("HTTP-Referer", c.AppURL)
	}
	if c.AppTitle != "" {
		req.Header.Set("X-OpenRouter-Title", c.AppTitle)
		req.Header.Set("X-Title", c.AppTitle)
	}
	return req, nil
}
