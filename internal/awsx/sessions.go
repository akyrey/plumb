package awsx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Named sessions: like Leapp, the user keeps several AWS connections (each
// a start URL, account, role and region under an alias) and picks the one
// plumb uses. They are personal, kept in the local store under SessionsKey.
// The sso section of plumb.yaml shows up as one more, read-only session.

// SessionsKey is the personal store key of the named sessions.
const SessionsKey = "aws.sessions"

// TeamSessionID identifies the session given by plumb.yaml.
const TeamSessionID = "team"

// TeamSessionAlias is the alias shown for the team session.
const TeamSessionAlias = "Team (plumb.yaml)"

// MaxAliasLength bounds a session alias, in characters.
const MaxAliasLength = 64

const sessionIDBytes = 6

var (
	// ErrSessionNotFound is returned for an unknown session id.
	ErrSessionNotFound = errors.New("no such AWS session")
	// ErrInvalidSession marks a session that cannot be saved as given.
	ErrInvalidSession = errors.New("invalid AWS session")
)

// NamedSession is one saved AWS connection.
type NamedSession struct {
	ID       string   `json:"id"`
	Alias    string   `json:"alias"`
	Settings Settings `json:"settings"`
}

// Sessions are the saved sessions and which one is in use. Its methods
// return a changed copy and never modify the receiver.
type Sessions struct {
	// Active is the id of the session in use; empty or TeamSessionID means
	// the team session (or none, when plumb.yaml has no sso section).
	Active string         `json:"active,omitempty"`
	Saved  []NamedSession `json:"saved"`
}

// SettingsReader reads JSON settings from the personal store.
type SettingsReader interface {
	Setting(ctx context.Context, key string, v any) (bool, error)
}

// SettingsStore reads and writes JSON settings in the personal store.
type SettingsStore interface {
	SettingsReader
	SetSetting(ctx context.Context, key string, v any) error
}

// LoadSessions reads the saved sessions; none saved yields an empty list.
func LoadSessions(ctx context.Context, store SettingsReader) (Sessions, error) {
	var l Sessions
	if _, err := store.Setting(ctx, SessionsKey, &l); err != nil {
		return Sessions{}, fmt.Errorf("read AWS sessions: %w", err)
	}
	if l.Saved == nil {
		l.Saved = []NamedSession{}
	}
	return l, nil
}

// SaveSessions writes the sessions to the personal store.
func SaveSessions(ctx context.Context, store SettingsStore, l Sessions) error {
	if err := store.SetSetting(ctx, SessionsKey, l); err != nil {
		return fmt.Errorf("save AWS sessions: %w", err)
	}
	return nil
}

// NewSessionID returns a random id for a new session.
func NewSessionID() (string, error) {
	b := make([]byte, sessionIDBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate session id: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// Find returns the saved session with the given id.
func (l Sessions) Find(id string) (NamedSession, bool) {
	for _, s := range l.Saved {
		if s.ID == id {
			return s, true
		}
	}
	return NamedSession{}, false
}

// Put adds a session, or replaces the saved one with the same id. The alias
// must be unique (ignoring case) and the settings valid.
func (l Sessions) Put(s NamedSession) (Sessions, error) {
	s.Alias = strings.TrimSpace(s.Alias)
	if err := l.checkSession(s); err != nil {
		return Sessions{}, err
	}
	saved := make([]NamedSession, 0, len(l.Saved)+1)
	replaced := false
	for _, cur := range l.Saved {
		if cur.ID == s.ID {
			saved = append(saved, s)
			replaced = true
			continue
		}
		saved = append(saved, cur)
	}
	if !replaced {
		saved = append(saved, s)
	}
	return Sessions{Active: l.Active, Saved: saved}, nil
}

func (l Sessions) checkSession(s NamedSession) error {
	switch {
	case s.ID == "" || s.ID == TeamSessionID:
		return fmt.Errorf("%w: id %q is reserved", ErrInvalidSession, s.ID)
	case s.Alias == "":
		return fmt.Errorf("%w: the alias is required", ErrInvalidSession)
	case utf8.RuneCountInString(s.Alias) > MaxAliasLength:
		return fmt.Errorf("%w: the alias is longer than %d characters", ErrInvalidSession, MaxAliasLength)
	case strings.EqualFold(s.Alias, TeamSessionAlias):
		return fmt.Errorf("%w: the alias %q is reserved for plumb.yaml", ErrInvalidSession, s.Alias)
	}
	for _, cur := range l.Saved {
		if cur.ID != s.ID && strings.EqualFold(cur.Alias, s.Alias) {
			return fmt.Errorf("%w: a session named %q already exists", ErrInvalidSession, cur.Alias)
		}
	}
	if err := s.Settings.Validate(); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidSession, err)
	}
	return nil
}

// Remove deletes a saved session. Removing the active one goes back to the
// team session.
func (l Sessions) Remove(id string) (Sessions, error) {
	if _, ok := l.Find(id); !ok {
		return Sessions{}, ErrSessionNotFound
	}
	saved := make([]NamedSession, 0, len(l.Saved))
	for _, cur := range l.Saved {
		if cur.ID != id {
			saved = append(saved, cur)
		}
	}
	active := l.Active
	if active == id {
		active = ""
	}
	return Sessions{Active: active, Saved: saved}, nil
}

// Activate makes the session with the given id the one in use. The team
// session can be activated only when team is set.
func (l Sessions) Activate(id string, team Settings) (Sessions, error) {
	if id == TeamSessionID {
		if team.SSO.IsEmpty() {
			return Sessions{}, fmt.Errorf("%w: plumb.yaml has no sso section", ErrSessionNotFound)
		}
		return Sessions{Active: "", Saved: l.Saved}, nil
	}
	if _, ok := l.Find(id); !ok {
		return Sessions{}, ErrSessionNotFound
	}
	return Sessions{Active: id, Saved: l.Saved}, nil
}

// ActiveSession returns the session in use: the active saved one, else the
// team session, else ok is false. An active id that no longer exists falls
// back to the team session.
func (l Sessions) ActiveSession(team Settings) (NamedSession, bool) {
	if s, found := l.Find(l.Active); found && l.Active != "" {
		return s, true
	}
	if team.SSO.IsEmpty() {
		return NamedSession{}, false
	}
	return NamedSession{ID: TeamSessionID, Alias: TeamSessionAlias, Settings: team}, true
}
