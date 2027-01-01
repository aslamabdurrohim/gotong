package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/auth"
	"github.com/aslamabdurrohim/gotong/core/hub"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
)

const goodPassword = "green tea on the balcony"

type loginTest struct {
	t      *testing.T
	ts     *httptest.Server
	tok    *Tokens
	users  *auth.Store
	paired *Client // a device paired before sign-in existed (the owner's)
}

func newLoginTest(t *testing.T) *loginTest {
	t.Helper()
	h := &hub.Hub{}
	svc, err := service.New(&agent.Runner{LLM: okLLM{}}, store.NewMem(),
		[]agent.Agent{{Handle: "assistant", Model: "m"}}, "assistant", h)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	tok := &Tokens{Path: filepath.Join(dir, "devices.json")}
	token, err := tok.Add("laptop")
	if err != nil {
		t.Fatal(err)
	}
	users := &auth.Store{Path: filepath.Join(dir, "users.json")}
	srv := &Server{Target: &target{svc}, Hub: h, Tokens: tok, Users: users, Version: "test", Ping: 50 * time.Millisecond}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return &loginTest{t: t, ts: ts, tok: tok, users: users, paired: &Client{URL: ts.URL, Token: token}}
}

func (lt *loginTest) call(c *Client, method string, out any, args ...any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return c.Call(ctx, method, out, args...)
}

// post sends JSON to path and returns the status and decoded body.
func (lt *loginTest) post(path string, body any, header map[string]string) (int, map[string]any, *http.Response) {
	lt.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, lt.ts.URL+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		lt.t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out, res
}

func (lt *loginTest) login(username, password, code string) (int, map[string]any) {
	st, body, _ := lt.post("/v1/login", map[string]any{"username": username, "password": password, "code": code, "device": "Sam's phone"}, nil)
	return st, body
}

// totpNow is the 2FA code an authenticator app shows now (RFC 6238).
func totpNow(secret string, at time.Time) string {
	key, _ := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(at.Unix()/30))
	m := hmac.New(sha1.New, key)
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[off:off+4])&0x7fffffff)%1_000_000)
}

func TestLogin_SetupAndSignIn(t *testing.T) {
	lt := newLoginTest(t)

	// Before sign-in is set up: as today.
	res, _ := http.Get(lt.ts.URL + "/v1/login")
	var info map[string]bool
	_ = json.NewDecoder(res.Body).Decode(&info)
	res.Body.Close()
	if info["enabled"] {
		t.Error("sign-in is on for a new server")
	}
	if st, _ := lt.login("sam", goodPassword, ""); st != http.StatusNotFound {
		t.Errorf("login before setup: %d", st)
	}
	var me Me
	if err := lt.call(lt.paired, "Me", &me); err != nil || me.SignIn || me.User != nil || me.Session != "paired" {
		t.Fatalf("me = %+v %v", me, err)
	}
	if err := lt.call(lt.paired, "SaveTavilyKey", nil, "tvly-x"); err != nil {
		t.Errorf("a risky call asked to confirm before sign-in exists: %v", err)
	}

	// Set up from the paired device.
	if err := lt.call(lt.paired, "SetupSignIn", nil, "assistant", goodPassword); err == nil || !strings.Contains(err.Error(), "agent") {
		t.Errorf("an agent's name as username: %v", err)
	}
	if err := lt.call(lt.paired, "SetupSignIn", nil, "sam", "short"); err == nil {
		t.Error("a short password")
	}
	if err := lt.call(lt.paired, "SetupSignIn", &me, "Sam", goodPassword); err != nil || me.User == nil || me.User.Username != "sam" || me.User.Role != auth.RoleOwner {
		t.Fatalf("setup: %+v %v", me, err)
	}
	if err := lt.call(lt.paired, "SetupSignIn", nil, "kim", goodPassword); err == nil {
		t.Error("a second owner")
	}

	// Signing in.
	if st, body := lt.login("sam", "wrong password!", ""); st != 401 || body["error"] != auth.ErrWrongLogin.Error() {
		t.Errorf("wrong password: %d %v", st, body)
	}
	if st, body := lt.login("nobody", goodPassword, ""); st != 401 || body["error"] != auth.ErrWrongLogin.Error() {
		t.Errorf("wrong username: %d %v", st, body)
	}
	st, body := lt.login("sam", goodPassword, "")
	if st != 200 || body["token"] == nil || body["device"] != "Sam-s-phone" {
		t.Fatalf("login: %d %v", st, body)
	}
	phone := &Client{URL: lt.ts.URL, Token: body["token"].(string)}
	if err := lt.call(phone, "Me", &me); err != nil || me.Session != "login" || me.User.Username != "sam" {
		t.Errorf("signed-in me = %+v %v", me, err)
	}
	var devs []DeviceInfo
	if err := lt.call(phone, "Devices", &devs); err != nil || len(devs) != 2 || devs[0].Name != "Sam-s-phone" || devs[0].Kind != KindLogin || devs[0].LastUsed.IsZero() || devs[1].Kind != "" {
		t.Errorf("devices = %+v %v", devs, err)
	}

	// Risky calls ask to confirm, on each device for itself.
	err := lt.call(phone, "SaveTavilyKey", nil, "tvly-x")
	if code(err) != 403 || !strings.Contains(err.Error(), "confirm_needed") {
		t.Errorf("risky call without confirming: %v", err)
	}
	if err := lt.call(phone, "ConfirmIdentity", nil, "wrong"); err == nil {
		t.Error("confirmed with a wrong password")
	}
	if err := lt.call(phone, "ConfirmIdentity", nil, goodPassword, ""); err != nil {
		t.Fatal(err)
	}
	if err := lt.call(phone, "SaveTavilyKey", nil, "tvly-x"); err != nil {
		t.Errorf("after confirming: %v", err)
	}
	if err := lt.call(lt.paired, "SaveTavilyKey", nil, "tvly-x"); err != nil {
		t.Errorf("the device that set up sign-in just confirmed: %v", err)
	}

	// Sign out: the session ends at once.
	if st, _, _ := lt.post("/v1/logout", nil, map[string]string{"Authorization": "Bearer " + phone.Token}); st != 200 {
		t.Errorf("logout: %d", st)
	}
	if err := lt.call(phone, "Me", nil); code(err) != 401 {
		t.Errorf("after logout: %v", err)
	}
}

func TestLogin_TwoFactor(t *testing.T) {
	lt := newLoginTest(t)
	if err := lt.call(lt.paired, "SetupSignIn", nil, "sam", goodPassword); err != nil {
		t.Fatal(err)
	}
	var setup TwoFactorSetup
	if err := lt.call(lt.paired, "StartTwoFactor", &setup, "wrong"); err == nil {
		t.Error("started 2FA with a wrong password")
	}
	if err := lt.call(lt.paired, "StartTwoFactor", &setup, goodPassword); err != nil || !strings.Contains(setup.URI, setup.Secret) {
		t.Fatal(setup, err)
	}
	var backups []string
	if err := lt.call(lt.paired, "ConfirmTwoFactor", &backups, totpNow(setup.Secret, time.Now())); err != nil || len(backups) != 10 {
		t.Fatal(backups, err)
	}

	// Password alone: asked for the code (not counted as a wrong try).
	for i := 0; i < 8; i++ {
		if st, body := lt.login("sam", goodPassword, ""); st != 401 || body["need"] != "code" {
			t.Fatalf("no code: %d %v", st, body)
		}
	}
	if st, body := lt.login("sam", goodPassword, "000000"); st != 401 || body["need"] != "code" {
		t.Errorf("wrong code: %d %v", st, body)
	}
	if st, body := lt.login("sam", goodPassword, backups[0]); st != 200 {
		t.Errorf("backup code: %d %v", st, body)
	}
	if st, _ := lt.login("sam", goodPassword, backups[0]); st != 401 {
		t.Error("a backup code worked twice")
	}
	var me Me
	_ = lt.call(lt.paired, "Me", &me)
	if !me.User.TwoFactor || me.User.BackupCodesLeft != 9 {
		t.Errorf("me = %+v", me.User)
	}

	// Turning it off asks to confirm (with the code) first.
	if err := lt.call(lt.paired, "TurnOffTwoFactor", nil); err != nil {
		t.Errorf("the setup device had just confirmed: %v", err)
	}
	if st, body := lt.login("sam", goodPassword, ""); st != 200 {
		t.Errorf("without 2FA: %d %v", st, body)
	}
}

func TestLogin_Limits(t *testing.T) {
	lt := newLoginTest(t)
	if err := lt.call(lt.paired, "SetupSignIn", nil, "sam", goodPassword); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if st, _ := lt.login("sam", "wrong password!", ""); st != 401 {
			t.Fatalf("try %d: %d", i, st)
		}
	}
	st, body, res := lt.post("/v1/login", map[string]any{"username": "sam", "password": "wrong password!"}, nil)
	if st != 401 {
		t.Fatalf("6th try: %d %v", st, body)
	}
	st, body, res = lt.post("/v1/login", map[string]any{"username": "sam", "password": goodPassword}, nil)
	if st != http.StatusTooManyRequests || res.Header.Get("Retry-After") == "" || !strings.Contains(fmt.Sprint(body["error"]), "wait") {
		t.Errorf("right password while waiting: %d %v", st, body)
	}
	// Only JSON (a form on another site can't post JSON unasked).
	req, _ := http.NewRequest(http.MethodPost, lt.ts.URL+"/v1/login", strings.NewReader("username=sam"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, _ = http.DefaultClient.Do(req)
	if res.StatusCode != http.StatusUnsupportedMediaType {
		t.Errorf("a form: %d", res.StatusCode)
	}
}

func TestLogin_Cookie(t *testing.T) {
	lt := newLoginTest(t)
	if err := lt.call(lt.paired, "SetupSignIn", nil, "sam", goodPassword); err != nil {
		t.Fatal(err)
	}
	st, body, res := lt.post("/v1/login", map[string]any{"username": "sam", "password": goodPassword, "cookie": true}, nil)
	if st != 200 || body["token"] != nil {
		t.Fatalf("cookie login: %d %v", st, body)
	}
	var c *http.Cookie
	for _, x := range res.Cookies() {
		if x.Name == SessionCookie {
			c = x
		}
	}
	if c == nil || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.MaxAge <= 0 {
		t.Fatalf("cookie = %+v", c)
	}
	rpc := func(header map[string]string) int {
		req, _ := http.NewRequest(http.MethodPost, lt.ts.URL+"/v1/rpc/Me", strings.NewReader("[]"))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(c)
		for k, v := range header {
			req.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if st := rpc(map[string]string{"Sec-Fetch-Site": "same-origin"}); st != 200 {
		t.Errorf("own page: %d", st)
	}
	if st := rpc(map[string]string{"Origin": lt.ts.URL}); st != 200 {
		t.Errorf("own origin: %d", st)
	}
	for _, h := range []map[string]string{nil, {"Sec-Fetch-Site": "cross-site"}, {"Sec-Fetch-Site": "same-site"},
		{"Origin": "https://evil.example"}, {"Sec-Fetch-Site": "cross-site", "Origin": lt.ts.URL}} {
		if st := rpc(h); st != http.StatusForbidden {
			t.Errorf("%v: %d", h, st)
		}
	}
	// Events are a GET: the cookie works there.
	req, _ := http.NewRequest(http.MethodGet, lt.ts.URL+"/v1/events", nil)
	req.AddCookie(c)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	res, err := http.DefaultClient.Do(req.WithContext(ctx))
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("events: %v %v", res, err)
	}
	res.Body.Close()
	// Logout clears the cookie.
	_, _, res = lt.post("/v1/logout", nil, map[string]string{"Cookie": SessionCookie + "=" + c.Value, "Sec-Fetch-Site": "same-origin"})
	if got := res.Header.Get("Set-Cookie"); !strings.Contains(got, SessionCookie+"=;") || !strings.Contains(got, "Max-Age=0") {
		t.Errorf("logout cookie: %q", got)
	}
	if st := rpc(map[string]string{"Sec-Fetch-Site": "same-origin"}); st != 401 {
		t.Errorf("after logout: %d", st)
	}
}

func TestLogin_PasswordChangeEndsOtherSessions(t *testing.T) {
	lt := newLoginTest(t)
	if err := lt.call(lt.paired, "SetupSignIn", nil, "sam", goodPassword); err != nil {
		t.Fatal(err)
	}
	_, a := lt.login("sam", goodPassword, "")
	_, b := lt.login("sam", goodPassword, "")
	phoneA := &Client{URL: lt.ts.URL, Token: a["token"].(string)}
	phoneB := &Client{URL: lt.ts.URL, Token: b["token"].(string)}
	if err := lt.call(phoneA, "ChangePassword", nil, "wrong", "a brand new long phrase"); err == nil {
		t.Error("changed with a wrong current password")
	}
	if err := lt.call(phoneA, "ChangePassword", nil, goodPassword, "a brand new long phrase"); err != nil {
		t.Fatal(err)
	}
	if err := lt.call(phoneA, "Me", nil); err != nil {
		t.Errorf("the device that changed it was signed out: %v", err)
	}
	if err := lt.call(phoneB, "Me", nil); code(err) != 401 {
		t.Errorf("another session still works: %v", err)
	}
	if err := lt.call(lt.paired, "Me", nil); err != nil {
		t.Errorf("a paired device was signed out: %v", err)
	}
	if st, _ := lt.login("sam", "a brand new long phrase", ""); st != 200 {
		t.Error("the new password doesn't work")
	}
}

func TestLogin_SessionsEnd(t *testing.T) {
	lt := newLoginTest(t)
	if err := lt.call(lt.paired, "SetupSignIn", nil, "sam", goodPassword); err != nil {
		t.Fatal(err)
	}
	_, body := lt.login("sam", goodPassword, "")
	phone := &Client{URL: lt.ts.URL, Token: body["token"].(string)}
	// Pretend the session was last used 31 days ago.
	ds, _ := lt.tok.load()
	for i := range ds {
		if ds[i].Kind == KindLogin {
			ds[i].LastUsed = time.Now().Add(-31 * 24 * time.Hour)
		}
	}
	if err := lt.tok.save(ds); err != nil {
		t.Fatal(err)
	}
	if err := lt.call(phone, "Me", nil); code(err) != 401 {
		t.Errorf("an old session works: %v", err)
	}
	if b, _ := os.ReadFile(lt.tok.Path); strings.Contains(string(b), KindLogin) {
		t.Error("the ended session is still in the file")
	}
	if err := lt.call(lt.paired, "Me", nil); err != nil {
		t.Errorf("a paired device ended: %v", err)
	}
}

// Log out in the web app ends a sign-in session, but a paired device's token
// stays: before sign-in existed, Log out only forgot the token in that
// browser, and the device is unpaired in Devices.
func TestLogin_LogoutKeepsPairedDevices(t *testing.T) {
	lt := newLoginTest(t)
	st, _, _ := lt.post("/v1/logout", nil, map[string]string{"Authorization": "Bearer " + lt.paired.Token})
	if st != 200 {
		t.Fatalf("logout: %d", st)
	}
	if err := lt.call(lt.paired, "Me", nil); err != nil {
		t.Fatalf("the paired device was revoked: %v", err)
	}
	if err := lt.call(lt.paired, "SetupSignIn", nil, "sam", goodPassword); err != nil {
		t.Fatal(err)
	}
	_, b := lt.login("sam", goodPassword, "")
	phone := &Client{URL: lt.ts.URL, Token: b["token"].(string)}
	lt.post("/v1/logout", nil, map[string]string{"Authorization": "Bearer " + phone.Token})
	if err := lt.call(phone, "Me", nil); err == nil {
		t.Fatal("the session still works after logout")
	}
}
