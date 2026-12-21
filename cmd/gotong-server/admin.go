package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aslamabdurrohim/gotong/core/api"
	"github.com/aslamabdurrohim/gotong/core/app"
	"github.com/aslamabdurrohim/gotong/core/backend"
	"github.com/aslamabdurrohim/gotong/core/config"
)

// The setup page is where keys are entered and devices are paired. It only
// listens on this computer (127.0.0.1) and on its own port, which is never
// shared over Tailscale: "tailscale serve" forwards outside visitors through
// 127.0.0.1 too, so the main port cannot tell them apart from local ones.
//
// Opening it needs the admin token (data folder/admin-token). "gotong-server
// setup" uses the token to get a one-time sign-in code and puts only that
// code in the link (so the token is never in a process list or the browser
// history). The page then keeps a random session value in a cookie, not the
// token: cookies for 127.0.0.1 go to every port on this computer. Host,
// Origin and Sec-Fetch-Site checks stop other websites, also ones on another
// port of this computer, from using it, and actions need POST.

// DefaultAdminAddr is the setup page's address.
const DefaultAdminAddr = "127.0.0.1:8788"

// defaultAdminAddr puts the setup page on 127.0.0.1 at the API port + 1, so
// two servers on one computer (e.g. a test server) don't clash.
func defaultAdminAddr(apiAddr string) string {
	_, port, err := net.SplitHostPort(apiAddr)
	if err != nil {
		return DefaultAdminAddr
	}
	n, err := strconv.Atoi(port)
	if err != nil || n <= 0 || n >= 65535 {
		return DefaultAdminAddr
	}
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(n+1))
}

const (
	adminTokenFile = "admin-token"
	adminAddrFile  = "admin-addr" // where the running server's setup page is
	adminCookie    = "gotong_admin"
	// loginCodeTTL is how long a sign-in link from "gotong-server setup"
	// works (once); sessionTTL is how long the page stays signed in.
	loginCodeTTL = 2 * time.Minute
	sessionTTL   = 24 * time.Hour
)

//go:embed admin.html
var adminPage []byte

type adminServer struct {
	dir     string
	addr    string // "127.0.0.1:8788" as listened
	apiAddr string // the main address, e.g. 127.0.0.1:8787
	token   string
	b       *backend.Backend
	tokens  *api.Tokens
	pairing *api.Pairing

	mu       sync.Mutex
	codes    map[string]time.Time // one-time sign-in codes → expiry
	sessions map[string]time.Time // cookie values → expiry
	now      func() time.Time     // tests; default time.Now
}

func (a *adminServer) clock() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// issue stores a new random value in m (codes or sessions) until ttl.
func (a *adminServer) issue(m *map[string]time.Time, ttl time.Duration) (string, error) {
	v, err := randomHex(24)
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if *m == nil {
		*m = map[string]time.Time{}
	}
	now := a.clock()
	for k, exp := range *m { // forget old ones
		if now.After(exp) {
			delete(*m, k)
		}
	}
	(*m)[v] = now.Add(ttl)
	return v, nil
}

// check reports whether v is in m and not expired; once removes it.
func (a *adminServer) check(m *map[string]time.Time, v string, once bool) bool {
	if v == "" {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	exp, ok := (*m)[v]
	if !ok {
		return false
	}
	live := !a.clock().After(exp)
	if once || !live {
		delete(*m, v)
	}
	return live
}

// adminToken reads or creates the admin token.
func adminToken(dir string) (string, error) {
	p := filepath.Join(dir, adminTokenFile)
	if b, err := os.ReadFile(p); err == nil && len(strings.TrimSpace(string(b))) >= 32 {
		return strings.TrimSpace(string(b)), nil
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	t := hex.EncodeToString(b)
	return t, os.WriteFile(p, []byte(t+"\n"), 0o600)
}

func checkLoopback(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return fmt.Errorf("the setup page must listen on this computer only (127.0.0.1), not %s", host)
	}
	return nil
}

func (a *adminServer) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/login", a.login)
	mux.HandleFunc("/", a.page)
	mux.HandleFunc("/api/state", a.authedRead(a.state))
	mux.HandleFunc("/api/login-code", a.authed(a.loginCode))
	mux.HandleFunc("/api/openrouter", a.authed(a.setOpenRouter))
	mux.HandleFunc("/api/tavily", a.authed(a.setTavily))
	mux.HandleFunc("/api/local", a.authed(a.setLocal))
	mux.HandleFunc("/api/test-search", a.authed(a.testSearch))
	mux.HandleFunc("/api/pair", a.authed(a.newPairCode))
	mux.HandleFunc("/api/pair/cancel", a.authed(a.cancelPairCode))
	mux.HandleFunc("/api/devices/revoke", a.authed(a.revoke))
	mux.HandleFunc("/api/tailscale/serve", a.authed(a.tailscaleServe))
	mux.HandleFunc("/api/export", a.authedRead(a.export)) // a download: the button opens it
	return a.guard(mux)
}

// guard rejects requests whose Host or Origin is not this page: a website
// open in the browser cannot reach the setup page, and DNS rebinding fails.
func (a *adminServer) guard(next http.Handler) http.Handler {
	_, port, _ := net.SplitHostPort(a.addr)
	hosts := map[string]bool{"127.0.0.1:" + port: true, "localhost:" + port: true, "[::1]:" + port: true}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hosts[r.Host] {
			http.Error(w, "wrong host", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && !hosts[strings.TrimPrefix(o, "http://")] {
			http.Error(w, "wrong origin", http.StatusForbidden)
			return
		}
		// Browsers say where a request comes from. Only this page itself
		// ("same-origin") or a link you opened ("none") may use it: a page
		// on another port of this computer is "same-site", not
		// same-origin. Programs like curl and gotong-server send none.
		switch r.Header.Get("Sec-Fetch-Site") {
		case "", "same-origin", "none":
		default:
			http.Error(w, "request from another site", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

func (a *adminServer) valid(t string) bool {
	return t != "" && subtle.ConstantTimeCompare([]byte(t), []byte(a.token)) == 1
}

func (a *adminServer) signedIn(r *http.Request) bool {
	if a.valid(r.Header.Get("X-Admin-Token")) { // the gotong-server command on this computer
		return true
	}
	c, err := r.Cookie(adminCookie)
	return err == nil && a.check(&a.sessions, c.Value, false)
}

// login signs the browser in with a one-time code from "gotong-server
// setup" and gives it a session cookie.
func (a *adminServer) login(w http.ResponseWriter, r *http.Request) {
	if !a.check(&a.codes, r.URL.Query().Get("c"), true) {
		http.Error(w, "This sign-in link is old or was used already. Run gotong-server setup again for a new one.", http.StatusForbidden)
		return
	}
	sid, err := a.issue(&a.sessions, sessionTTL)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	// Secure, though the page is plain http on 127.0.0.1: browsers treat
	// 127.0.0.1 as a secure origin and keep the cookie (checked in Chromium,
	// Brave, WebKit and Safari).
	http.SetCookie(w, &http.Cookie{Name: adminCookie, Value: sid, Path: "/", HttpOnly: true, Secure: true,
		SameSite: http.SameSiteStrictMode, MaxAge: int(sessionTTL.Seconds())})
	http.Redirect(w, r, "/", http.StatusSeeOther) // drops the code from the address bar
}

// loginCode makes a one-time sign-in code (for "gotong-server setup").
func (a *adminServer) loginCode(w http.ResponseWriter, r *http.Request) {
	c, err := a.issue(&a.codes, loginCodeTTL)
	if reply(w, err) {
		writeJSON(w, http.StatusOK, map[string]string{"code": c})
	}
}

func (a *adminServer) page(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if !a.signedIn(r) {
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `<!doctype html><meta charset="utf-8"><title>Gotong Server</title>
<body style="font:15px -apple-system,sans-serif;background:#18181b;color:#e4e4e7;padding:40px;max-width:560px">
<h2>Gotong Server setup</h2><p>To open this page, run this in Terminal on this computer:</p>
<pre style="background:#111113;padding:12px;border-radius:8px">gotong-server setup</pre>
<p>It opens the page with a sign-in link.</p></body>`)
		return
	}
	_, _ = w.Write(adminPage)
}

// authed is for actions: signed in, and POST only, so a link or an <img>
// can't start one.
func (a *adminServer) authed(next func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
	return a.signedInOnly(next, http.MethodPost)
}

// authedRead is for reading (the state, the backup download): GET or POST.
func (a *adminServer) authedRead(next func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
	return a.signedInOnly(next, http.MethodGet, http.MethodPost)
}

func (a *adminServer) signedInOnly(next func(http.ResponseWriter, *http.Request), methods ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.signedIn(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "not signed in; run gotong-server setup"})
			return
		}
		for _, m := range methods {
			if r.Method == m {
				next(w, r)
				return
			}
		}
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use " + strings.Join(methods, " or ")})
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func readJSON(r *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(v)
}

func reply(w http.ResponseWriter, err error) bool {
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return false
	}
	return true
}

type deviceView struct {
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
}

type adminState struct {
	Version  string         `json:"version"`
	DataDir  string         `json:"dataDir"`
	Ready    bool           `json:"ready"`
	NeedsKey bool           `json:"needsKey"`
	Error    string         `json:"error,omitempty"`
	Agents   int            `json:"agents"`
	Tools    int            `json:"tools"`
	Keys     app.KeyStatus  `json:"keys"`
	Web      *app.WebStatus `json:"web,omitempty"`
	Devices  []deviceView   `json:"devices"`
	Codes    []api.PairCode `json:"codes"`
	Local    string         `json:"local"` // address on this computer
	// LocalModels is the local model server's address ("" when off).
	LocalModels string          `json:"localModels"`
	Tailscale   tailscaleStatus `json:"tailscale"`
}

func (a *adminServer) state(w http.ResponseWriter, r *http.Request) {
	st := a.b.Status()
	out := adminState{Version: Version, DataDir: a.dir, Ready: st.Ready, NeedsKey: st.NeedsKey, Error: st.Error,
		Agents: len(st.Agents), Tools: len(st.Info.Tools), Keys: a.b.KeyStatus(), Codes: a.pairing.Open(),
		Local: "http://" + a.apiAddr, LocalModels: localModelsURL(a.dir)}
	if ws, err := a.b.WebStatus(); err == nil {
		out.Web = &ws
	}
	ds, err := a.tokens.List()
	if err != nil {
		out.Error = err.Error()
	}
	out.Devices = []deviceView{}
	for _, d := range ds {
		out.Devices = append(out.Devices, deviceView{Name: d.Name, CreatedAt: d.CreatedAt})
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	out.Tailscale = tailscaleState(ctx, a.apiAddr)
	writeJSON(w, http.StatusOK, out)
}

// setLocal sets the local model server address. Without an OpenRouter
// key this starts the agents with local models only.
func (a *adminServer) setLocal(w http.ResponseWriter, r *http.Request) {
	var in struct{ URL string }
	if !reply(w, readJSON(r, &in)) {
		return
	}
	st, err := a.b.SetLocalModelsURL(in.URL)
	if err == nil && !st.Ready && st.Error != "" {
		err = errors.New(st.Error)
	}
	if reply(w, err) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ready": st.Ready})
	}
}

func localModelsURL(dir string) string {
	s, err := config.LoadSettings(dir)
	if err != nil {
		return ""
	}
	return s.LocalModelsURL
}

func (a *adminServer) setOpenRouter(w http.ResponseWriter, r *http.Request) {
	var in struct{ Key string }
	if !reply(w, readJSON(r, &in)) {
		return
	}
	st, err := a.b.SetOpenRouterKey(in.Key)
	if err == nil && !st.Ready && st.Error != "" {
		err = errors.New(st.Error)
	}
	if reply(w, err) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ready": st.Ready})
	}
}

// setTavily saves the Tavily key; an empty key removes it.
func (a *adminServer) setTavily(w http.ResponseWriter, r *http.Request) {
	var in struct{ Key string }
	if !reply(w, readJSON(r, &in)) {
		return
	}
	key := strings.TrimSpace(in.Key)
	if key != "" {
		var err error
		if key, err = app.CheckKey(key); !reply(w, err) {
			return
		}
	}
	if _, err := a.b.SetTavilyKey(key); err != nil {
		// The core is not running yet (no OpenRouter key): just store it.
		if key == "" {
			err = app.Keychain.Delete(config.TavilyKeySecret)
		} else {
			err = app.Keychain.Set(config.TavilyKeySecret, key)
		}
		if !reply(w, err) {
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *adminServer) testSearch(w http.ResponseWriter, r *http.Request) {
	msg, err := a.b.TestWebSearch()
	if reply(w, err) {
		writeJSON(w, http.StatusOK, map[string]string{"message": msg})
	}
}

func (a *adminServer) newPairCode(w http.ResponseWriter, r *http.Request) {
	var in struct{ Device string }
	_ = readJSON(r, &in) // the name is optional
	pc, err := a.pairing.New(in.Device)
	if !reply(w, err) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	addr := a.address(ctx)
	writeJSON(w, http.StatusOK, pairCodeView{PairCode: pc, Address: addr, Link: api.PairLink(addr, pc.Code)})
}

// pairCodeView is a new code with the address devices use and its pairing link.
type pairCodeView struct {
	api.PairCode
	Address string `json:"address"`
	Link    string `json:"link"`
}

// address is the address other devices use: the Tailscale HTTPS address when
// the server is shared in the tailnet, else the one on this computer.
func (a *adminServer) address(ctx context.Context) string {
	if t := tailscaleState(ctx, a.apiAddr); t.HTTPSURL != "" {
		return t.HTTPSURL
	}
	return "http://" + a.apiAddr
}

func (a *adminServer) cancelPairCode(w http.ResponseWriter, r *http.Request) {
	var in struct{ Code string }
	if reply(w, readJSON(r, &in)) {
		a.pairing.Cancel(in.Code)
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}
}

func (a *adminServer) revoke(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name string }
	if reply(w, readJSON(r, &in)) && reply(w, a.tokens.Revoke(in.Name)) {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}
}

// export sends a backup file to move this server (see export.go).
func (a *adminServer) export(w http.ResponseWriter, r *http.Request) {
	tmp, err := os.MkdirTemp("", "gotong-export-")
	if err != nil {
		reply(w, err)
		return
	}
	defer os.RemoveAll(tmp)
	name := "gotong-backup-" + time.Now().Format("20060102-150405") + ".tar.gz"
	file := filepath.Join(tmp, name)
	home, _ := os.UserHomeDir()
	if _, err := exportBackup(a.dir, file, collapseFolders(workspaceFolders(a.dir, home))); err != nil {
		reply(w, err)
		return
	}
	f, err := os.Open(file)
	if err != nil {
		reply(w, err)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	http.ServeContent(w, r, name, time.Now(), f)
}

func (a *adminServer) tailscaleServe(w http.ResponseWriter, r *http.Request) {
	ts := tailscaleBin()
	if ts == "" {
		reply(w, errors.New("Tailscale is not installed on this computer"))
		return
	}
	_, port, _ := net.SplitHostPort(a.apiAddr)
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, ts, "serve", "--bg", port).CombinedOutput()
	if err != nil {
		reply(w, fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out))))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"output": strings.TrimSpace(string(out))})
}

// ---- Tailscale ----

type tailscaleStatus struct {
	Installed bool     `json:"installed"`
	Running   bool     `json:"running"`
	Name      string   `json:"name,omitempty"` // MagicDNS name, e.g. mac.tail1234.ts.net
	IPs       []string `json:"ips,omitempty"`
	Serving   bool     `json:"serving"`            // tailscale serve forwards to this server
	HTTPSURL  string   `json:"httpsUrl,omitempty"` // https://<name> when serving
	Error     string   `json:"error,omitempty"`
}

func tailscaleBin() string {
	if p, err := exec.LookPath("tailscale"); err == nil {
		return p
	}
	if runtime.GOOS == "darwin" {
		for _, p := range []string{"/Applications/Tailscale.app/Contents/MacOS/Tailscale", "/opt/homebrew/bin/tailscale", "/usr/local/bin/tailscale"} {
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	return ""
}

func tailscaleState(ctx context.Context, apiAddr string) tailscaleStatus {
	var st tailscaleStatus
	ts := tailscaleBin()
	if ts == "" {
		return st
	}
	st.Installed = true
	out, err := exec.CommandContext(ctx, ts, "status", "--json").Output()
	if err != nil {
		st.Error = "Tailscale is not running or not logged in"
		return st
	}
	var s struct {
		BackendState string
		Self         struct {
			DNSName      string
			TailscaleIPs []string
		}
	}
	if json.Unmarshal(out, &s) != nil {
		st.Error = "could not read tailscale status"
		return st
	}
	st.Running = s.BackendState == "Running"
	st.Name = strings.TrimSuffix(s.Self.DNSName, ".")
	st.IPs = s.Self.TailscaleIPs
	_, port, _ := net.SplitHostPort(apiAddr)
	if out, err := exec.CommandContext(ctx, ts, "serve", "status", "--json").Output(); err == nil {
		st.Serving = bytes.Contains(out, []byte("127.0.0.1:"+port)) || bytes.Contains(out, []byte("localhost:"+port))
	}
	if st.Serving && st.Name != "" {
		st.HTTPSURL = "https://" + st.Name
	}
	return st
}

// ---- command line: setup and pair talk to the running server ----

func adminURL(dir string) (base, token string, err error) {
	token, err = adminToken(dir)
	if err != nil {
		return "", "", err
	}
	addr := DefaultAdminAddr
	if b, err := os.ReadFile(filepath.Join(dir, adminAddrFile)); err == nil && strings.TrimSpace(string(b)) != "" {
		addr = strings.TrimSpace(string(b))
	}
	return "http://" + addr, token, nil
}

// setupCmd prints (and on a desktop opens) the setup page's sign-in link.
func setupCmd(dir string, args []string) {
	base, token, err := adminURL(dir)
	if err != nil {
		fatal(err)
	}
	// The link holds a one-time code, not the token: the link is passed to
	// "open" (other users can see it in the process list) and stays in the
	// browser history.
	req, _ := http.NewRequest(http.MethodPost, base+"/api/login-code", nil)
	req.Header.Set("X-Admin-Token", token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fatal(fmt.Errorf("the server is not running (%v). Start it first (it starts by itself after install.sh)", err))
	}
	defer resp.Body.Close()
	var lc struct{ Code string }
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || json.Unmarshal(raw, &lc) != nil || lc.Code == "" {
		fatal(fmt.Errorf("could not get a sign-in link: %s: %s", resp.Status, strings.TrimSpace(string(raw))))
	}
	link := base + "/login?c=" + lc.Code
	fmt.Printf("Gotong Server setup page (works once, for %d minutes; keep it private):\n", int(loginCodeTTL.Minutes()))
	fmt.Println("  " + link)
	noOpen := len(args) > 0 && args[0] == "-print"
	if !noOpen {
		var open string
		switch runtime.GOOS {
		case "darwin":
			open = "open"
		case "linux":
			if os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "" {
				open = "xdg-open"
			}
		}
		if open != "" {
			_ = exec.Command(open, link).Start()
		} else {
			fmt.Println("Open it in a browser on this computer (or through an SSH tunnel: ssh -L 8788:127.0.0.1:8788 <server>).")
		}
	}
}

// pairCmd makes a pairing code on the running server.
func pairCmd(dir string, args []string) {
	base, token, err := adminURL(dir)
	if err != nil {
		fatal(err)
	}
	device := ""
	if len(args) > 0 {
		device = args[0]
	}
	body, _ := json.Marshal(map[string]string{"device": device})
	req, _ := http.NewRequest(http.MethodPost, base+"/api/pair", bytes.NewReader(body))
	req.Header.Set("X-Admin-Token", token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fatal(fmt.Errorf("the server is not running: %v", err))
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var pc pairCodeView
	if resp.StatusCode != http.StatusOK || json.Unmarshal(raw, &pc) != nil {
		fatal(fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(raw))))
	}
	fmt.Print(pairText(pc))
}

// pairText is what `gotong-server pair` prints: the code, the pairing link
// and how to use them. An older server sends no link.
func pairText(pc pairCodeView) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Pairing code: %s  (valid for %d minutes, works once)\n", pc.Code, int(api.PairCodeTTL.Minutes()))
	if pc.Link == "" {
		b.WriteString("Enter it in the Gotong app on the new device, with this server's address.\n")
		return b.String()
	}
	fmt.Fprintf(&b, "Pairing link: %s\n", pc.Link)
	b.WriteString("Open the link on the new device and tap Connect, or enter the code in the Gotong app with this server's address.\n")
	if isLoopbackURL(pc.Address) {
		b.WriteString("This address works only on this computer. For a phone, share the server over Tailscale (gotong-server setup).\n")
	}
	b.WriteString("Keep the code and the link private: anyone who has them can connect a device until one is used.\n")
	return b.String()
}

func isLoopbackURL(s string) bool {
	u, err := url.Parse(s)
	if err != nil {
		return false
	}
	h := u.Hostname()
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}
