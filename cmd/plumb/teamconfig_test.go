package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/akyrey/plumb/internal/config"
	"github.com/akyrey/plumb/internal/configsource"
)

func testManager(t *testing.T) *configsource.Manager {
	t.Helper()
	store := testStore(t)
	return newSourceManager(store, filepath.Join(t.TempDir(), "plumb.db"))
}

func exampleCopy(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../examples/team-config")); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestOpenTeamConfigStartsWithOwnCopyOfTheExample(t *testing.T) {
	t.Setenv(configEnvVar, "")
	mgr := testManager(t)
	tc, err := openTeamConfig(context.Background(), mgr, "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	if tc.prepared.Source.Kind != configsource.KindManaged || tc.prepared.Dir != mgr.ManagedDir() || tc.pinned || tc.startErr != "" {
		t.Errorf("team config = %+v", tc)
	}
	if len(tc.cfg.Queries) == 0 || tc.cfg.SSO.StartURL != "" {
		t.Errorf("want the example's queries without its sso placeholder: %+v", tc.cfg.SSO)
	}
}

func TestOpenTeamConfigPinnedByFlagOrEnv(t *testing.T) {
	dir := exampleCopy(t)
	t.Setenv(configEnvVar, dir)
	tc, err := openTeamConfig(context.Background(), testManager(t), "", "", true)
	if err != nil || !tc.pinned || tc.prepared.Dir != dir {
		t.Fatalf("env: %+v, %v", tc, err)
	}
	// An unusable pinned folder stops plumb: it was asked for explicitly.
	if _, err := openTeamConfig(context.Background(), testManager(t), t.TempDir(), "", true); err == nil || !strings.Contains(err.Error(), "team config not found") {
		t.Errorf("bad flag: %v", err)
	}
}

func TestOpenTeamConfigUsesTheChosenSource(t *testing.T) {
	t.Setenv(configEnvVar, "")
	ctx := context.Background()
	mgr := testManager(t)
	dir := exampleCopy(t)
	if err := mgr.Remember(ctx, configsource.Folder(dir)); err != nil {
		t.Fatal(err)
	}
	tc, err := openTeamConfig(ctx, mgr, "", "/ignored/legacy", true)
	if err != nil || tc.prepared.Dir != dir || tc.pinned {
		t.Errorf("chosen: %+v, %v", tc, err)
	}
}

func TestOpenTeamConfigFallsBackWhenTheChosenSourceFails(t *testing.T) {
	t.Setenv(configEnvVar, "")
	ctx := context.Background()
	mgr := testManager(t)
	broken := t.TempDir()
	if err := os.WriteFile(config.MainPath(broken), []byte("logGroupPattern: nope\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := mgr.Remember(ctx, configsource.Folder(broken)); err != nil {
		t.Fatal(err)
	}
	tc, err := openTeamConfig(ctx, mgr, "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	if tc.prepared.Source.Kind != configsource.KindManaged || !strings.Contains(tc.startErr, broken) || !strings.Contains(tc.startErr, "logGroupPattern") {
		t.Errorf("fallback = %+v", tc)
	}
	// The choice is kept, so fixing the folder is enough.
	if src, ok, _ := mgr.Chosen(ctx); !ok || src.Path != broken {
		t.Errorf("chosen = %+v", src)
	}
}

func TestOpenTeamConfigAdoptsTheDesktopFolder(t *testing.T) {
	t.Setenv(configEnvVar, "")
	ctx := context.Background()
	mgr := testManager(t)
	legacy := exampleCopy(t)
	tc, err := openTeamConfig(ctx, mgr, "", legacy, true)
	if err != nil || tc.prepared.Dir != legacy {
		t.Fatalf("legacy: %+v, %v", tc, err)
	}
	if src, ok, _ := mgr.Chosen(ctx); !ok || src != configsource.Folder(legacy) {
		t.Errorf("the remembered folder must become the saved source, got %+v", src)
	}
}
