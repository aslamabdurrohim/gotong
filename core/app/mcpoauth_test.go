package app

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/oauth2"

	"github.com/aslamabdurrohim/gotong/core/mcphost"
)

// fakeApp is an app with an OAuth sign-in server and an MCP server that only
// answers with a valid token, like Notion or Todoist.
type fakeApp struct {
	*httptest.Server
	mu         sync.Mutex
	clients    map[string][]string // client id → redirect URIs
	codes      map[string]string   // code → PKCE challenge
	access     map[string]bool     // valid access tokens
	refresh    map[string]bool     // valid refresh tokens
	refreshes  int
	registered int
	n          int
}

func newFakeApp(t *testing.T) *fakeApp {
	f := &fakeApp{clients: map[string][]string{}, codes: map[string]string{}, access: map[string]bool{}, refresh: map[string]bool{}}
	srv := mcp.NewServer(&mcp.Implementation{Name: "fake", Version: "1"}, nil)
	type in struct {
		Name string `json:"name"`
	}
	mcp.AddTool(srv, &mcp.Tool{Name: "hello", Description: "Says hello."},
		func(_ context.Context, _ *mcp.CallToolRequest, a in) (*mcp.CallToolResult, any, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "hello " + a.Name}}}, nil, nil
		})
	mcpH := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, nil)
	mux := http.NewServeMux()
	f.Server = httptest.NewServer(mux)
	base := f.URL
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		f.mu.Lock()
		ok := f.access[tok]
		f.mu.Unlock()
		if !ok {
			w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+base+`/.well-known/oauth-protected-resource/mcp"`)
			http.Error(w, "sign in first", http.StatusUnauthorized)
			return
		}
		mcpH.ServeHTTP(w, r)
	})
	mux.HandleFunc("/.well-known/oauth-protected-resource/mcp", func(w http.ResponseWriter, _ *http.Request) {
		writeJSONTest(w, map[string]any{"resource": base + "/mcp", "authorization_servers": []string{base}})
	})
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, _ *http.Request) {
		writeJSONTest(w, map[string]any{"issuer": base, "authorization_endpoint": base + "/authorize",
			"token_endpoint": base + "/token", "registration_endpoint": base + "/register",
			"code_challenge_methods_supported": []string{"S256"}, "response_types_supported": []string{"code"},
			"grant_types_supported": []string{"authorization_code", "refresh_token"}})
	})
	mux.HandleFunc("/register", func(w http.ResponseWriter, r *http.Request) {
		var m struct {
			RedirectURIs []string `json:"redirect_uris"`
		}
		_ = json.NewDecoder(r.Body).Decode(&m)
		f.mu.Lock()
		f.n++
		f.registered++
		id := fmt.Sprintf("client-%d", f.n)
		f.clients[id] = m.RedirectURIs
		f.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		writeJSONTest(w, map[string]any{"client_id": id, "redirect_uris": m.RedirectURIs})
	})
	// The "you approve" page: it approves at once and sends the browser back.
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		f.mu.Lock()
		uris := f.clients[q.Get("client_id")]
		f.n++
		code := fmt.Sprintf("code-%d", f.n)
		f.codes[code] = q.Get("code_challenge")
		f.mu.Unlock()
		if len(uris) == 0 || uris[0] != q.Get("redirect_uri") || q.Get("code_challenge_method") != "S256" {
			http.Error(w, "bad client or redirect", http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, q.Get("redirect_uri")+"?code="+code+"&state="+url.QueryEscape(q.Get("state")), http.StatusFound)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.mu.Lock()
		defer f.mu.Unlock()
		switch r.PostForm.Get("grant_type") {
		case "authorization_code":
			challenge, ok := f.codes[r.PostForm.Get("code")]
			delete(f.codes, r.PostForm.Get("code"))
			sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
			if !ok || base64.RawURLEncoding.EncodeToString(sum[:]) != challenge {
				w.WriteHeader(http.StatusBadRequest)
				writeJSONTest(w, map[string]string{"error": "invalid_grant"})
				return
			}
		case "refresh_token":
			if !f.refresh[r.PostForm.Get("refresh_token")] {
				w.WriteHeader(http.StatusBadRequest)
				writeJSONTest(w, map[string]string{"error": "invalid_grant"})
				return
			}
			delete(f.refresh, r.PostForm.Get("refresh_token")) // rotated
			f.refreshes++
		default:
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.n++
		at, rt := fmt.Sprintf("access-%d", f.n), fmt.Sprintf("refresh-%d", f.n)
		f.access[at], f.refresh[rt] = true, true
		writeJSONTest(w, map[string]any{"access_token": at, "refresh_token": rt, "token_type": "Bearer", "expires_in": 3600})
	})
	t.Cleanup(f.Close)
	return f
}

func writeJSONTest(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func (f *fakeApp) counts() (registered, refreshes int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.registered, f.refreshes
}

// revokeAll makes every token stop working (you removed Gotong in the app).
func (f *fakeApp) revokeAll() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.access, f.refresh = map[string]bool{}, map[string]bool{}
}

// browser follows the sign-in link like your browser would, and returns
// where the app sends it back (the callback address with code and state).
func browser(t *testing.T, link string) *url.URL {
	t.Helper()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Get(link)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("sign-in page answered %d", resp.StatusCode)
	}
	u, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func waitRunning(t *testing.T, a *App, name string, want bool) MCPServer {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		s, err := a.mcpServer(name)
		if err == nil && s.Running == want {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s running=%v not reached: %+v %v", name, want, s, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestMCPSignIn(t *testing.T) {
	ks := memKeychain(t)
	a, _ := testApp(t)
	f := newFakeApp(t)
	const here = "http://127.0.0.1:8787"
	a.OAuthBases = func() []string { return []string{here, "https://mac.tail1.ts.net"} }

	// Added with sign-in: not connected until you sign in.
	s, err := a.SaveMCPServer("fake", mcphost.ServerConfig{URL: f.URL + "/mcp", OAuth: true}, true)
	if err != nil {
		t.Fatal(err)
	}
	if s.Running || s.SignedIn || !strings.Contains(s.Error, "not signed in") {
		t.Fatalf("before sign-in: %+v", s)
	}

	// The return address must be one of this server's own.
	if _, err := a.StartMCPSignIn("fake", "https://evil.example"); err == nil {
		t.Fatal("a sign-in may return to another site")
	}

	start, err := a.StartMCPSignIn("fake", here+"/")
	if err != nil {
		t.Fatal(err)
	}
	link, _ := url.Parse(start.URL)
	if link.Path != "/authorize" || link.Query().Get("redirect_uri") != here+OAuthCallbackPath ||
		link.Query().Get("code_challenge") == "" || link.Query().Get("state") == "" {
		t.Fatalf("sign-in link: %s", start.URL)
	}

	back := browser(t, start.URL)
	if back.Scheme+"://"+back.Host+back.Path != here+OAuthCallbackPath {
		t.Fatalf("came back to %s", back)
	}
	q := back.Query()
	name, err := a.FinishMCPSignIn(q.Get("state"), q.Get("code"), q.Get("iss"), q.Get("error"))
	if err != nil || name != "fake" {
		t.Fatalf("finish: %q %v", name, err)
	}
	s = waitRunning(t, a, "fake", true)
	if !s.SignedIn || len(s.Tools) != 1 || s.Tools[0] != "fake__hello" {
		t.Fatalf("after sign-in: %+v", s)
	}
	// The same return works once.
	if _, err := a.FinishMCPSignIn(q.Get("state"), q.Get("code"), "", ""); err == nil {
		t.Fatal("a used sign-in worked twice")
	}

	// The token is in the keychain, never in mcp.json.
	raw, _ := os.ReadFile(a.mcpPath())
	if strings.Contains(string(raw), "access-") || strings.Contains(string(raw), "refresh-") || !strings.Contains(string(raw), `"oauth": true`) {
		t.Fatalf("mcp.json: %s", raw)
	}
	st, err := loadOAuth(ks, "fake")
	if err != nil || st.Token.RefreshToken == "" || st.RedirectURL != here+OAuthCallbackPath {
		t.Fatalf("saved sign-in: %+v %v", st, err)
	}

	// A restart (or a new start of the server) uses the saved sign-in: no new
	// registration, no sign-in page.
	registered, _ := f.counts()
	if _, err := a.RestartMCPServer("fake"); err != nil {
		t.Fatal(err)
	}
	waitRunning(t, a, "fake", true)
	if r, _ := f.counts(); r != registered {
		t.Error("a restart registered again")
	}

	// An expired token is renewed with the refresh token, and the new one kept.
	st.Token.Expiry = time.Now().Add(-time.Hour)
	if err := saveOAuth(ks, "fake", st); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RestartMCPServer("fake"); err != nil {
		t.Fatal(err)
	}
	waitRunning(t, a, "fake", true)
	st2, _ := loadOAuth(ks, "fake")
	if _, n := f.counts(); n != 1 || st2.Token.AccessToken == st.Token.AccessToken || st2.Token.RefreshToken == st.Token.RefreshToken {
		t.Fatalf("refresh: token %v", st2.Token)
	}

	// Removed in the app: Gotong says to sign in again, and never opens a
	// sign-in page by itself.
	f.revokeAll()
	st2.Token.Expiry = time.Now().Add(-time.Hour)
	_ = saveOAuth(ks, "fake", st2)
	_, _ = a.RestartMCPServer("fake")
	s = waitRunning(t, a, "fake", false)
	if !strings.Contains(s.Error, "Sign in again") {
		t.Fatalf("after the app removed Gotong: %+v", s)
	}

	// Sign out forgets the sign-in.
	s, err = a.SignOutMCP("fake")
	if err != nil || s.SignedIn || s.Running {
		t.Fatalf("sign out: %+v %v", s, err)
	}
	if _, err := ks.Get(oauthKey("fake")); err == nil {
		t.Fatal("sign-in still in the keychain after sign out")
	}
}

func TestMCPSignInDeniedAndDelete(t *testing.T) {
	ks := memKeychain(t)
	a, _ := testApp(t)
	f := newFakeApp(t)
	a.OAuthBases = func() []string { return []string{"http://127.0.0.1:8787"} }
	if _, err := a.SaveMCPServer("fake", mcphost.ServerConfig{URL: f.URL + "/mcp", OAuth: true}, true); err != nil {
		t.Fatal(err)
	}
	start, err := a.StartMCPSignIn("fake", "http://127.0.0.1:8787")
	if err != nil {
		t.Fatal(err)
	}
	link, _ := url.Parse(start.URL)
	if _, err := a.FinishMCPSignIn(link.Query().Get("state"), "", "", "access_denied"); err == nil ||
		!strings.Contains(err.Error(), "did not allow") {
		t.Fatalf("denied: %v", err)
	}
	// The sign-in ends in the background: wait for its error.
	var s MCPServer
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		s, _ = a.mcpServer("fake")
		if s.Error != "" || time.Now().After(deadline) {
			break
		}
	}
	if s.Running || s.SignedIn || !strings.Contains(s.Error, "did not allow") {
		t.Fatalf("after deny: %+v", s)
	}
	if _, err := a.FinishMCPSignIn("made-up", "code", "", ""); err == nil {
		t.Fatal("an unknown state was accepted")
	}

	// Removing a server removes its sign-in too.
	_ = saveOAuth(ks, "fake", &oauthState{ClientID: "c", Token: &oauth2.Token{AccessToken: "x"}})
	if err := a.DeleteMCPServer("fake"); err != nil {
		t.Fatal(err)
	}
	if _, err := ks.Get(oauthKey("fake")); err == nil {
		t.Fatal("sign-in left in the keychain")
	}
}

func TestMCPSignInRules(t *testing.T) {
	memKeychain(t)
	a, _ := testApp(t)
	if err := validateMCP("x", mcphost.ServerConfig{Command: "npx", OAuth: true}); err == nil {
		t.Error("sign-in for a program accepted")
	}
	if err := validateMCP("x", mcphost.ServerConfig{URL: "https://x.dev/mcp", OAuth: true,
		Headers: map[string]string{"authorization": "Bearer x"}}); err == nil {
		t.Error("an Authorization header next to sign-in accepted")
	}
	// No addresses set (not gotong-server): no sign-in.
	if _, err := a.StartMCPSignIn("x", "http://127.0.0.1:8787"); err == nil {
		t.Error("sign-in without OAuthBases")
	}
	a.OAuthBases = func() []string { return []string{"http://127.0.0.1:8787"} }
	if _, err := a.SaveMCPServer("plain", mcphost.ServerConfig{URL: "https://x.dev/mcp", Disabled: true}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := a.StartMCPSignIn("plain", "http://127.0.0.1:8787"); err == nil {
		t.Error("sign-in for a server without OAuth")
	}

	// The sign-in steps go only to public addresses for a remote server.
	c := oauthHTTPClient("https://mcp.example.com/mcp")
	if _, err := c.Get("http://127.0.0.1:9/x"); err == nil || !strings.Contains(err.Error(), "private or local") {
		t.Errorf("local address allowed for a remote server: %v", err)
	}
	if _, err := c.Get("http://169.254.169.254/latest"); err == nil || !strings.Contains(err.Error(), "private or local") {
		t.Errorf("cloud settings address allowed: %v", err)
	}
}

func TestCatalog(t *testing.T) {
	a, _ := testApp(t)
	seen := map[string]bool{}
	for _, c := range Catalog {
		if c.Kind == "local" { // added by AddCatalogApp (browserapp_test.go)
			seen[c.ID] = true
			continue
		}
		if err := validateMCP(c.ID, mcphost.ServerConfig{URL: c.URL, OAuth: true}); err != nil || !strings.HasPrefix(c.URL, "https://") {
			t.Errorf("%s: %v", c.ID, err)
		}
		if seen[c.ID] || c.Name == "" || c.About == "" {
			t.Errorf("%s: duplicate or missing text", c.ID)
		}
		seen[c.ID] = true
	}
	if len(catalogIDs()) != len(Catalog) {
		t.Error("catalogIDs")
	}
	memKeychain(t)
	if _, err := a.SaveMCPServer("notion", mcphost.ServerConfig{URL: "https://mcp.notion.com/mcp", OAuth: true, Disabled: true}, true); err != nil {
		t.Fatal(err)
	}
	list, err := a.MCPCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.Added != (c.ID == "notion") {
			t.Errorf("%s added=%v", c.ID, c.Added)
		}
	}
}
