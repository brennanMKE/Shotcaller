// Package keychain keeps the app's secrets in the system's keychain.
package keychain

import (
	"errors"
	"sync"
)

const service = "Shotcaller"

// ErrMissing means the keychain has no secret with that name.
var ErrMissing = errors.New("the keychain has no such secret")

// Keychain holds secrets by name. A call can wait for the person to unlock it
// or to allow access.
type Keychain interface {
	Available() bool
	Get(name string) (string, error)
	Set(name, secret string) error
	Delete(name string) error // no error if it is not there
}

// Memory is a Keychain for tests.
type Memory struct {
	Err error // what every call returns, if set

	mu      sync.Mutex
	secrets map[string]string
}

func (m *Memory) Available() bool { return true }

func (m *Memory) Get(name string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	secret, ok := m.secrets[name]
	if m.Err == nil && !ok {
		return "", ErrMissing
	}
	return secret, m.Err
}

func (m *Memory) Set(name, secret string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return m.Err
	}
	if m.secrets == nil {
		m.secrets = map[string]string{}
	}
	m.secrets[name] = secret
	return nil
}

func (m *Memory) Delete(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err == nil {
		delete(m.secrets, name)
	}
	return m.Err
}
