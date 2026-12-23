package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const editableQuery = `# Owned by the platform team
name: Errors
tags: [errors] # shown in the sidebar
sources: [gateway]
params:
  - name: min_status
    type: int # plain number
    default: "500"
query: |
  filter status >= {{min_status}}
  | stats count(*) as errors by route
followUps:
  # collect the Requests first
  - on: route
    label: Logs
    query: logs
    requestSet: true
`

const editableQueryMain = `region: eu-west-1
logGroupPattern: "/{env}/services/{app}"
logSources:
  - name: gateway
    match: { equals: { type: api_gateway } }
canonicalFields:
  request_id: { paths: { gateway: requestId } }
`

func editableQueryConfig(t *testing.T, fileName string) *Config {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		MainFile:                               editableQueryMain,
		filepath.Join(QueriesDir, fileName):    editableQuery,
		filepath.Join(QueriesDir, "logs.yaml"): "name: Logs\nquery: fields @message\n",
	}
	if err := os.MkdirAll(filepath.Join(dir, QueriesDir), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func editOfErrors() SavedQuery {
	return SavedQuery{
		Name:        "Client errors",
		Description: "4xx: by route",
		Tags:        []string{"errors", "clients"},
		Params:      []Param{{Name: "min_status", Type: TypeInt, Default: "500"}, {Name: "who"}},
		Query:       "filter status >= {{min_status}} and user = {{who}}\n| stats count(*) as n by route\n",
	}
}

func TestEditQueryChangesTheEditedKeysAndKeepsTheRest(t *testing.T) {
	for _, fileName := range []string{"errors.yaml", "errors.yml"} {
		t.Run(fileName, func(t *testing.T) {
			cfg := editableQueryConfig(t, fileName)
			path, err := EditQuery(cfg, "errors", editOfErrors())
			if err != nil {
				t.Fatalf("EditQuery: %v", err)
			}
			if filepath.Base(path) != fileName {
				t.Errorf("path = %s", path)
			}
			data, _ := os.ReadFile(path)
			for _, want := range []string{
				"# Owned by the platform team", "# shown in the sidebar", "type: int # plain number",
				"# collect the Requests first", "requestSet: true", "query: |\n",
			} {
				if !strings.Contains(string(data), want) {
					t.Errorf("lost %q in\n%s", want, data)
				}
			}
			reloaded, err := Load(cfg.Dir)
			if err != nil {
				t.Fatalf("result does not load: %v\n%s", err, data)
			}
			got, _ := findQuery(reloaded, "errors")
			want := editOfErrors()
			if got.Name != want.Name || got.Description != want.Description || got.Query != want.Query ||
				strings.Join(got.Tags, ",") != "errors,clients" || len(got.Sources) != 0 || len(got.Params) != 2 || len(got.FollowUps) != 1 {
				t.Errorf("got %+v", got)
			}
		})
	}
}

func TestEditQueryRefusals(t *testing.T) {
	cfg := editableQueryConfig(t, "errors.yaml")
	path := filepath.Join(cfg.Dir, QueriesDir, "errors.yaml")

	if _, err := EditQuery(cfg, "nope", editOfErrors()); !errors.Is(err, ErrQueryNotFound) {
		t.Errorf("unknown id: %v", err)
	}
	invalid := editOfErrors()
	invalid.Sources = []string{"missing"}
	if _, err := EditQuery(cfg, "errors", invalid); err == nil {
		t.Error("an unknown Log Source was accepted")
	}
	if data, _ := os.ReadFile(path); string(data) != editableQuery {
		t.Errorf("a refused edit changed the file:\n%s", data)
	}

	changed := strings.Replace(editableQuery, "name: Errors", "name: Pulled", 1)
	if err := os.WriteFile(path, []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := EditQuery(cfg, "errors", editOfErrors()); !errors.Is(err, ErrQueryStale) {
		t.Errorf("changed on disk: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := EditQuery(cfg, "errors", editOfErrors()); !errors.Is(err, ErrQueryStale) {
		t.Errorf("removed on disk: %v", err)
	}
}
