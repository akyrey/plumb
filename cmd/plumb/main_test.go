package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/akyrey/plumb/internal/awsx"
	"github.com/akyrey/plumb/internal/config"
	"github.com/akyrey/plumb/internal/personal"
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

func testStore(t *testing.T) *personal.Store {
	t.Helper()
	store, err := personal.Open(context.Background(), filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

func TestDemoBackend(t *testing.T) {
	deps, err := backend(context.Background(), serveFlags{demo: true}, nil, testStore(t))
	if err != nil || deps.Logs == nil || deps.Tail == nil || deps.Region != "demo" || deps.Connection != nil {
		t.Fatalf("demo backend = %+v, %v", deps, err)
	}
}

var testSSO = config.SSO{StartURL: "https://my-org.awsapps.com/start", Region: "eu-west-1", AccountID: "123456789012", RoleName: "ReadOnly"}

func TestSSOBackend(t *testing.T) {
	ctx := context.Background()
	store := testStore(t)
	cfg := &config.Config{SSO: testSSO}
	deps, err := backend(ctx, serveFlags{}, cfg, store)
	if err != nil || deps.Auth == nil || deps.Connection.Region() != "eu-west-1" {
		t.Fatalf("backend = %+v, %v", deps, err)
	}
	cfg.Region = "eu-south-1"
	if deps, _ := backend(ctx, serveFlags{}, cfg, store); deps.Connection.Region() != "eu-south-1" {
		t.Errorf("plumb.yaml region should win over sso.region, got %s", deps.Connection.Region())
	}
	if deps, _ := backend(ctx, serveFlags{region: "us-east-1"}, cfg, store); deps.Connection.Region() != "us-east-1" {
		t.Errorf("--region should win over plumb.yaml, got %s", deps.Connection.Region())
	}
}

func TestBackendUsesActiveSession(t *testing.T) {
	ctx := context.Background()
	store := testStore(t)
	personalSSO := testSSO
	personalSSO.RoleName = "Admin"
	sessions, err := awsx.Sessions{}.Put(awsx.NamedSession{ID: "p", Alias: "Admin", Settings: awsx.Settings{SSO: personalSSO, Region: "us-west-2"}})
	if err != nil {
		t.Fatal(err)
	}
	sessions, _ = sessions.Activate("p", awsx.Settings{})
	if err := awsx.SaveSessions(ctx, store, sessions); err != nil {
		t.Fatal(err)
	}
	deps, err := backend(ctx, serveFlags{}, &config.Config{SSO: testSSO}, store)
	if err != nil {
		t.Fatal(err)
	}
	if got := deps.Connection.Settings(); got.SSO.RoleName != "Admin" || deps.Connection.Region() != "us-west-2" {
		t.Errorf("settings = %+v, region %s", got, deps.Connection.Region())
	}
}

func TestBackendStartsWithoutSSO(t *testing.T) {
	deps, err := backend(context.Background(), serveFlags{}, &config.Config{Region: "eu-west-1"}, testStore(t))
	if err != nil || deps.Connection == nil || deps.Connection.Region() != "" {
		t.Fatalf("backend = %+v, %v", deps, err)
	}
}

func TestLoginWithoutSettings(t *testing.T) {
	dir := t.TempDir()
	cfg, err := os.ReadFile("../../examples/team-config/plumb.yaml")
	if err != nil {
		t.Fatal(err)
	}
	withoutSSO := regexp.MustCompile(`(?m)^sso:\n(?:[ \t]+.*\n)*`).ReplaceAll(cfg, nil)
	if err := os.WriteFile(filepath.Join(dir, config.MainFile), withoutSSO, 0o644); err != nil {
		t.Fatal(err)
	}
	// The board refers to a Saved Query, so bring the queries too.
	if err := os.CopyFS(filepath.Join(dir, config.QueriesDir), os.DirFS("../../examples/team-config/queries")); err != nil {
		t.Fatal(err)
	}
	err = run([]string{"login", "--config", dir, "--db", filepath.Join(t.TempDir(), "p.db"), "--no-open"}, io.Discard, io.Discard)
	if !errors.Is(err, errNoSSO) {
		t.Fatalf("login = %v, want errNoSSO", err)
	}
}
