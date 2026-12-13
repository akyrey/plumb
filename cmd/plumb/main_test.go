package main

import (
	"bytes"
	"strings"
	"testing"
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
	f, err := parseServe([]string{"--port", "9000", "--no-open", "--profile", "dev"})
	if err != nil || f.port != 9000 || !f.noOpen || f.profile != "dev" {
		t.Errorf("got %+v, %v", f, err)
	}
}

func TestDemoBackend(t *testing.T) {
	deps, err := backend(t.Context(), serveFlags{demo: true}, nil)
	if err != nil || deps.Logs == nil || deps.Tail == nil || deps.Region != "demo" {
		t.Fatalf("demo backend = %+v, %v", deps, err)
	}
}
