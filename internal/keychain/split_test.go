package keychain

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

const testMax = 100

// limited is a Memory that refuses items over testMax, as Windows does.
type limited struct{ *Memory }

func (l limited) Set(key, value string) error {
	if len(value) > testMax {
		return errors.New("data too big")
	}
	return l.Memory.Set(key, value)
}

func newSplit() (split, *Memory) {
	m := NewMemory()
	return split{items: limited{m}, max: testMax}, m
}

func TestSplitRoundTrip(t *testing.T) {
	tests := []struct {
		name  string
		value string
		items int
	}{
		{"empty", "", 1},
		{"at the limit", strings.Repeat("a", testMax), 1},
		{"just over the limit", strings.Repeat("a", testMax+1), 3},
		{"many parts", strings.Repeat("abcdefg", testMax), 8},
		{"looks like a header", splitPrefix + "1:x", 2},
		{"multi-byte characters", "a" + strings.Repeat("é", testMax), 4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, m := newSplit()
			if err := s.Set("k", tt.value); err != nil {
				t.Fatal(err)
			}
			if got, err := s.Get("k"); err != nil || got != tt.value {
				t.Errorf("Get = %q, %v; want %q", got, err, tt.value)
			}
			if m.Len() != tt.items {
				t.Errorf("stored %d items, want %d", m.Len(), tt.items)
			}
			for key, item := range m.items {
				if !utf8.ValidString(item) {
					t.Errorf("item %s cuts a character in half", key)
				}
			}
			if err := s.Delete("k"); err != nil || m.Len() != 0 {
				t.Errorf("Delete = %v, %d items left", err, m.Len())
			}
		})
	}
}

func TestSplitReplacingLeavesNoOldParts(t *testing.T) {
	s, m := newSplit()
	for _, size := range []int{5 * testMax, 2 * testMax, 10} {
		value := strings.Repeat("x", size)
		if err := s.Set("k", value); err != nil {
			t.Fatal(err)
		}
		if got, err := s.Get("k"); err != nil || got != value {
			t.Fatalf("size %d: Get = %d bytes, %v", size, len(got), err)
		}
	}
	if m.Len() != 1 {
		t.Errorf("%d items left, want 1", m.Len())
	}
}

func TestSplitReportsDamagedValues(t *testing.T) {
	tests := []struct {
		name   string
		damage func(m *Memory) error
	}{
		{"missing part", func(m *Memory) error { return m.Delete(partKey("k", 1)) }},
		{"part of another value", func(m *Memory) error { return m.Set(partKey("k", 1), "other") }},
		{"bad header", func(m *Memory) error { return m.Set("k", splitPrefix+"nope") }},
		{"absurd part count", func(m *Memory) error { return m.Set("k", splitPrefix+"999999999:x") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, m := newSplit()
			if err := s.Set("k", strings.Repeat("a", 3*testMax)); err != nil {
				t.Fatal(err)
			}
			if err := tt.damage(m); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Get("k"); !errors.Is(err, errDamaged) {
				t.Errorf("Get = %v, want errDamaged", err)
			}
			// Signing in again must repair it.
			if err := s.Set("k", "new"); err != nil {
				t.Fatal(err)
			}
			if got, err := s.Get("k"); err != nil || got != "new" {
				t.Errorf("after Set: Get = %q, %v", got, err)
			}
		})
	}
}

// flaky fails every Delete once allowed deletes are used up.
type flaky struct {
	*Memory
	allowed int
}

func (f *flaky) Delete(key string) error {
	if f.allowed == 0 {
		return errors.New("keychain is locked")
	}
	f.allowed--
	return f.Memory.Delete(key)
}

func TestSplitInterruptedCleanupIsFinishedLater(t *testing.T) {
	m := &flaky{Memory: NewMemory(), allowed: 1}
	s := split{items: m, max: testMax}
	if err := s.Set("k", strings.Repeat("a", 5*testMax+1)); err != nil {
		t.Fatal(err)
	}
	// The new value is saved, though its old parts can't all be removed.
	if err := s.Set("k", "short"); err != nil {
		t.Fatalf("Set = %v, want the cleanup failure only logged", err)
	}
	if got, err := s.Get("k"); err != nil || got != "short" {
		t.Fatalf("Get = %q, %v", got, err)
	}
	if err := s.Delete("k"); err == nil {
		t.Fatal("Delete must report secrets it could not remove")
	}
	m.allowed = 100
	if err := s.Delete("k"); err != nil || m.Len() != 0 {
		t.Errorf("Delete = %v, %d items left behind", err, m.Len())
	}
}

func TestSplitNotFound(t *testing.T) {
	s, _ := newSplit()
	if _, err := s.Get("k"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get = %v, want ErrNotFound", err)
	}
	if err := s.Delete("k"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Delete = %v, want ErrNotFound", err)
	}
}
