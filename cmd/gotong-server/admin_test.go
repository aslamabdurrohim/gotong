package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDefaultAdminAddr(t *testing.T) {
	for in, want := range map[string]string{
		"127.0.0.1:8787":  "127.0.0.1:8788",
		"127.0.0.1:8789":  "127.0.0.1:8790",
		"100.64.1.2:9000": "127.0.0.1:9001",
		":8787":           "127.0.0.1:8788",
		"bad":             DefaultAdminAddr,
	} {
		if got := defaultAdminAddr(in); got != want {
			t.Errorf("%s: got %s, want %s", in, got, want)
		}
	}
}

// The setup page: sign-in links hold a one-time code (not the token), the
// cookie holds a random session (not the token), actions need POST, and
// requests from other sites, also other ports of this computer, are refused.
func TestAdminSignInAndChecks(t *testing.T) {
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	a := &adminServer{addr: "127.0.0.1:8788", token: "tok-0123456789abcdef0123456789abcdef", now: func() time.Time { return now }}
	h := a.handler()
	do := func(method, path string, hdr map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://127.0.0.1:8788"+path, nil)
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	admin := map[string]string{"X-Admin-Token": a.token}

	// The old token link no longer signs in.
	if w := do("GET", "/login?t="+a.token, nil); w.Code != http.StatusForbidden {
		t.Errorf("token link: %d", w.Code)
	}
	// Only the CLI (with the token) can make a code, and only with POST.
	if w := do("POST", "/api/login-code", nil); w.Code != http.StatusUnauthorized {
		t.Errorf("code without token: %d", w.Code)
	}
	if w := do("GET", "/api/login-code", admin); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("code with GET: %d", w.Code)
	}
	code := func() string {
		w := do("POST", "/api/login-code", admin)
		var out struct{ Code string }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Code == "" {
			t.Fatalf("login-code: %d %s", w.Code, w.Body)
		}
		return out.Code
	}
	c := code()
	w := do("GET", "/login?c="+c, map[string]string{"Sec-Fetch-Site": "none"})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("login: %d %s", w.Code, w.Body)
	}
	cookie := w.Result().Cookies()[0]
	if cookie.Value == a.token || strings.Contains(cookie.Value, a.token) || !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode {
		t.Errorf("cookie = %+v", cookie)
	}
	// The code works once.
	if w := do("GET", "/login?c="+c, nil); w.Code != http.StatusForbidden {
		t.Errorf("code reused: %d", w.Code)
	}
	signed := map[string]string{"Cookie": adminCookie + "=" + cookie.Value}
	if w := do("GET", "/", signed); w.Code != 200 {
		t.Errorf("page with session: %d", w.Code)
	}
	// Actions need POST: a link or <img> can't start one.
	for _, p := range []string{"/api/pair", "/api/tailscale/serve", "/api/devices/revoke", "/api/openrouter"} {
		if w := do("GET", p, signed); w.Code != http.StatusMethodNotAllowed {
			t.Errorf("GET %s: %d", p, w.Code)
		}
	}
	// A page on another port of 127.0.0.1 is same-site, not same-origin.
	for _, site := range []string{"same-site", "cross-site"} {
		hd := map[string]string{"Cookie": signed["Cookie"], "Sec-Fetch-Site": site}
		if w := do("GET", "/", hd); w.Code != http.StatusForbidden {
			t.Errorf("%s: %d", site, w.Code)
		}
	}
	// Codes and sessions expire.
	c = code()
	now = now.Add(loginCodeTTL + time.Second)
	if w := do("GET", "/login?c="+c, nil); w.Code != http.StatusForbidden {
		t.Errorf("old code: %d", w.Code)
	}
	now = now.Add(sessionTTL)
	if w := do("GET", "/", signed); w.Code != http.StatusForbidden {
		t.Errorf("old session: %d", w.Code)
	}
}

func TestPairText(t *testing.T) {
	pc := pairCodeView{Address: "https://mac.tail1.ts.net", Link: "https://mac.tail1.ts.net/#pair=ABCD-EFGH"}
	pc.Code = "ABCD-EFGH"
	got := pairText(pc)
	for _, want := range []string{"Pairing code: ABCD-EFGH", "Pairing link: https://mac.tail1.ts.net/#pair=ABCD-EFGH", "Keep the code and the link private"} {
		if !strings.Contains(got, want) {
			t.Errorf("pairText is missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "only on this computer") {
		t.Errorf("a Tailscale address must not get the this-computer note:\n%s", got)
	}

	pc.Address, pc.Link = "http://127.0.0.1:8787", "http://127.0.0.1:8787/#pair=ABCD-EFGH"
	if got := pairText(pc); !strings.Contains(got, "works only on this computer") {
		t.Errorf("127.0.0.1 needs the this-computer note:\n%s", got)
	}

	// An older server sends no link: only the code, as before.
	if got := pairText(pairCodeView{PairCode: pc.PairCode}); strings.Contains(got, "link") {
		t.Errorf("no link from an older server, got:\n%s", got)
	}
}
