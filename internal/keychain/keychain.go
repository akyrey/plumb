// Package keychain stores small secrets in the operating system's keychain
// (macOS Keychain, Secret Service on Linux, Credential Manager on Windows), so plumb never writes tokens to
// plain files such as ~/.aws.
package keychain

import (
	"errors"
	"fmt"
	"sync"

	"github.com/zalando/go-keyring"
)

// ErrNotFound is returned by Get and Delete when no item exists for the key.
var ErrNotFound = errors.New("keychain item not found")

// Store reads and writes secrets by key.
type Store interface {
	Get(key string) (string, error)
	Set(key, value string) error
	Delete(key string) error
}

// System is the OS keychain. Every item is filed under Service, with the key
// as its account name.
type System struct {
	Service string
}

// Get returns the secret stored under key.
func (s System) Get(key string) (string, error) {
	v, err := keyring.Get(s.Service, key)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("read %s/%s from keychain: %w", s.Service, key, err)
	}
	return v, nil
}

// Set stores value under key, replacing any previous value.
func (s System) Set(key, value string) error {
	if err := keyring.Set(s.Service, key, value); err != nil {
		return fmt.Errorf("write %s/%s to keychain: %w", s.Service, key, err)
	}
	return nil
}

// Delete removes the item stored under key.
func (s System) Delete(key string) error {
	err := keyring.Delete(s.Service, key)
	if errors.Is(err, keyring.ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("delete %s/%s from keychain: %w", s.Service, key, err)
	}
	return nil
}

// Memory is an in-process Store, for tests.
type Memory struct {
	mu    sync.Mutex
	items map[string]string
}

// NewMemory returns an empty in-memory Store.
func NewMemory() *Memory {
	return &Memory{items: map[string]string{}}
}

// Get returns the value stored under key.
func (m *Memory) Get(key string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.items[key]
	if !ok {
		return "", ErrNotFound
	}
	return v, nil
}

// Set stores value under key.
func (m *Memory) Set(key, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.items[key] = value
	return nil
}

// Delete removes key.
func (m *Memory) Delete(key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.items[key]; !ok {
		return ErrNotFound
	}
	delete(m.items, key)
	return nil
}

// Len returns the number of stored items.
func (m *Memory) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.items)
}
