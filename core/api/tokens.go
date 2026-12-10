package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

// Device is one client allowed to use the server. Only a hash of its token
// is stored.
type Device struct {
	Name      string    `json:"name"`
	Hash      string    `json:"hash"`
	CreatedAt time.Time `json:"createdAt"`
}

// ErrNoDevice means no device has that name.
var ErrNoDevice = errors.New("no such device")

// Tokens keeps device tokens in a JSON file (mode 0600).
type Tokens struct {
	Path string
	mu   sync.Mutex
}

func hashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

func (t *Tokens) load() ([]Device, error) {
	b, err := os.ReadFile(t.Path)
	if errors.Is(err, os.ErrNotExist) {
		return []Device{}, nil
	}
	if err != nil {
		return nil, err
	}
	var ds []Device
	if err := json.Unmarshal(b, &ds); err != nil {
		return nil, fmt.Errorf("%s: %w", t.Path, err)
	}
	return ds, nil
}

func (t *Tokens) save(ds []Device) error {
	b, err := json.MarshalIndent(ds, "", "  ")
	if err != nil {
		return err
	}
	tmp := t.Path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, t.Path)
}

// Add creates a device and returns its token. The token is shown once and
// cannot be recovered; revoke and add again if it is lost.
func (t *Tokens) Add(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, " \t\n") {
		return "", errors.New("device name must be one word, e.g. macbook or phone")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	ds, err := t.load()
	if err != nil {
		return "", err
	}
	for _, d := range ds {
		if d.Name == name {
			return "", fmt.Errorf("device %q already exists (revoke it first)", name)
		}
	}
	token, err := newToken()
	if err != nil {
		return "", err
	}
	ds = append(ds, Device{Name: name, Hash: hashToken(token), CreatedAt: time.Now().UTC()})
	return token, t.save(ds)
}

func newToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "gts_" + hex.EncodeToString(b), nil
}

// AddUnique creates a device named base, or base-2, base-3… when that name
// is taken. Choosing the name and saving happen under one lock, so two
// devices pairing at once never get the same name.
func (t *Tokens) AddUnique(base string) (name, token string, err error) {
	base = strings.TrimSpace(base)
	if base == "" || strings.ContainsAny(base, " \t\n") {
		return "", "", errors.New("device name must be one word, e.g. macbook or phone")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	ds, err := t.load()
	if err != nil {
		return "", "", err
	}
	taken := map[string]bool{}
	for _, d := range ds {
		taken[d.Name] = true
	}
	name = base
	for i := 2; taken[name]; i++ {
		name = fmt.Sprintf("%s-%d", base, i)
	}
	if token, err = newToken(); err != nil {
		return "", "", err
	}
	ds = append(ds, Device{Name: name, Hash: hashToken(token), CreatedAt: time.Now().UTC()})
	if err := t.save(ds); err != nil {
		return "", "", err
	}
	return name, token, nil
}

// List returns the devices sorted by name.
func (t *Tokens) List() ([]Device, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	ds, err := t.load()
	sort.Slice(ds, func(i, j int) bool { return ds[i].Name < ds[j].Name })
	return ds, err
}

// Revoke removes a device; its token stops working at once.
func (t *Tokens) Revoke(name string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	ds, err := t.load()
	if err != nil {
		return err
	}
	for i, d := range ds {
		if d.Name == name {
			return t.save(append(ds[:i], ds[i+1:]...))
		}
	}
	return ErrNoDevice
}

// Check returns the device that owns token.
func (t *Tokens) Check(token string) (string, bool) {
	if token == "" {
		return "", false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	ds, err := t.load()
	if err != nil {
		return "", false
	}
	h := hashToken(token)
	for _, d := range ds {
		if d.Hash == h {
			return d.Name, true
		}
	}
	return "", false
}
