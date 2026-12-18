package config

import (
	"strings"
	"testing"
)

// profileFields adds the tenant and integrator Canonical Fields, read from
// Usage and Application, to boardMain.
const profileFields = `  tenant:
    type: int
    paths:
      usage: TenantId
      application: extra.tenantId
  integrator:
    paths:
      usage: ClientId
`

func TestProfilesDefaultToTheBoard(t *testing.T) {
	cfg, err := Load(writeConfig(t, boardMain+profileFields+goodBoard, boardQueries))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	p := cfg.EffectiveProfiles()
	if p == nil {
		t.Fatal("profiles hidden, want them on by default with a board")
	}
	if p.Source != "usage" || strings.Join(p.Fields, ",") != "tenant,integrator" || p.Failing != "logs" {
		t.Errorf("profiles = %+v", p)
	}
}

func TestProfilesHiddenWithoutSourceOrFields(t *testing.T) {
	tests := []struct {
		name string
		main string
	}{
		{"no board and no profiles section", boardMain + profileFields},
		{"no tenant or integrator fields", boardMain + goodBoard},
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

func TestProfilesDefaultSkipsFieldsMissingFromTheSource(t *testing.T) {
	main := strings.Replace(boardMain+profileFields, "      usage: ClientId\n", "      application: extra.clientId\n", 1)
	cfg, err := Load(writeConfig(t, main+goodBoard, boardQueries))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if p := cfg.EffectiveProfiles(); p == nil || strings.Join(p.Fields, ",") != "tenant" {
		t.Errorf("profiles = %+v, want only tenant", p)
	}
}

func TestProfilesSectionOverridesTheDefaults(t *testing.T) {
	main := boardMain + profileFields + "profiles:\n  source: usage\n  fields: [integrator]\n  failing: logs\n"
	cfg, err := Load(writeConfig(t, main, boardQueries))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	p := cfg.EffectiveProfiles()
	if p == nil || p.Source != "usage" || strings.Join(p.Fields, ",") != "integrator" || p.Failing != "logs" {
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
		{"no source and no board", "profiles:\n  fields: [tenant]\n", "profiles.source: required"},
		{"unknown source", "profiles:\n  source: nope\n", `profiles.source: unknown Log Source "nope"`},
		{"status not in source", "profiles:\n  source: application\n  fields: [tenant]\n", `profiles: Canonical Field "status" has no path in Log Source "application"`},
		{"unknown field", "profiles:\n  source: usage\n  fields: [customer]\n", `profiles.fields: unknown Canonical Field "customer"`},
		{"composite field", "profiles:\n  source: usage\n  fields: [endpoint]\n", `profiles.fields: "endpoint" is composite`},
		{"unknown failing query", "profiles:\n  source: usage\n  failing: nope\n", `profiles.failing: unknown Saved Query "nope"`},
		{"duplicate field", "profiles:\n  source: usage\n  fields: [tenant, tenant]\n", `profiles.fields: "tenant" listed twice`},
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
	main := strings.Replace(boardMain+profileFields, "      usage: ClientId\n", "      application: extra.clientId\n", 1)
	_, err := Load(writeConfig(t, main+"profiles:\n  source: usage\n  fields: [integrator]\n", boardQueries))
	want := `profiles.fields: Canonical Field "integrator" has no path in Log Source "usage"`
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
	if p == nil || strings.Join(p.Fields, ",") != "tenant,integrator" || p.Source != "usage" {
		t.Errorf("profiles = %+v", p)
	}
}

func TestExceptionSources(t *testing.T) {
	cfg, err := Load("../../examples/team-config")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(cfg.ExceptionSources(TenantField), ","); got != "application" {
		t.Errorf("tenant = %q, want application", got)
	}
	if got := cfg.ExceptionSources("route"); len(got) != 0 {
		t.Errorf("route = %v, want none", got)
	}
}
