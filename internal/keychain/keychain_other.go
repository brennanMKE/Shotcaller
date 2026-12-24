//go:build !darwin

package keychain

import (
	"errors"

	"github.com/zalando/go-keyring"
)

type system struct{}

// System is the Credential Manager on Windows, and the Secret Service on Linux.
func System() Keychain { return system{} }

func (system) Available() bool { return available() }

func (system) Get(name string) (string, error) {
	secret, err := keyring.Get(service, name)
	if errors.Is(err, keyring.ErrNotFound) {
		err = ErrMissing
	}
	return secret, err
}

func (system) Set(name, secret string) error { return keyring.Set(service, name, secret) }

func (system) Delete(name string) error {
	err := keyring.Delete(service, name)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}
