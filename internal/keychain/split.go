package keychain

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	// splitPrefix starts the item that stands for a split value. The full
	// form is splitPrefix + "<number of parts>:<SHA-256 of the value>".
	splitPrefix = "plumb-split:"
	// maxParts bounds how many items one value may take; far above any
	// token, it keeps a damaged header from causing a very long loop.
	maxParts = 64
)

// errDamaged means the parts of a value don't add up, for example because
// saving it was interrupted.
var errDamaged = errors.New("stored in parts that don't match (sign in again)")

// split is a Store for keychains that limit the size of an item. A value
// over max bytes is cut into numbered items, and the item under its own key
// says how many there are.
type split struct {
	items Store
	max   int
}

func partKey(key string, n int) string { return key + "." + strconv.Itoa(n) }

// Get returns the secret stored under key.
func (s split) Get(key string) (string, error) {
	head, err := s.items.Get(key)
	if err != nil || !strings.HasPrefix(head, splitPrefix) {
		return head, err
	}
	count, sum, ok := parseHeader(head)
	if !ok {
		return "", fmt.Errorf("keychain item %s: %w", key, errDamaged)
	}
	var b strings.Builder
	for n := 1; n <= count; n++ {
		part, err := s.items.Get(partKey(key, n))
		if errors.Is(err, ErrNotFound) {
			return "", fmt.Errorf("keychain item %s: %w", key, errDamaged)
		}
		if err != nil {
			return "", err
		}
		b.WriteString(part)
	}
	if checksum(b.String()) != sum {
		return "", fmt.Errorf("keychain item %s: %w", key, errDamaged)
	}
	return b.String(), nil
}

// Set stores value under key, replacing any previous value.
func (s split) Set(key, value string) error {
	old, err := s.partCount(key)
	if err != nil {
		return err
	}
	head := value
	var parts []string
	if len(value) > s.max || strings.HasPrefix(value, splitPrefix) {
		parts = cut(value, s.max)
		if len(parts) > maxParts {
			return fmt.Errorf("keychain item %s: %d bytes is too long to store", key, len(value))
		}
		head = splitPrefix + strconv.Itoa(len(parts)) + ":" + checksum(value)
	}
	for i, part := range parts {
		if err := s.items.Set(partKey(key, i+1), part); err != nil {
			return err
		}
	}
	if err := s.items.Set(key, head); err != nil {
		return err
	}
	// The value is saved by now; the next Set or Delete retries the cleanup.
	if err := s.deleteParts(key, len(parts)+1, old); err != nil {
		slog.Warn("could not remove old keychain items", "key", key, "err", err)
	}
	return nil
}

// Delete removes the secret stored under key.
func (s split) Delete(key string) error {
	old, err := s.partCount(key)
	if err != nil {
		return err
	}
	// The header goes last: until then, a failed Delete can be repeated.
	if err := s.deleteParts(key, 1, old); err != nil {
		return err
	}
	return s.items.Delete(key)
}

// partCount is the number of parts the value under key has now: 0 when it
// is missing, not split or has a damaged header.
func (s split) partCount(key string) (int, error) {
	head, err := s.items.Get(key)
	if errors.Is(err, ErrNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	count, _, _ := parseHeader(head)
	return count, nil
}

// deleteParts removes the parts from number first up to last, and any that
// follow them (left by an interrupted Set or cleanup). It goes from the
// highest number down, so an interruption leaves no gap that would hide the
// remaining parts from the next call.
func (s split) deleteParts(key string, first, last int) error {
	end := max(first-1, last)
	for {
		_, err := s.items.Get(partKey(key, end+1))
		if errors.Is(err, ErrNotFound) {
			break
		}
		if err != nil {
			return err
		}
		end++
	}
	for n := end; n >= first; n-- {
		if err := s.items.Delete(partKey(key, n)); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return nil
}

func parseHeader(head string) (count int, sum string, ok bool) {
	rest, found := strings.CutPrefix(head, splitPrefix)
	if !found {
		return 0, "", false
	}
	num, sum, found := strings.Cut(rest, ":")
	count, err := strconv.Atoi(num)
	if !found || err != nil || count < 1 || count > maxParts {
		return 0, "", false
	}
	return count, sum, true
}

func checksum(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// cut splits value into parts of at most max bytes without cutting a UTF-8
// character in half: go-keyring takes an item that isn't valid UTF-8 for
// UTF-16 on Windows and would return something else.
func cut(value string, max int) []string {
	var parts []string
	for len(value) > max {
		end := max
		for end > max-utf8.UTFMax+1 && !utf8.RuneStart(value[end]) {
			end--
		}
		parts = append(parts, value[:end])
		value = value[end:]
	}
	return append(parts, value)
}
