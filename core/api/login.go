package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/aslamabdurrohim/gotong/core/auth"
)

// Signing in (the owner for now; more people in a later phase):
//
//	GET  /v1/login   {"enabled": true} when the server has accounts
//	POST /v1/login   {"username", "password", "code", "device", "cookie"}
//	POST /v1/logout  ends this device's session
//
// A browser asks for a cookie ("cookie": true): the session then lives in
// an HttpOnly cookie that page scripts can't read, and requests that change
// something must come from Gotong's own page (checked with the browser's
// Origin and Sec-Fetch-Site headers). Other apps get the token in the
// answer, as pairing gives it.

// SessionCookie is the web app's session cookie.
const SessionCookie = "gotong_session"

// confirmFor is how long "Confirm it's you" lasts for risky actions.
const confirmFor = 10 * time.Minute

// NeedsConfirm are the methods that ask the person to confirm who they are
// (password and 2FA code) once sign-in is on: they hand out access to the
// server or run programs on it.
var NeedsConfirm = map[string]bool{
	"SaveOpenRouterKey": true, "SaveTavilyKey": true, "SaveAnthropicKey": true, "SaveLocalModelsURL": true,
	"SetLocalModels": true, "SetLocalServers": true,
	"AddProvider": true, "SetProviderKey": true, "RemoveProvider": true,
	"SaveMCPServer": true, "DeleteMCPServer": true, "AddCatalogApp": true,
	"SetClaudeCode": true, "SetCodingAgent": true, "SaveProject": true, "DeleteProject": true,
	"SetTelegramBot": true, "SetWatchMailPassword": true, "ReadBackup": true,
	"NewPairCode": true, "RemoveDevice": true,
	"TurnOffTwoFactor": true, "NewBackupCodes": true,
}

// confirmNeeded is the error an app turns into a "Confirm it's you" box.
const confirmNeeded = "confirm_needed: confirm it's you first (your password, and your 2FA code if it is on)"

type confirms struct {
	mu    sync.Mutex
	until map[string]time.Time // device → when its confirmation ends
}

func (c *confirms) ok(device string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return time.Now().Before(c.until[device])
}

func (c *confirms) set(device string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.until == nil {
		c.until = map[string]time.Time{}
	}
	c.until[device] = time.Now().Add(confirmFor)
}

// signInOn reports whether the server has accounts (then people sign in,
// and risky actions ask to confirm).
func (s *Server) signInOn() bool {
	return s.Users != nil && s.Users.Any()
}

// userOf returns the account a device belongs to (paired devices without
// one belong to the owner).
func (s *Server) userOf(device string) (auth.User, bool) {
	if s.Users == nil {
		return auth.User{}, false
	}
	d, ok := s.Tokens.Get(device)
	if !ok {
		return auth.User{}, false
	}
	if d.User == "" {
		return s.Users.Owner()
	}
	return s.Users.Get(d.User)
}

// clientIP is the address a request came from, for the limits on wrong
// tries. Behind tailscale serve it is the loopback address; a later phase
// reads the visitor's address from a trusted proxy.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) limiter() *auth.Limiter {
	s.limOnce.Do(func() {
		if s.Limiter == nil {
			s.Limiter = auth.NewLimiter()
		}
	})
	return s.Limiter
}

func waitError(w http.ResponseWriter, wait time.Duration) {
	secs := int(math.Ceil(wait.Seconds()))
	w.Header().Set("Retry-After", fmt.Sprint(secs))
	msg := fmt.Sprintf("too many wrong tries: wait %d seconds and try again", secs)
	if secs > 90 {
		msg = fmt.Sprintf("too many wrong tries: wait %d minutes and try again", (secs+59)/60)
	}
	writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": msg, "retryAfter": secs})
}

// handleLogin serves /v1/login.
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, map[string]bool{"enabled": s.signInOn()})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use POST"})
		return
	}
	// JSON only, like pairing: another website's form can't send JSON
	// without the browser asking first.
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "send JSON with Content-Type: application/json"})
		return
	}
	if !s.signInOn() {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "this server has no sign-in yet: pair this device with a code instead"})
		return
	}
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Code     string `json:"code"`
		Device   string `json:"device"`
		Cookie   bool   `json:"cookie"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "send JSON: {\"username\": \"…\", \"password\": \"…\"}"})
		return
	}
	lim := s.limiter()
	userKey, ipKey := "u:"+strings.ToLower(strings.TrimSpace(in.Username)), "ip:"+clientIP(r)
	if wait := lim.Wait(userKey, ipKey); wait > 0 {
		waitError(w, wait)
		return
	}
	fail := func(err error, extra map[string]any) {
		lim.Fail(userKey, ipKey)
		if lim.Locked(userKey) {
			s.logf("sign-in: %s is locked for a while after many wrong tries", userKey[2:])
		}
		body := map[string]any{"error": err.Error()}
		for k, v := range extra {
			body[k] = v
		}
		writeJSON(w, http.StatusUnauthorized, body)
	}
	u, err := s.Users.CheckPassword(in.Username, in.Password)
	if err != nil {
		s.logf("sign-in: wrong username or password from %s", clientIP(r))
		fail(auth.ErrWrongLogin, nil)
		return
	}
	if err := s.Users.CheckSecondFactor(u.ID, in.Code); err != nil {
		if errors.Is(err, auth.ErrNeedCode) {
			// The password was right: ask for the code (not a wrong try).
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": err.Error(), "need": "code"})
			return
		}
		s.logf("sign-in: wrong 2FA code for %s", u.Username)
		fail(err, map[string]any{"need": "code"})
		return
	}
	lim.OK(userKey, ipKey)
	base := cleanDeviceName(in.Device)
	if strings.TrimSpace(in.Device) == "" {
		base = "browser"
	}
	name, token, err := s.Tokens.AddSession(base, u.ID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.logf("sign-in: %s signed in as device %q from %s", u.Username, name, clientIP(r))
	if in.Cookie {
		http.SetCookie(w, sessionCookie(r, token, int(SessionMax.Seconds())))
		writeJSON(w, http.StatusOK, map[string]string{"device": name})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"device": name, "token": token})
}

// sessionCookie is the web app's session cookie: HttpOnly (page scripts
// can't read it), SameSite=Strict (other sites' pages don't send it) and
// Secure when the page came over HTTPS.
func sessionCookie(r *http.Request, value string, maxAge int) *http.Cookie {
	return &http.Cookie{Name: SessionCookie, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: overHTTPS(r)}
}

// overHTTPS reports whether the browser used HTTPS: directly, or through
// tailscale serve (which says so in X-Forwarded-Proto and connects from
// this computer).
func overHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	ip := net.ParseIP(clientIP(r))
	return ip != nil && ip.IsLoopback() && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// handleLogout serves POST /v1/logout: the session ends at once.
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request, device string) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use POST"})
		return
	}
	// Only a sign-in session ends here. A paired device's token stays, as it
	// did before sign-in existed: the browser forgets it, and the owner
	// unpairs the device in Devices.
	if d, ok := s.Tokens.Get(device); ok && d.Kind == KindLogin {
		if err := s.Tokens.Revoke(device); err != nil && !errors.Is(err, ErrNoDevice) {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		s.logf("sign-in: device %q signed out", device)
	}
	http.SetCookie(w, sessionCookie(r, "", -1))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// sameOrigin reports whether a request with the session cookie came from
// Gotong's own page. Browsers send Sec-Fetch-Site (and Origin on POST); a
// request from another site says so and is refused.
func sameOrigin(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" {
		return site == "same-origin"
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false // a browser that sends neither: refuse rather than guess
	}
	u, err := url.Parse(origin)
	return err == nil && strings.EqualFold(u.Host, r.Host)
}
