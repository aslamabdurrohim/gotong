package api

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"math/big"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Pairing codes let a new device get its own token without copying one by
// hand: the server's setup page shows a short code, the device sends it once
// to POST /v1/pair and receives a token. Like a one-time door code: it works
// once, for ten minutes.
const (
	PairCodeTTL      = 10 * time.Minute
	pairCodeLen      = 8
	pairCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // no 0/O, 1/I
	maxPairFailures  = 10                                 // wrong codes before all open codes are dropped
	// pairFailureForget: one wrong code is forgotten after this long, so a
	// few typos spread over days don't add up.
	pairFailureForget = time.Minute
)

// Errors from pairing, worded for the person entering the code.
var (
	ErrPairCode = errors.New("that pairing code is wrong or has expired; make a new one on the server's setup page")
)

// PairCode is a code waiting to be used.
type PairCode struct {
	Code      string    `json:"code"` // shown as XXXX-XXXX
	Device    string    `json:"device,omitempty"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// Pairing keeps open pairing codes in memory.
type Pairing struct {
	Tokens *Tokens
	Now    func() time.Time // tests

	mu       sync.Mutex
	codes    map[string]PairCode // by code without the dash
	inUse    map[string]PairCode // codes being used right now (their device is being saved)
	failures int
	lastFail time.Time
}

func (p *Pairing) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

// FormatCode shows a code as XXXX-XXXX.
func FormatCode(c string) string {
	if len(c) == pairCodeLen {
		return c[:4] + "-" + c[4:]
	}
	return c
}

// PairLink is a link that opens the web app at address with code filled in:
// <address>/#pair=XXXX-XXXX. The code is after "#", so browsers never send it
// to the server, to proxies or in the Referer header; the app removes it from
// the address bar at once and still waits for the person to tap Connect.
func PairLink(address, code string) string {
	return strings.TrimRight(address, "/") + "/#pair=" + FormatCode(normalizeCode(code))
}

func normalizeCode(s string) string {
	s = strings.ToUpper(s)
	return strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' {
			return -1
		}
		return r
	}, s)
}

// New makes a code. device is an optional name for the new device; the
// device may also choose its own name when pairing.
func (p *Pairing) New(device string) (PairCode, error) {
	device = strings.TrimSpace(device)
	if device != "" && !deviceNameRE.MatchString(device) {
		return PairCode{}, errors.New("device name: letters, digits, - and _ only, up to 32")
	}
	b := make([]byte, pairCodeLen)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(pairCodeAlphabet))))
		if err != nil {
			return PairCode{}, err
		}
		b[i] = pairCodeAlphabet[n.Int64()]
	}
	pc := PairCode{Code: string(b), Device: device, ExpiresAt: p.now().Add(PairCodeTTL)}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.codes == nil {
		p.codes = map[string]PairCode{}
	}
	p.dropExpired()
	p.codes[pc.Code] = pc
	pc.Code = FormatCode(pc.Code)
	return pc, nil
}

// Open lists codes that can still be used.
func (p *Pairing) Open() []PairCode {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.dropExpired()
	out := make([]PairCode, 0, len(p.codes))
	for _, c := range p.codes {
		c.Code = FormatCode(c.Code)
		out = append(out, c)
	}
	return out
}

// Cancel drops a code.
func (p *Pairing) Cancel(code string) {
	p.mu.Lock()
	delete(p.codes, normalizeCode(code))
	delete(p.inUse, normalizeCode(code))
	p.mu.Unlock()
}

func (p *Pairing) dropExpired() {
	now := p.now()
	for k, c := range p.codes {
		if !now.Before(c.ExpiresAt) {
			delete(p.codes, k)
		}
	}
}

var deviceNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,31}$`)

// Pair uses a code: it makes a device and returns its name and token. A
// taken name gets a number ("phone-2").
func (p *Pairing) Pair(code, device string) (name, token string, err error) {
	code = normalizeCode(code)
	p.mu.Lock()
	p.dropExpired()
	var found PairCode
	ok := false
	for k, c := range p.codes { // constant-time compare against every open code
		if subtle.ConstantTimeCompare([]byte(k), []byte(code)) == 1 {
			found, ok = c, true
		}
	}
	if !ok {
		if n := int(p.now().Sub(p.lastFail) / pairFailureForget); n > 0 {
			p.failures = max(0, p.failures-n)
		}
		p.failures++
		p.lastFail = p.now()
		if p.failures >= maxPairFailures { // someone is guessing: close all doors
			p.codes, p.inUse, p.failures = map[string]PairCode{}, map[string]PairCode{}, 0
		}
		p.mu.Unlock()
		return "", "", ErrPairCode
	}
	// One use only: the code leaves the open list now, so a second request
	// with it fails, but it is only used up once the device is saved. If
	// saving fails (a disk error), it goes back and can be tried again.
	delete(p.codes, code)
	if p.inUse == nil {
		p.inUse = map[string]PairCode{}
	}
	p.inUse[code] = found
	p.mu.Unlock()

	base := found.Device
	if base == "" {
		base = strings.TrimSpace(device)
	}
	name, token, err = p.Tokens.AddUnique(cleanDeviceName(base))

	p.mu.Lock()
	defer p.mu.Unlock()
	if _, still := p.inUse[code]; still {
		delete(p.inUse, code)
		if err != nil && p.now().Before(found.ExpiresAt) { // not cancelled meanwhile: usable again
			p.codes[code] = found
		}
	}
	return name, token, err
}

// cleanDeviceName turns "Aslam's iPhone" into "Aslam-s-iPhone".
func cleanDeviceName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_' || r == '-':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 28 {
		out = out[:28]
	}
	if out == "" {
		out = "device"
	}
	return out
}

// handlePair serves POST /v1/pair {"code": "ABCD-EFGH", "device": "iphone"}.
func (s *Server) handlePair(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use POST"})
		return
	}
	if s.Pairing == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "pairing is not available on this server"})
		return
	}
	// JSON only: a form on another website can post text/plain or form
	// data without asking the browser first, but not JSON.
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "send JSON with Content-Type: application/json"})
		return
	}
	var in struct {
		Code   string `json:"code"`
		Device string `json:"device"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "send JSON: {\"code\": \"…\", \"device\": \"…\"}"})
		return
	}
	name, token, err := s.Pairing.Pair(in.Code, in.Device)
	if errors.Is(err, ErrPairCode) {
		s.logf("pairing: wrong or expired code")
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.logf("pairing: device %q added", name)
	writeJSON(w, http.StatusOK, map[string]string{"device": name, "token": token})
}
