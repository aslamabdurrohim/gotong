package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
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
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/pair", bytes.NewBufferString(body)))
		return rec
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
