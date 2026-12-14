package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/akyrey/plumb/internal/personal"
)

// desktopPrefsFile sits next to the personal store. It holds what the
// desktop app must know before the store (and the team config) can be opened.
const desktopPrefsFile = "desktop.json"

type desktopPrefs struct {
	ConfigDir string        `json:"configDir,omitempty"`
	Window    *windowBounds `json:"window,omitempty"`
}

func desktopPrefsPath() (string, error) {
	db, err := personal.DefaultPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(db), desktopPrefsFile), nil
}

// loadDesktopPrefs returns zero prefs when the file does not exist yet.
func loadDesktopPrefs(path string) (desktopPrefs, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return desktopPrefs{}, nil
	}
	if err != nil {
		return desktopPrefs{}, fmt.Errorf("read desktop prefs: %w", err)
	}
	var p desktopPrefs
	if err := json.Unmarshal(b, &p); err != nil {
		return desktopPrefs{}, fmt.Errorf("parse desktop prefs %s: %w", path, err)
	}
	return p, nil
}

func saveDesktopPrefs(path string, p desktopPrefs) error {
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return fmt.Errorf("write desktop prefs: %w", err)
	}
	return nil
}

// desktopConfigDir picks the team config for the desktop app: --config,
// then $PLUMB_CONFIG, then the folder chosen last time. Unlike the CLI it
// never falls back to the working directory, which is / when launched from
// Finder. An empty result means the user must choose a folder.
func desktopConfigDir(flagValue string, prefs desktopPrefs) string {
	if flagValue != "" {
		return flagValue
	}
	if env := os.Getenv(configEnvVar); env != "" {
		return env
	}
	return prefs.ConfigDir
}

// updateDesktopPrefs rewrites the prefs file with change applied, keeping
// whatever else it holds. A corrupt file is replaced.
func updateDesktopPrefs(path string, change func(desktopPrefs) desktopPrefs) error {
	current, err := loadDesktopPrefs(path)
	if err != nil {
		slog.Warn("replacing unreadable desktop prefs", "err", err)
		current = desktopPrefs{}
	}
	return saveDesktopPrefs(path, change(current))
}
