package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPairing(t *testing.T) {
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	tok := &Tokens{Path: filepath.Join(t.TempDir(), "devices.json")}
	p := &Pairing{Tokens: tok, Now: func() time.Time { return now }}

	pc, err := p.New("")
	if err != nil {
		t.Fatal(err)
	}
	if len(pc.Code) != 9 || pc.Code[4] != '-' || strings.ContainsAny(pc.Code, "01OI") {
		t.Fatalf("code = %q", pc.Code)
	}
	// Lower case and spaces are fine; the device picks its name.
	name, token, err := p.Pair(" "+strings.ToLower(strings.ReplaceAll(pc.Code, "-", " "))+" ", "Aslam's iPhone")
	if err != nil {
		t.Fatal(err)
	}
	if name != "Aslam-s-iPhone" || !strings.HasPrefix(token, "gts_") {
		t.Fatalf("name=%q token=%q", name, token)
	}
	if got, ok := tok.Check(token); !ok || got != name {
		t.Fatal("token not saved")
	}
	if _, _, err := p.Pair(pc.Code, "again"); err != ErrPairCode {
		t.Fatalf("a code works once: %v", err)
	}

	// A name chosen on the server wins; a taken name gets a number.
	pc2, _ := p.New("Aslam-s-iPhone")
	if name, _, _ := p.Pair(pc2.Code, "whatever"); name != "Aslam-s-iPhone-2" {
		t.Fatalf("second name = %q", name)
	}

	// Codes expire.
	pc3, _ := p.New("")
	now = now.Add(PairCodeTTL + time.Second)
	if _, _, err := p.Pair(pc3.Code, "late"); err != ErrPairCode || len(p.Open()) != 0 {
		t.Fatalf("expired code: %v, open=%v", err, p.Open())
	}

	// Too many wrong guesses close all open codes.
	pc4, _ := p.New("")
	for i := 0; i < maxPairFailures; i++ {
		_, _, _ = p.Pair("AAAA-AAAA", "x")
	}
	if _, _, err := p.Pair(pc4.Code, "x"); err != ErrPairCode {
		t.Fatal("codes should be closed after many wrong guesses")
	}
	if _, err := p.New("bad name!"); err == nil {
		t.Error("bad device name accepted")
	}
}

func TestPairEndpoint(t *testing.T) {
	tok := &Tokens{Path: filepath.Join(t.TempDir(), "devices.json")}
	s := &Server{Target: &target{}, Tokens: tok, Pairing: &Pairing{Tokens: tok}}
	h := s.Handler()
	pc, _ := s.Pairing.New("laptop")

	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/v1/pair", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
		h.ServeHTTP(rec, req)
		return rec
	}
	// Only JSON is read: form posts from other websites are turned away.
	for _, ct := range []string{"", "text/plain", "application/x-www-form-urlencoded"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/v1/pair", bytes.NewBufferString(`{"code":"`+pc.Code+`","device":"x"}`))
		if ct != "" {
			req.Header.Set("Content-Type", ct)
		}
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnsupportedMediaType {
			t.Fatalf("content type %q: %d", ct, rec.Code)
		}
	}
	// No CORS headers: other websites can't read the answers.
	rec0 := httptest.NewRecorder()
	req0 := httptest.NewRequest(http.MethodOptions, "/v1/pair", nil)
	req0.Header.Set("Origin", "https://example.com")
	h.ServeHTTP(rec0, req0)
	if got := rec0.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("CORS header sent: %q", got)
	}
	if rec := post(`{"code":"WRONG-CODE","device":"x"}`); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong code: %d", rec.Code)
	}
	rec := post(`{"code":"` + pc.Code + `","device":"ignored"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("pair: %d %s", rec.Code, rec.Body)
	}
	var out struct{ Device, Token string }
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.Device != "laptop" || out.Token == "" {
		t.Fatalf("out = %+v", out)
	}
	if _, ok := tok.Check(out.Token); !ok {
		t.Fatal("token not accepted")
	}
}

func TestPairDeviceClient(t *testing.T) {
	tok := &Tokens{Path: filepath.Join(t.TempDir(), "devices.json")}
	s := &Server{Target: &target{}, Tokens: tok, Pairing: &Pairing{Tokens: tok}}
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	pc, _ := s.Pairing.New("macbook-app")
	ctx := context.Background()
	if _, err := PairDevice(ctx, ts.URL, "WRONG-CODE", "x"); err == nil || !strings.Contains(err.Error(), "pairing code") {
		t.Fatalf("wrong code: %v", err)
	}
	token, err := PairDevice(ctx, strings.TrimPrefix(ts.URL, "http://"), pc.Code, "ignored")
	if err != nil || !strings.HasPrefix(token, "gts_") {
		t.Fatalf("pair: %q, %v", token, err)
	}
	if _, ok := tok.Check(token); !ok {
		t.Error("the token from pairing is not valid")
	}
	if _, err := PairDevice(ctx, ts.URL, pc.Code, "x"); err == nil {
		t.Error("a pairing code worked twice")
	}
}

// A failed save (here: the folder is missing) does not use up the code:
// it works once the problem is fixed.
func TestPairSaveFailureKeepsCode(t *testing.T) {
	dir := t.TempDir()
	tok := &Tokens{Path: filepath.Join(dir, "missing", "devices.json")}
	p := &Pairing{Tokens: tok}
	pc, _ := p.New("phone")
	if _, _, err := p.Pair(pc.Code, ""); err == nil {
		t.Fatal("pairing worked without a folder to save into")
	}
	if len(p.Open()) != 1 {
		t.Fatalf("the code was used up by a failed save: open = %+v", p.Open())
	}
	tok.Path = filepath.Join(dir, "devices.json")
	name, token, err := p.Pair(pc.Code, "")
	if err != nil || name != "phone" || !strings.HasPrefix(token, "gts_") {
		t.Fatalf("second try: %q %q %v", name, token, err)
	}
	if _, _, err := p.Pair(pc.Code, ""); !errors.Is(err, ErrPairCode) {
		t.Errorf("a used code worked again: %v", err)
	}
	// A code cancelled while its device is being saved does not come back
	// when the save fails: Pair only returns a code still marked in use.
	tok.Path = filepath.Join(dir, "missing", "devices.json")
	pc2, _ := p.New("tablet")
	p.mu.Lock()
	code2 := normalizeCode(pc2.Code)
	p.inUse[code2] = p.codes[code2] // as Pair does before saving
	delete(p.codes, code2)
	p.mu.Unlock()
	p.Cancel(pc2.Code)
	p.mu.Lock()
	_, still := p.inUse[code2]
	p.mu.Unlock()
	if still {
		t.Error("Cancel left the code in use")
	}
}

// Many devices with the same name pairing at once get different names and
// no errors.
func TestPairSameNameAtOnce(t *testing.T) {
	tok := &Tokens{Path: filepath.Join(t.TempDir(), "devices.json")}
	p := &Pairing{Tokens: tok}
	const n = 12
	codes := make([]string, n)
	for i := range codes {
		pc, _ := p.New("")
		codes[i] = pc.Code
	}
	var wg sync.WaitGroup
	names := make([]string, n)
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			names[i], _, errs[i] = p.Pair(codes[i], "iphone")
		}(i)
	}
	wg.Wait()
	seen := map[string]bool{}
	for i := range names {
		if errs[i] != nil {
			t.Errorf("pair %d: %v", i, errs[i])
		}
		if seen[names[i]] {
			t.Errorf("name %q given twice", names[i])
		}
		seen[names[i]] = true
	}
	ds, _ := tok.List()
	if len(ds) != n || !seen["iphone"] || !seen["iphone-12"] {
		t.Errorf("devices = %d, names = %v", len(ds), names)
	}
	if len(p.Open()) != 0 {
		t.Errorf("codes left: %v", p.Open())
	}
}

// Wrong codes are forgotten slowly, so typos spread over a long time don't
// close the codes, but many guesses in a short time still do.
func TestPairFailuresFade(t *testing.T) {
	tok := &Tokens{Path: filepath.Join(t.TempDir(), "devices.json")}
	now := time.Now()
	p := &Pairing{Tokens: tok, Now: func() time.Time { return now }}
	for i := 0; i < maxPairFailures+5; i++ { // one typo a minute for a while
		_, _, _ = p.Pair("AAAA-AAAA", "x")
		now = now.Add(pairFailureForget)
	}
	pc, _ := p.New("")
	for i := 0; i < maxPairFailures-2; i++ { // then a few quick ones
		_, _, _ = p.Pair("AAAA-AAAA", "x")
	}
	if _, _, err := p.Pair(pc.Code, "x"); err != nil {
		t.Fatalf("slow typos closed the codes: %v", err)
	}
}

func TestPairLink(t *testing.T) {
	for _, c := range []struct{ addr, code, want string }{
		{"https://mac.tail1.ts.net", "ABCD-EFGH", "https://mac.tail1.ts.net/#pair=ABCD-EFGH"},
		{"https://mac.tail1.ts.net/", "abcdefgh", "https://mac.tail1.ts.net/#pair=ABCD-EFGH"},
		{"http://127.0.0.1:8787", "ab cd ef gh", "http://127.0.0.1:8787/#pair=ABCD-EFGH"},
	} {
		if got := PairLink(c.addr, c.code); got != c.want {
			t.Errorf("PairLink(%q, %q) = %q, want %q", c.addr, c.code, got, c.want)
		}
	}
}
