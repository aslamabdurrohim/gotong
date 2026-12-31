package webui

import (
	"io/fs"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandler(t *testing.T) {
	h := Handler()
	get := func(p string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		return w
	}
	if !Built() {
		if w := get("/"); w.Code != 200 || !strings.Contains(w.Body.String(), "build-web.sh") {
			t.Fatalf("not-built page: %d %s", w.Code, w.Body.String())
		}
		t.Skip("web app not built; run scripts/build-web.sh for the full test")
	}
	if w := get("/"); w.Code != 200 || !strings.Contains(w.Body.String(), "<title>Gotong") || w.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("index: %d %q", w.Code, w.Header().Get("Cache-Control"))
	}
	if csp := get("/").Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") {
		t.Fatalf("CSP = %q", csp)
	}
	if w := get("/some/deep/link"); w.Code != 200 || !strings.Contains(w.Body.String(), "<title>Gotong") {
		t.Fatalf("one-page fallback: %d", w.Code)
	}
	if w := get("/manifest.webmanifest"); w.Code != 200 || !strings.Contains(w.Header().Get("Content-Type"), "manifest") {
		t.Fatalf("manifest: %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	if w := get("/sw.js"); w.Code != 200 {
		t.Fatalf("sw.js: %d", w.Code)
	}
	// The fonts in this build (none in one made before the app had its own font;
	// the UI test "font" checks a fresh build).
	fonts, _ := fs.Glob(files, "ui/dist/fonts/*.woff2")
	for _, f := range fonts {
		w := get(strings.TrimPrefix(f, "ui/dist"))
		if w.Code != 200 || w.Header().Get("Content-Type") != "font/woff2" || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
			t.Fatalf("%s: %d %q %q", f, w.Code, w.Header().Get("Content-Type"), w.Header().Get("Cache-Control"))
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/", nil))
	if w.Code != 405 {
		t.Fatalf("POST: %d", w.Code)
	}
}
