package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDesktopPrefsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", desktopPrefsFile)

	empty, err := loadDesktopPrefs(path)
	if err != nil || empty.ConfigDir != "" {
		t.Fatalf("missing file: %+v, %v", empty, err)
	}
	if err := saveDesktopPrefs(path, desktopPrefs{ConfigDir: "/teams/config"}); err != nil {
		t.Fatal(err)
	}
	got, err := loadDesktopPrefs(path)
	if err != nil || got.ConfigDir != "/teams/config" {
		t.Errorf("loaded %+v, %v", got, err)
	}
}

func TestDesktopPrefsCorruptFileIsAnError(t *testing.T) {
	path := filepath.Join(t.TempDir(), desktopPrefsFile)
	if err := os.WriteFile(path, []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadDesktopPrefs(path); err == nil {
		t.Error("want an error for a corrupt file")
	}
}
