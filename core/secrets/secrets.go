// Package secrets stores small secrets such as API keys. The app uses the
// OS keychain (package oskeyring); tests use Mem.
package secrets

import (
	"errors"
	"sync"
)

// ErrNotFound means no secret is stored under that name.
var ErrNotFound = errors.New("secret not found")

// Store keeps named secrets.
type Store interface {
	Get(name string) (string, error) // ErrNotFound if missing
	Set(name, value string) error
	Delete(name string) error // nil if it did not exist
}

// Mem is an in-memory Store for tests. Set it to fail with FailWith to
// simulate a machine without a working keychain.
type Mem struct {
	mu       sync.Mutex
	m        map[string]string
	FailWith error
}

func (s *Mem) Get(name string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.FailWith != nil {
		return "", s.FailWith
	}
	v, ok := s.m[name]
	if !ok {
		return "", ErrNotFound
	}
	return v, nil
}

func (s *Mem) Set(name, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.FailWith != nil {
		return s.FailWith
	}
	if s.m == nil {
		s.m = map[string]string{}
	}
	s.m[name] = value
	return nil
}

func (s *Mem) Delete(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.FailWith != nil {
		return s.FailWith
	}
	delete(s.m, name)
	return nil
}
