package backend

import (
	"html"
	"log"
	"net/http"

	"github.com/aslamabdurrohim/gotong/core/app"
)

// ---- One-tap connections (OAuth sign-in to MCP servers) ----

// MCPCatalog lists the apps "Connect an app" offers.
func (c *Backend) MCPCatalog() ([]app.CatalogApp, error) {
	core, err := c.appCore()
	if err != nil {
		return nil, err
	}
	return core.MCPCatalog()
}

// StartMCPSignIn starts signing in to an OAuth MCP server. base is the
// address the calling app uses for this server; the sign-in page sends the
// browser back there.
func (c *Backend) StartMCPSignIn(name, base string) (app.SignInStart, error) {
	core, err := c.appCore()
	if err != nil {
		return app.SignInStart{}, err
	}
	return core.StartMCPSignIn(name, base)
}

// SignOutMCP forgets an MCP server's sign-in.
func (c *Backend) SignOutMCP(name string) (app.MCPServer, error) {
	core, err := c.appCore()
	if err != nil {
		return app.MCPServer{}, err
	}
	return core.SignOutMCP(name)
}

// OAuthCallback is the page an app's sign-in sends the browser back to
// (app.OAuthCallbackPath). It has no device token: the one-time state is the
// proof, and it only finishes a sign-in that an app of yours started. It is
// hidden from RPC (api.Hidden). Nothing from the address is shown back on
// the page, only the server's own name.
func (c *Backend) OAuthCallback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.Header().Set("X-Frame-Options", "DENY")
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	core, err := c.appCore()
	if err != nil {
		writeSignInPage(w, http.StatusServiceUnavailable, "Gotong isn't ready", "Try again in a moment.")
		return
	}
	q := r.URL.Query()
	name, err := core.FinishMCPSignIn(q.Get("state"), q.Get("code"), q.Get("iss"), q.Get("error"))
	if err != nil {
		if name != "" {
			log.Printf("sign-in to MCP server %q did not finish: %v", name, err)
		}
		writeSignInPage(w, http.StatusBadRequest, "Sign-in did not finish", "Gotong: "+err.Error()+". Go back to Gotong and press Sign in again.")
		return
	}
	log.Printf("sign-in to MCP server %q: the browser came back", name)
	writeSignInPage(w, http.StatusOK, "Signed in to "+name, "Gotong is connecting now. You can close this page and go back to Gotong.")
}

func writeSignInPage(w http.ResponseWriter, code int, title, text string) {
	w.WriteHeader(code)
	_, _ = w.Write([]byte(`<!doctype html><html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1"><title>` + html.EscapeString(title) + `</title>
<style>body{font:16px/1.5 system-ui,sans-serif;max-width:32em;margin:15vh auto;padding:0 1.2em;color:#222}
@media (prefers-color-scheme:dark){body{background:#111;color:#eee}}</style></head>
<body><h1>` + html.EscapeString(title) + `</h1><p>` + html.EscapeString(text) + `</p></body></html>`))
}
