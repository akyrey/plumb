package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/akyrey/plumb/internal/config"
)

func TestRunCommands(t *testing.T) {
	tests := []struct {
		args    []string
		wantOut string
		wantErr string
	}{
		{[]string{"version"}, "plumb dev", ""},
		{[]string{"help"}, "Usage:", ""},
		{[]string{"validate", "--config", "../../examples/team-config"}, "OK:", ""},
		{[]string{"validate", "--config", t.TempDir()}, "", "team config not found"},
		{[]string{}, "", "missing command"},
		{[]string{"bogus"}, "", "unknown command"},
		{[]string{"login", "--config", t.TempDir()}, "", "team config not found"},
		{[]string{"logout", "--config", t.TempDir()}, "", "team config not found"},
	}
	for _, tt := range tests {
		var out, errOut bytes.Buffer
		err := run(tt.args, &out, &errOut)
		if tt.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("%v: want error %q, got %v", tt.args, tt.wantErr, err)
			}
			continue
		}
		if err != nil || !strings.Contains(out.String(), tt.wantOut) {
			t.Errorf("%v: out=%q err=%v", tt.args, out.String(), err)
		}
	}
}

func TestConfigDir(t *testing.T) {
	t.Setenv(configEnvVar, "/env/dir")
	if configDir("/flag") != "/flag" || configDir("") != "/env/dir" {
		t.Error("precedence wrong")
	}
	t.Setenv(configEnvVar, "")
	if configDir("") != "." {
		t.Error("default should be .")
	}
}

func TestParseServe(t *testing.T) {
	f, err := parseServe([]string{"--port", "9000", "--no-open", "--region", "eu-south-1"})
	if err != nil || f.port != 9000 || !f.noOpen || f.region != "eu-south-1" {
		t.Errorf("got %+v, %v", f, err)
	}
}

func TestDemoBackend(t *testing.T) {
	deps, err := backend(serveFlags{demo: true}, nil)
	if err != nil || deps.Logs == nil || deps.Tail == nil || deps.Region != "demo" {
		t.Fatalf("demo backend = %+v, %v", deps, err)
	}
}

func TestSSOBackend(t *testing.T) {
	cfg := &config.Config{SSO: config.SSO{StartURL: "https://my-org.awsapps.com/start", Region: "eu-west-1", AccountID: "123456789012", RoleName: "ReadOnly"}}
	deps, err := backend(serveFlags{}, cfg)
	if err != nil || deps.Auth == nil || deps.Region != "eu-west-1" {
		t.Fatalf("backend = %+v, %v", deps, err)
	}
	cfg.Region = "eu-south-1"
	if deps, _ := backend(serveFlags{}, cfg); deps.Region != "eu-south-1" {
		t.Errorf("plumb.yaml region should win over sso.region, got %s", deps.Region)
	}
}

func TestBackendRequiresSSO(t *testing.T) {
	if _, err := backend(serveFlags{}, &config.Config{Region: "eu-west-1"}); !errors.Is(err, errNoSSO) {
		t.Fatalf("backend = %v, want errNoSSO", err)
	}
}
