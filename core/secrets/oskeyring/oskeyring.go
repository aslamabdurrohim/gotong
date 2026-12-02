// Package oskeyring stores secrets in the OS keychain: the macOS Keychain,
// Windows Credential Manager, or the Secret Service on Linux.
package oskeyring

import (
	"errors"

	"github.com/zalando/go-keyring"

	"github.com/aslamabdurrohim/gotong/core/secrets"
)

// Keyring is a secrets.Store backed by the OS keychain. Every secret is
// saved under the same service name, with the secret's name as account.
type Keyring struct {
	Service string // e.g. "gotong"
}

var _ secrets.Store = Keyring{}

func (k Keyring) Get(name string) (string, error) {
	v, err := keyring.Get(k.Service, name)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", secrets.ErrNotFound
	}
	return v, err
}

func (k Keyring) Set(name, value string) error {
	return keyring.Set(k.Service, name, value)
}

func (k Keyring) Delete(name string) error {
	err := keyring.Delete(k.Service, name)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}
