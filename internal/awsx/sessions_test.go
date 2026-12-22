package awsx

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/akyrey/plumb/internal/config"
)

func named(id, alias, role string) NamedSession {
	sso := testSSO
	sso.RoleName = role
	return NamedSession{ID: id, Alias: alias, Settings: Settings{SSO: sso}}
}

func TestSessionsPut(t *testing.T) {
	var l Sessions
	l, err := l.Put(named("a", "  Staging read ", "ReadOnly"))
	if err != nil {
		t.Fatal(err)
	}
	if l.Saved[0].Alias != "Staging read" {
		t.Errorf("alias not trimmed: %q", l.Saved[0].Alias)
	}
	l2, err := l.Put(named("b", "Admin", "Admin"))
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Saved) != 1 || len(l2.Saved) != 2 {
		t.Fatalf("Put must not modify the receiver: %d, %d", len(l.Saved), len(l2.Saved))
	}
	l3, err := l2.Put(named("a", "Staging", "Other"))
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := l3.Find("a"); s.Alias != "Staging" || s.Settings.SSO.RoleName != "Other" || len(l3.Saved) != 2 {
		t.Errorf("replace: %+v (%d saved)", s, len(l3.Saved))
	}
}

func TestSessionsPutRejects(t *testing.T) {
	l, _ := Sessions{}.Put(named("a", "Staging", "ReadOnly"))
	bad := named("b", "x", "R")
	bad.Settings.SSO.AccountID = "1"
	tests := []struct {
		name string
		s    NamedSession
		want string
	}{
		{"no id", named("", "x", "R"), "reserved"},
		{"team id", named(TeamSessionID, "x", "R"), "reserved"},
		{"no alias", named("b", "  ", "R"), "alias is required"},
		{"long alias", named("b", strings.Repeat("x", MaxAliasLength+1), "R"), "longer"},
		{"team alias", named("b", "team (PLUMB.yaml)", "R"), "reserved for plumb.yaml"},
		{"duplicate alias", named("b", "STAGING", "R"), "already exists"},
		{"bad settings", bad, "accountId"},
	}
	for _, tt := range tests {
		_, err := l.Put(tt.s)
		if !errors.Is(err, ErrInvalidSession) || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: want %q, got %v", tt.name, tt.want, err)
		}
	}
}

func TestSessionsActivateAndRemove(t *testing.T) {
	team := Settings{SSO: testSSO}
	l, _ := Sessions{}.Put(named("a", "A", "RA"))
	l, _ = l.Put(named("b", "B", "RB"))

	if s, ok := l.ActiveSession(team); !ok || s.ID != TeamSessionID || s.Alias != TeamSessionAlias {
		t.Errorf("default should be the team session, got %+v", s)
	}
	if _, ok := l.ActiveSession(Settings{}); ok {
		t.Error("no team and nothing active: want none")
	}

	l, err := l.Activate("b", team)
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := l.ActiveSession(team); s.ID != "b" {
		t.Errorf("active = %+v", s)
	}
	if _, err := l.Activate("zzz", team); !errors.Is(err, ErrSessionNotFound) {
		t.Errorf("unknown id: %v", err)
	}
	if _, err := l.Activate(TeamSessionID, Settings{}); !errors.Is(err, ErrSessionNotFound) {
		t.Errorf("team without sso: %v", err)
	}

	removed, err := l.Remove("b")
	if err != nil {
		t.Fatal(err)
	}
	if removed.Active != "" || len(removed.Saved) != 1 || len(l.Saved) != 2 {
		t.Errorf("remove active: %+v (receiver %d)", removed, len(l.Saved))
	}
	if _, err := l.Remove("zzz"); !errors.Is(err, ErrSessionNotFound) {
		t.Errorf("remove unknown: %v", err)
	}

	stale := Sessions{Active: "gone", Saved: l.Saved}
	if s, _ := stale.ActiveSession(team); s.ID != TeamSessionID {
		t.Errorf("stale active id should fall back to team, got %+v", s)
	}
}

type memSettings map[string]Sessions

func (m memSettings) Setting(_ context.Context, key string, v any) (bool, error) {
	s, ok := m[key]
	if ok {
		*(v.(*Sessions)) = s
	}
	return ok, nil
}

func (m memSettings) SetSetting(_ context.Context, key string, v any) error {
	m[key] = v.(Sessions)
	return nil
}

func TestLoadAndSaveSessions(t *testing.T) {
	ctx := context.Background()
	store := memSettings{}
	l, err := LoadSessions(ctx, store)
	if err != nil || l.Saved == nil || len(l.Saved) != 0 {
		t.Fatalf("empty load: %+v %v", l, err)
	}
	l, _ = l.Put(NamedSession{ID: "a", Alias: "A", Settings: Settings{SSO: config.SSO{StartURL: "https://a.awsapps.com/start", Region: "eu-west-1", AccountID: "123456789012", RoleName: "R"}}})
	if err := SaveSessions(ctx, store, l); err != nil {
		t.Fatal(err)
	}
	got, _ := LoadSessions(ctx, store)
	if s, ok := got.Find("a"); !ok || s.Alias != "A" {
		t.Errorf("round trip: %+v", got)
	}
}

func TestNewSessionID(t *testing.T) {
	a, err := NewSessionID()
	b, _ := NewSessionID()
	if err != nil || len(a) != 2*sessionIDBytes || a == b || a == TeamSessionID {
		t.Errorf("ids %q %q %v", a, b, err)
	}
}

func TestSessionsAcceptsSessionWithoutRole(t *testing.T) {
	s := named("a", "Pick later", "")
	s.Settings.SSO.AccountID = ""
	if _, err := (Sessions{}).Put(s); err != nil {
		t.Fatalf("Put without account and role = %v, want nil", err)
	}
}

func TestChooseRoleOnSavedSession(t *testing.T) {
	s := named("a", "A", "")
	s.Settings.SSO.AccountID = ""
	l, _ := Sessions{}.Put(s)

	next, err := l.ChooseRole("a", RoleChoice{AccountID: "210987654321", RoleName: "Admin"}, Settings{})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := next.Find("a")
	if got.Settings.SSO.AccountID != "210987654321" || got.Settings.SSO.RoleName != "Admin" {
		t.Errorf("settings = %+v", got.Settings.SSO)
	}
	if orig, _ := l.Find("a"); orig.Settings.SSO.RoleName != "" {
		t.Error("ChooseRole changed the receiver")
	}
}

func TestChooseRoleOnTeamSession(t *testing.T) {
	team := Settings{SSO: config.SSO{StartURL: testSSO.StartURL, Region: testSSO.Region}}
	choice := RoleChoice{AccountID: "210987654321", RoleName: "Admin"}

	l, err := Sessions{}.ChooseRole(TeamSessionID, choice, team)
	if err != nil {
		t.Fatal(err)
	}
	active, ok := l.ActiveSession(team)
	if !ok || active.ID != TeamSessionID || active.Settings.SSO.AccountID != choice.AccountID || active.Settings.SSO.RoleName != choice.RoleName {
		t.Fatalf("ActiveSession = %+v, %v", active, ok)
	}
	// The choice survives switching sessions and back.
	l, _ = l.Put(named("b", "B", "R"))
	l, _ = l.Activate("b", team)
	l, _ = l.Activate(TeamSessionID, team)
	if active, _ := l.ActiveSession(team); active.Settings.SSO.RoleName != "Admin" {
		t.Errorf("team role lost after switching: %+v", active.Settings.SSO)
	}
}

func TestChooseRoleRejected(t *testing.T) {
	partial := Settings{SSO: config.SSO{StartURL: testSSO.StartURL, Region: testSSO.Region, AccountID: "123456789012"}}
	tests := []struct {
		name   string
		id     string
		choice RoleChoice
		team   Settings
		want   error
	}{
		{"missing role", TeamSessionID, RoleChoice{AccountID: "123456789012"}, partial, ErrInvalidSession},
		{"team sets both", TeamSessionID, RoleChoice{AccountID: "123456789012", RoleName: "X"}, Settings{SSO: testSSO}, ErrInvalidSession},
		{"other account than plumb.yaml", TeamSessionID, RoleChoice{AccountID: "210987654321", RoleName: "X"}, partial, ErrInvalidSession},
		{"malformed account", TeamSessionID, RoleChoice{AccountID: "12", RoleName: "X"}, Settings{SSO: config.SSO{StartURL: testSSO.StartURL, Region: testSSO.Region}}, ErrInvalidSession},
		{"no team session", TeamSessionID, RoleChoice{AccountID: "123456789012", RoleName: "X"}, Settings{}, ErrSessionNotFound},
		{"unknown saved session", "nope", RoleChoice{AccountID: "123456789012", RoleName: "X"}, Settings{}, ErrSessionNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := (Sessions{}).ChooseRole(tt.id, tt.choice, tt.team); !errors.Is(err, tt.want) {
				t.Fatalf("ChooseRole = %v, want %v", err, tt.want)
			}
		})
	}
}
