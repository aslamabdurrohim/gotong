package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/hub"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/store"
)

type okLLM struct{}

func (okLLM) StreamChat(context.Context, llm.Request, func(llm.Delta)) (*llm.Result, error) {
	return &llm.Result{Content: "hello back"}, nil
}

// target mimics backend.Backend's shape.
type target struct{ s *service.Service }

func (t *target) Svc() (*service.Service, error) { return t.s, nil }
func (t *target) Send(ch, thread, text string) (service.SendResult, error) {
	return t.s.Send(ch, thread, text)
}
func (t *target) History(ch string) ([]service.Message, error) { return t.s.History(ch) }
func (t *target) Boom() error                                  { return errors.New("boom") }
func (t *target) SetAPIKey(string) error                       { return nil } // hidden
func (t *target) Close()                                       {}             // hidden
func (t *target) SaveTavilyKey(string) error                   { return nil } // logged

func setup(t *testing.T) (*Client, *Tokens, *httptest.Server) {
	t.Helper()
	h := &hub.Hub{}
	svc, err := service.New(&agent.Runner{LLM: okLLM{}}, store.NewMem(),
		[]agent.Agent{{Handle: "assistant", Model: "m"}}, "assistant", h)
	if err != nil {
		t.Fatal(err)
	}
	tok := &Tokens{Path: filepath.Join(t.TempDir(), "devices.json")}
	token, err := tok.Add("laptop")
	if err != nil {
		t.Fatal(err)
	}
	srv := &Server{Target: &target{svc}, Hub: h, Tokens: tok, Version: "test", Ping: 50 * time.Millisecond}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return &Client{URL: ts.URL, Token: token}, tok, ts
}

func code(err error) int {
	var se *StatusError
	if errors.As(err, &se) {
		return se.Code
	}
	return 0
}

func TestRPCAndEvents(t *testing.T) {
	c, _, ts := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if ready, v, err := (&Client{URL: ts.URL}).Health(ctx); err != nil || !ready || v != "test" {
		t.Fatalf("health: %v %q %v", ready, v, err)
	}
	bad := &Client{URL: ts.URL, Token: "nope"}
	if err := bad.Call(ctx, "History", nil, service.MainChannelID); code(err) != 401 {
		t.Fatalf("bad token: %v", err)
	}
	if _, err := bad.Events(ctx); code(err) != 401 {
		t.Fatalf("bad token events: %v", err)
	}
	for _, m := range []string{"SetAPIKey", "Close", "Svc", "nope"} {
		if err := c.Call(ctx, m, nil, "x"); code(err) != 404 {
			t.Errorf("%s: %v", m, err)
		}
	}
	if err := c.Call(ctx, "Send", nil, "only one"); code(err) != 400 {
		t.Errorf("arg count: %v", err)
	}
	if err := c.Call(ctx, "Boom", nil); code(err) != 400 || err.(*StatusError).Message != "boom" {
		t.Errorf("error result: %v", err)
	}

	evs, err := c.Events(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if hello := <-evs; hello.Name != "server:hello" {
		t.Fatalf("first event %q", hello.Name)
	}
	var res service.SendResult
	if err := c.Call(ctx, "Send", &res, service.MainChannelID, "", "hi"); err != nil {
		t.Fatal(err)
	}
	if res.Message.Text != "hi" || len(res.Agents) != 1 {
		t.Fatalf("send result %+v", res)
	}
	for ev := range evs {
		if ev.Name == service.EvRunEnd {
			var end service.RunEnd
			if err := json.Unmarshal(ev.Data, &end); err != nil || end.Message == nil || end.Message.Text != "hello back" {
				t.Fatalf("run end %s (%v)", ev.Data, err)
			}
			break
		}
	}
	var hist []service.Message
	if err := c.Call(ctx, "History", &hist, service.MainChannelID); err != nil || len(hist) != 2 {
		t.Fatalf("history %d (%v)", len(hist), err)
	}
}

func TestRevokeClosesStream(t *testing.T) {
	c, tok, _ := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	evs, err := c.Events(ctx)
	if err != nil {
		t.Fatal(err)
	}
	<-evs // hello
	if err := tok.Revoke("laptop"); err != nil {
		t.Fatal(err)
	}
	for range evs {
	}
	if ctx.Err() != nil {
		t.Fatal("stream was not closed after revoke")
	}
	if err := c.Call(ctx, "History", nil, service.MainChannelID); code(err) != 401 {
		t.Fatalf("revoked token still works: %v", err)
	}
}

func TestTokens(t *testing.T) {
	tok := &Tokens{Path: filepath.Join(t.TempDir(), "devices.json")}
	a, err := tok.Add("mac")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tok.Add("mac"); err == nil {
		t.Fatal("duplicate name")
	}
	if _, err := tok.Add("two words"); err == nil {
		t.Fatal("bad name")
	}
	b, _ := tok.Add("phone")
	if n, ok := tok.Check(a); !ok || n != "mac" {
		t.Fatal("check mac")
	}
	if n, ok := tok.Check(b); !ok || n != "phone" {
		t.Fatal("check phone")
	}
	ds, _ := tok.List()
	if len(ds) != 2 || ds[0].Name != "mac" || ds[0].Hash == a {
		t.Fatalf("list %+v", ds)
	}
	if err := tok.Revoke("ghost"); !errors.Is(err, ErrNoDevice) {
		t.Fatal("revoke unknown")
	}
	tok.Revoke("mac")
	if _, ok := tok.Check(a); ok {
		t.Fatal("revoked")
	}
	if _, ok := tok.Check(""); ok {
		t.Fatal("empty token")
	}
}

func (t *target) DefaultModel() string { return "m" }

func TestProbe(t *testing.T) {
	c, _, ts := setup(t)
	ctx := context.Background()
	if v, err := Probe(ctx, ts.URL+"/", c.Token); err != nil || v != "test" {
		t.Fatalf("probe ok: %q %v", v, err)
	}
	if _, err := Probe(ctx, ts.URL, "gts_bad"); err == nil {
		t.Fatal("bad token accepted")
	}
	if _, err := Probe(ctx, "http://127.0.0.1:1", c.Token); err == nil {
		t.Fatal("closed port accepted")
	}
	for in, want := range map[string]string{
		"100.1.2.3:8787":      "http://100.1.2.3:8787",
		" http://host:8787/ ": "http://host:8787",
		"https://box.ts.net/": "https://box.ts.net",
	} {
		if got, err := NormalizeURL(in); err != nil || got != want {
			t.Errorf("NormalizeURL(%q) = %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "ftp://x", "http://"} {
		if _, err := NormalizeURL(in); err == nil {
			t.Errorf("NormalizeURL(%q) accepted", in)
		}
	}
}

func TestRPCBodyLimit(t *testing.T) {
	c, _, _ := setup(t)
	big := strings.Repeat("é", MaxRPCBody/2) // 2 bytes each in UTF-8 → just over the limit with quotes
	err := c.Call(context.Background(), "History", nil, big)
	var se *StatusError
	if !errors.As(err, &se) || se.Code != 413 || !strings.Contains(se.Message, "MB") {
		t.Fatalf("err = %v", err)
	}
	// 2 million non-ASCII characters (the largest knowledge file) fit.
	ok := strings.Repeat("é", 2_000_000)
	if err := c.Call(context.Background(), "History", nil, ok); err != nil {
		t.Fatalf("2M characters refused: %v", err)
	}
}

func TestHookNeedsNoDeviceToken(t *testing.T) {
	_, _, ts := setup(t)
	resp, err := http.Post(ts.URL+"/v1/hook/grl_unknown", "text/plain", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound { // reaches the routine lookup, not 401
		t.Errorf("status %d", resp.StatusCode)
	}
	// Other paths still need a device token.
	resp, err = http.Post(ts.URL+"/v1/message", "application/json", strings.NewReader(`{"text":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("/v1/message without token: %d", resp.StatusCode)
	}
}

func TestMCPNeedsDeviceToken(t *testing.T) {
	c, _, ts := setup(t)
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`
	post := func(token string) int {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/mcp", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if got := post(""); got != http.StatusUnauthorized {
		t.Errorf("no token: %d", got)
	}
	if got := post("wrong"); got != http.StatusUnauthorized {
		t.Errorf("wrong token: %d", got)
	}
	if got := post(c.Token); got != http.StatusOK {
		t.Errorf("device token: %d", got)
	}
}

// Key changes are logged with the device's name, never with the key.
func TestKeyChangesLogged(t *testing.T) {
	tok := &Tokens{Path: filepath.Join(t.TempDir(), "devices.json")}
	token, err := tok.Add("phone")
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	srv := &Server{Target: &target{}, Hub: &hub.Hub{}, Tokens: tok, Version: "test",
		Log: func(f string, a ...any) { lines = append(lines, fmt.Sprintf(f, a...)) }}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	c := &Client{URL: ts.URL, Token: token}
	if err := c.Call(context.Background(), "SaveTavilyKey", nil, "tvly-very-secret"); err != nil {
		t.Fatal(err)
	}
	all := strings.Join(lines, "\n")
	if !strings.Contains(all, `SaveTavilyKey from device "phone"`) || strings.Contains(all, "very-secret") {
		t.Fatalf("log: %q", all)
	}
}

// A paired device manages devices from the app: it lists them, makes a
// one-time code another device pairs with, and removes other devices, not
// itself. Each change is logged with the device that made it, never the code.
func TestDevicesFromApp(t *testing.T) {
	tok := &Tokens{Path: filepath.Join(t.TempDir(), "devices.json")}
	token, err := tok.Add("phone")
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	srv := &Server{Target: &target{}, Hub: &hub.Hub{}, Tokens: tok, Pairing: &Pairing{Tokens: tok}, Version: "test",
		Log: func(f string, a ...any) { lines = append(lines, fmt.Sprintf(f, a...)) }}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	c := &Client{URL: ts.URL, Token: token}
	ctx := context.Background()

	var ds []DeviceInfo
	if err := c.Call(ctx, "Devices", &ds); err != nil || len(ds) != 1 || ds[0].Name != "phone" || !ds[0].This {
		t.Fatalf("devices %+v, %v", ds, err)
	}
	var pc PairCode
	if err := c.Call(ctx, "NewPairCode", &pc, "laptop"); err != nil || len(pc.Code) != 9 {
		t.Fatalf("code %+v, %v", pc, err)
	}
	newToken, err := PairDevice(ctx, ts.URL, pc.Code, "")
	if err != nil {
		t.Fatalf("pair with the code: %v", err)
	}
	if err := c.Call(ctx, "Devices", &ds); err != nil || len(ds) != 2 {
		t.Fatalf("after pairing %+v, %v", ds, err)
	}
	laptop := &Client{URL: ts.URL, Token: newToken}
	if err := laptop.Call(ctx, "Devices", &ds); err != nil {
		t.Fatal(err)
	}
	for _, d := range ds {
		if d.This != (d.Name == "laptop") {
			t.Errorf("This is wrong for %+v", d)
		}
	}
	all := strings.Join(lines, "\n")
	if !strings.Contains(all, `NewPairCode from device "phone"`) || strings.Contains(all, pc.Code) ||
		strings.Contains(all, strings.ReplaceAll(pc.Code, "-", "")) {
		t.Errorf("log: %q", all)
	}

	// Only a few codes may wait at once.
	for i := 0; i < MaxOpenPairCodes; i++ {
		if err := c.Call(ctx, "NewPairCode", &pc); err != nil {
			t.Fatalf("code %d: %v", i, err)
		}
	}
	if err := c.Call(ctx, "NewPairCode", &pc); err == nil || !strings.Contains(err.Error(), "already waiting") {
		t.Errorf("too many codes: %v", err)
	}

	// Not itself; another device, yes; then its token stops working.
	if err := c.Call(ctx, "RemoveDevice", nil, "phone"); err == nil || !strings.Contains(err.Error(), "Disconnect") {
		t.Errorf("removed itself: %v", err)
	}
	if err := c.Call(ctx, "RemoveDevice", nil, "laptop"); err != nil {
		t.Fatal(err)
	}
	if err := laptop.Call(ctx, "Devices", &ds); code(err) != 401 {
		t.Errorf("removed device still works: %v", err)
	}
	if !strings.Contains(strings.Join(lines, "\n"), `RemoveDevice "laptop" from device "phone"`) {
		t.Errorf("remove not logged: %q", lines)
	}
	if err := c.Call(ctx, "RemoveDevice", nil, "nobody"); err == nil {
		t.Error("removed a device that isn't there")
	}
	if err := c.Call(ctx, "Devices", &ds, "extra"); err == nil {
		t.Error("Devices took an argument")
	}
	ms := strings.Join(srv.Methods(), ",")
	for _, n := range ServerMethods {
		if !strings.Contains(ms, n) {
			t.Errorf("Methods lacks %s", n)
		}
	}
}

func TestNewPairCodeAddress(t *testing.T) {
	tok := &Tokens{Path: filepath.Join(t.TempDir(), "devices.json")}
	token, err := tok.Add("phone")
	if err != nil {
		t.Fatal(err)
	}
	addr := ""
	srv := &Server{Target: &target{}, Hub: &hub.Hub{}, Tokens: tok, Pairing: &Pairing{Tokens: tok}, Version: "test",
		Address: func() string { return addr }}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	c := &Client{URL: ts.URL, Token: token}
	ctx := context.Background()

	var r NewPairCodeResult
	if err := c.Call(ctx, "NewPairCode", &r); err != nil || r.Link != "" || r.Address != "" {
		t.Fatalf("no address known: want no link, got %+v, %v", r, err)
	}
	addr = "https://mac.tail1.ts.net"
	if err := c.Call(ctx, "NewPairCode", &r); err != nil {
		t.Fatal(err)
	}
	if r.Address != addr || r.Link != addr+"/#pair="+r.Code {
		t.Fatalf("got %+v", r)
	}
}
