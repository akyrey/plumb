package keychain

import (
	"errors"
	"testing"

	"github.com/zalando/go-keyring"
)

func TestMemoryRoundTrip(t *testing.T) {
	m := NewMemory()
	if _, err := m.Get("k"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get on empty store = %v, want ErrNotFound", err)
	}
	if err := m.Set("k", "v"); err != nil {
		t.Fatal(err)
	}
	if v, err := m.Get("k"); err != nil || v != "v" {
		t.Fatalf("Get = %q, %v", v, err)
	}
	if err := m.Delete("k"); err != nil {
		t.Fatal(err)
	}
	if err := m.Delete("k"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second Delete = %v, want ErrNotFound", err)
	}
}

func TestSystemMapsNotFound(t *testing.T) {
	keyring.MockInit() // replaces the OS keychain for this test binary
	s := System{Service: "plumb-test"}
	if _, err := s.Get("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get = %v, want ErrNotFound", err)
	}
	if err := s.Delete("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete = %v, want ErrNotFound", err)
	}
	if err := s.Set("k", "secret"); err != nil {
		t.Fatal(err)
	}
	if v, err := s.Get("k"); err != nil || v != "secret" {
		t.Fatalf("Get = %q, %v", v, err)
	}
}
