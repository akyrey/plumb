package keychain

import (
	"errors"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

// TestCredentialManager uses the real Windows Credential Manager, whose
// size limit is why long secrets are split.
func TestCredentialManager(t *testing.T) {
	keyring.MockRestore() // other tests in this binary mock it
	s := Open("plumb-test")
	const key = "https://my-org.awsapps.com/start#access"
	t.Cleanup(func() { _ = s.Delete(key) })
	for _, size := range []int{10, maxCredentialBytes, maxCredentialBytes + 1, 4 * maxCredentialBytes} {
		value := strings.Repeat("a", size)
		if err := s.Set(key, value); err != nil {
			t.Fatalf("Set %d bytes: %v", size, err)
		}
		if got, err := s.Get(key); err != nil || got != value {
			t.Fatalf("Get after %d bytes = %d bytes, %v", size, len(got), err)
		}
	}
	if err := s.Delete(key); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(key); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get after Delete = %v, want ErrNotFound", err)
	}
}
