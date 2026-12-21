package config

import (
	"strings"
	"testing"
)

// profileFields adds the account and api_key Canonical Fields, read from
// Gateway and Application, to boardMain.
const profileFields = `  account:
    type: int
    paths:
      gateway: accountId
      application: ctx.account_id
  api_key:
    paths:
      gateway: apiKeyId
`

func TestProfilesDefaultToTheBoard(t *testing.T) {
	main := boardMain + profileFields + goodBoard + "profiles:\n  fields: [account, api_key]\n"
	cfg, err := Load(writeConfig(t, main, boardQueries))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	p := cfg.EffectiveProfiles()
	if p == nil {
		t.Fatal("profiles hidden, want the board's source and failing query")
	}
	if p.Source != "gateway" || strings.Join(p.Fields, ",") != "account,api_key" || p.Failing != "logs" {
		t.Errorf("profiles = %+v", p)
	}
}

func TestProfilesHiddenWithoutSourceOrFields(t *testing.T) {
	tests := []struct {
		name string
		main string
	}{
		{"no board and no profiles section", boardMain + profileFields},
		{"a board but no profiles section", boardMain + profileFields + goodBoard},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := Load(writeConfig(t, tt.main, boardQueries))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if p := cfg.EffectiveProfiles(); p != nil {
				t.Errorf("profiles = %+v, want hidden", p)
			}
		})
	}
}

func TestProfilesSectionOverridesTheDefaults(t *testing.T) {
	main := boardMain + profileFields + "profiles:\n  source: gateway\n  fields: [api_key]\n  failing: logs\n"
	cfg, err := Load(writeConfig(t, main, boardQueries))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	p := cfg.EffectiveProfiles()
	if p == nil || p.Source != "gateway" || strings.Join(p.Fields, ",") != "api_key" || p.Failing != "logs" {
		t.Errorf("profiles = %+v", p)
	}
}

func TestProfilesValidation(t *testing.T) {
	main := boardMain + profileFields
	tests := []struct {
		name     string
		profiles string
		want     string
	}{
		{"no source and no board", "profiles:\n  fields: [account]\n", "profiles.source: required"},
		{"unknown source", "profiles:\n  source: nope\n", `profiles.source: unknown Log Source "nope"`},
		{"status not in source", "profiles:\n  source: application\n  fields: [account]\n", `profiles: Canonical Field "status" has no path in Log Source "application"`},
		{"unknown field", "profiles:\n  source: gateway\n  fields: [customer]\n", `profiles.fields: unknown Canonical Field "customer"`},
		{"composite field", "profiles:\n  source: gateway\n  fields: [endpoint]\n", `profiles.fields: "endpoint" is composite`},
		{"unknown failing query", "profiles:\n  source: gateway\n  failing: nope\n", `profiles.failing: unknown Saved Query "nope"`},
		{"no fields", "profiles:\n  source: gateway\n", "profiles.fields: required"},
		{"duplicate field", "profiles:\n  source: gateway\n  fields: [account, account]\n", `profiles.fields: "account" listed twice`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(writeConfig(t, main+tt.profiles, boardQueries))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("want error containing %q, got %v", tt.want, err)
			}
		})
	}
}

func TestProfilesFieldMustHaveAPathInTheSource(t *testing.T) {
	main := strings.Replace(boardMain+profileFields, "      gateway: apiKeyId\n", "      application: ctx.api_key_id\n", 1)
	_, err := Load(writeConfig(t, main+"profiles:\n  source: gateway\n  fields: [api_key]\n", boardQueries))
	want := `profiles.fields: Canonical Field "api_key" has no path in Log Source "gateway"`
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("want error containing %q, got %v", want, err)
	}
}

func TestExampleConfigHasProfiles(t *testing.T) {
	cfg, err := Load("../../examples/team-config")
	if err != nil {
		t.Fatal(err)
	}
	p := cfg.EffectiveProfiles()
	if p == nil || strings.Join(p.Fields, ",") != "account,api_key" || p.Source != "gateway" {
		t.Errorf("profiles = %+v", p)
	}
}

func TestExceptionSources(t *testing.T) {
	cfg, err := Load("../../examples/team-config")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(cfg.ExceptionSources("account"), ","); got != "application" {
		t.Errorf("account = %q, want application", got)
	}
	if got := cfg.ExceptionSources("route"); len(got) != 0 {
		t.Errorf("route = %v, want none", got)
	}
}
