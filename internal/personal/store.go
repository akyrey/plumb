// Package personal stores per-user state in a local SQLite file: query
// history, named Trails and favourite Saved Queries (see docs/adr/0001).
package personal

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // SQLite driver (pure Go, no cgo)
)

// HistoryLimit is how many history entries are kept.
const HistoryLimit = 500

// ErrNotFound is returned when a record does not exist.
var ErrNotFound = errors.New("not found")

var migrations = []string{
	`CREATE TABLE history (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		created_at TEXT NOT NULL,
		environment TEXT NOT NULL,
		title TEXT NOT NULL,
		query TEXT NOT NULL,
		trail TEXT NOT NULL
	);
	CREATE TABLE trails (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		created_at TEXT NOT NULL,
		name TEXT NOT NULL,
		trail TEXT NOT NULL
	);
	CREATE TABLE favourites (
		query_id TEXT PRIMARY KEY,
		created_at TEXT NOT NULL
	);`,
	`CREATE TABLE settings (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL,
		updated_at TEXT NOT NULL
	);`,
}

// Store is the personal SQLite store.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// DefaultPath returns $XDG_CONFIG_HOME/plumb/plumb.db, defaulting to
// ~/.config/plumb/plumb.db on every OS for predictability.
func DefaultPath() (string, error) {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("locate home dir: %w", err)
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "plumb", "plumb.db"), nil
}

// Open opens (creating if needed) the store at path and migrates it.
func Open(ctx context.Context, path string) (*Store, error) {
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, fmt.Errorf("create %s: %w", filepath.Dir(path), err)
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, now: time.Now}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate(ctx context.Context) error {
	var version int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	for i := version; i < len(migrations); i++ {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration %d: %w", i+1, err)
		}
		if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			tx.Rollback()
			return fmt.Errorf("set schema version %d: %w", i+1, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %d: %w", i+1, err)
		}
	}
	return nil
}

// HistoryEntry is one executed query.
type HistoryEntry struct {
	ID          int64     `json:"id"`
	CreatedAt   time.Time `json:"createdAt"`
	Environment string    `json:"environment"`
	Title       string    `json:"title"`
	Query       string    `json:"query"`
	Trail       string    `json:"trail"`
}

// AddHistory records an executed query and trims old entries.
func (s *Store) AddHistory(ctx context.Context, e HistoryEntry) (HistoryEntry, error) {
	e.CreatedAt = s.now().UTC()
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO history (created_at, environment, title, query, trail) VALUES (?, ?, ?, ?, ?)`,
		e.CreatedAt.Format(time.RFC3339Nano), e.Environment, e.Title, e.Query, e.Trail)
	if err != nil {
		return HistoryEntry{}, fmt.Errorf("insert history: %w", err)
	}
	e.ID, _ = res.LastInsertId()
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM history WHERE id NOT IN (SELECT id FROM history ORDER BY id DESC LIMIT ?)`, HistoryLimit); err != nil {
		return HistoryEntry{}, fmt.Errorf("trim history: %w", err)
	}
	return e, nil
}

// History returns the most recent entries, newest first.
func (s *Store) History(ctx context.Context, limit int) ([]HistoryEntry, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, created_at, environment, title, query, trail FROM history ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("query history: %w", err)
	}
	defer rows.Close()
	out := []HistoryEntry{}
	for rows.Next() {
		var e HistoryEntry
		var ts string
		if err := rows.Scan(&e.ID, &ts, &e.Environment, &e.Title, &e.Query, &e.Trail); err != nil {
			return nil, fmt.Errorf("scan history: %w", err)
		}
		e.CreatedAt, _ = time.Parse(time.RFC3339Nano, ts)
		out = append(out, e)
	}
	return out, rows.Err()
}

// SavedTrail is a named Trail kept for later.
type SavedTrail struct {
	ID        int64     `json:"id"`
	CreatedAt time.Time `json:"createdAt"`
	Name      string    `json:"name"`
	Trail     string    `json:"trail"`
}

// SaveTrail stores a named Trail.
func (s *Store) SaveTrail(ctx context.Context, name, trail string) (SavedTrail, error) {
	name = strings.TrimSpace(name)
	if name == "" || trail == "" {
		return SavedTrail{}, errors.New("a saved Trail needs a name and a trail")
	}
	t := SavedTrail{CreatedAt: s.now().UTC(), Name: name, Trail: trail}
	res, err := s.db.ExecContext(ctx, `INSERT INTO trails (created_at, name, trail) VALUES (?, ?, ?)`,
		t.CreatedAt.Format(time.RFC3339Nano), t.Name, t.Trail)
	if err != nil {
		return SavedTrail{}, fmt.Errorf("insert trail: %w", err)
	}
	t.ID, _ = res.LastInsertId()
	return t, nil
}

// Trails lists saved Trails, newest first.
func (s *Store) Trails(ctx context.Context) ([]SavedTrail, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, created_at, name, trail FROM trails ORDER BY id DESC`)
	if err != nil {
		return nil, fmt.Errorf("query trails: %w", err)
	}
	defer rows.Close()
	out := []SavedTrail{}
	for rows.Next() {
		var t SavedTrail
		var ts string
		if err := rows.Scan(&t.ID, &ts, &t.Name, &t.Trail); err != nil {
			return nil, fmt.Errorf("scan trail: %w", err)
		}
		t.CreatedAt, _ = time.Parse(time.RFC3339Nano, ts)
		out = append(out, t)
	}
	return out, rows.Err()
}

// DeleteTrail removes a saved Trail.
func (s *Store) DeleteTrail(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM trails WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete trail: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetFavourite marks or unmarks a Saved Query as favourite.
func (s *Store) SetFavourite(ctx context.Context, queryID string, on bool) error {
	if queryID == "" {
		return errors.New("query id is required")
	}
	var err error
	if on {
		_, err = s.db.ExecContext(ctx, `INSERT OR IGNORE INTO favourites (query_id, created_at) VALUES (?, ?)`,
			queryID, s.now().UTC().Format(time.RFC3339Nano))
	} else {
		_, err = s.db.ExecContext(ctx, `DELETE FROM favourites WHERE query_id = ?`, queryID)
	}
	if err != nil {
		return fmt.Errorf("update favourite: %w", err)
	}
	return nil
}

// Favourites returns favourite Saved Query IDs.
func (s *Store) Favourites(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT query_id FROM favourites ORDER BY query_id`)
	if err != nil {
		return nil, fmt.Errorf("query favourites: %w", err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan favourite: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// Setting decodes the JSON setting stored under key into v. It reports
// whether the setting exists.
func (s *Store) Setting(ctx context.Context, key string, v any) (bool, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read setting %s: %w", key, err)
	}
	if err := json.Unmarshal([]byte(raw), v); err != nil {
		return false, fmt.Errorf("setting %s is corrupt: %w", key, err)
	}
	return true, nil
}

// SetSetting stores v as JSON under key, replacing any previous value.
func (s *Store) SetSetting(ctx context.Context, key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode setting %s: %w", key, err)
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO settings (key, value, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, string(raw), s.now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("write setting %s: %w", key, err)
	}
	return nil
}

// DeleteSetting removes the setting stored under key, if any.
func (s *Store) DeleteSetting(ctx context.Context, key string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, key); err != nil {
		return fmt.Errorf("delete setting %s: %w", key, err)
	}
	return nil
}
