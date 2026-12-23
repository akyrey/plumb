package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeleteQueryRemovesOnlyItsFile(t *testing.T) {
	for _, fileName := range []string{"errors.yaml", "errors.yml"} {
		t.Run(fileName, func(t *testing.T) {
			cfg := editableQueryConfig(t, fileName)
			path, err := DeleteQuery(cfg, "errors")
			if err != nil {
				t.Fatalf("DeleteQuery: %v", err)
			}
			if filepath.Base(path) != fileName {
				t.Errorf("path = %s", path)
			}
			reloaded, err := Load(cfg.Dir)
			if err != nil {
				t.Fatal(err)
			}
			if len(reloaded.Queries) != 1 || reloaded.Queries[0].ID != "logs" {
				t.Errorf("left %+v", reloaded.Queries)
			}
			if len(cfg.Queries) != 2 {
				t.Error("the loaded config was changed")
			}
		})
	}
}

func TestDeleteQueryRefusals(t *testing.T) {
	cfg := editableQueryConfig(t, "errors.yaml")
	queries := filepath.Join(cfg.Dir, QueriesDir)

	if _, err := DeleteQuery(cfg, "../plumb"); !errors.Is(err, ErrQueryNotFound) {
		t.Errorf("unknown id: %v", err)
	}
	_, err := DeleteQuery(cfg, "logs")
	if !errors.Is(err, ErrQueryInUse) || !strings.Contains(err.Error(), "followUps[0]") || strings.Contains(err.Error(), "unknown") {
		t.Errorf("used by a follow-up: %v", err)
	}
	if _, err := os.Stat(filepath.Join(queries, "logs.yaml")); err != nil {
		t.Errorf("a refused delete removed the file: %v", err)
	}

	path := filepath.Join(queries, "errors.yaml")
	if err := os.WriteFile(path, []byte("name: Pulled\nquery: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := DeleteQuery(cfg, "errors"); !errors.Is(err, ErrQueryStale) {
		t.Errorf("changed on disk: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("a refused delete removed the file: %v", err)
	}
}
