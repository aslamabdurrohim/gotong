// Package webui serves the Gotong web app (the same UI as the desktop app,
// built with "npm run build:web") from gotong-server, for phones and browsers.
package webui

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:ui
var files embed.FS

// Built reports whether the web app was built into this binary.
func Built() bool {
	_, err := fs.Stat(files, "ui/dist/index.html")
	return err == nil
}

// CSP lets the page load only its own files and talk only to this server.
// The device token is kept in the browser, so this is a second line of
// defence should any text ever slip through the UI's escaping.
const CSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; " +
	"media-src 'self' blob:; connect-src 'self'; manifest-src 'self'; worker-src 'self'; object-src 'none'; base-uri 'none'; " +
	"form-action 'self'; frame-ancestors 'none'"

const notBuilt = `<!DOCTYPE html><html><head><meta charset="utf-8"><title>Gotong</title>
<meta name="viewport" content="width=device-width, initial-scale=1"></head>
<body style="font-family:sans-serif;background:#121a22;color:#e6ecf0;padding:24px">
<h3>Gotong server is running</h3><p>This build has no web app. Build it with
<code>scripts/build-web.sh</code>, then build gotong-server again.</p></body></html>`

// Handler serves the web app. Unknown paths get index.html (one-page app).
func Handler() http.Handler {
	dist, err := fs.Sub(files, "ui/dist")
	if err != nil || !Built() {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write([]byte(notBuilt))
		})
	}
	static := http.FileServer(http.FS(dist))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "" {
			p = "index.html"
		}
		if _, err := fs.Stat(dist, p); err != nil {
			r.URL.Path = "/" // one-page app: the UI handles its own state
			p = "index.html"
		}
		h := w.Header()
		switch {
		case p == "index.html" || p == "sw.js" || p == "manifest.webmanifest":
			h.Set("Cache-Control", "no-cache") // always check for a new version
		case strings.HasPrefix(p, "assets/"), strings.HasPrefix(p, "fonts/"):
			h.Set("Cache-Control", "public, max-age=31536000, immutable") // names contain a hash (fonts: a version)
		}
		if p == "manifest.webmanifest" {
			h.Set("Content-Type", "application/manifest+json")
		}
		if p == "index.html" {
			h.Set("Content-Security-Policy", CSP)
		}
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		static.ServeHTTP(w, r)
	})
}
