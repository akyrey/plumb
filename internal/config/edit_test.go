package config

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const editableMain = `# Team configuration
region: eu-west-1 # TODO region
logGroupPattern: "/{env}/services/{app}"

environments:
  # staging comes first
  staging:
    order: 1
  production:
    order: 2
    danger: true

apps: {}
#  orders-api: { label: Orders API }

guardrails:
  defaultRange: 1h
  confirmRangeOver: 7d # keep in step with the budget
  requestSetCap: 200

logSources:
  - name: access
    match:
      prefix: { logger: "http.log.access" } # access log
`

func editableSettings() Settings {
	return Settings{
		Region:           "us-east-1",
		LogGroupPatterns: []LogGroupPattern{{Pattern: "/{env}/svc/{app}"}},
		Guardrails:       GuardrailSettings{DefaultRange: "30m", ConfirmRangeOver: "3d", RequestSetCap: 300},
		Environments: map[string]EnvironmentOverride{
			"staging":    {Label: "Staging", Order: 1},
			"production": {Label: "Prod", Order: 2, Danger: true},
			"qa":         {},
			"legacy":     {Hidden: true},
		},
		Apps: map[string]AppOverride{"orders-api": {Label: "Orders"}, "internal": {Hidden: true}},
	}
}

func TestApplySettingsChangesTheEditedKeys(t *testing.T) {
	out, err := ApplySettings([]byte(editableMain), editableSettings())
	if err != nil {
		t.Fatalf("ApplySettings: %v", err)
	}
	cfg, err := parseMain("plumb.yaml", out)
	if err != nil {
		t.Fatalf("result does not parse: %v\n%s", err, out)
	}
	if cfg.Region != "us-east-1" || cfg.LogGroupPattern != "/{env}/svc/{app}" {
		t.Errorf("region/pattern = %q / %q", cfg.Region, cfg.LogGroupPattern)
	}
	g := cfg.Guardrails
	if g.DefaultRange.Std() != 30*time.Minute || g.ConfirmRangeOver.Std() != 3*24*time.Hour || g.RequestSetCap != 300 {
		t.Errorf("guardrails = %+v", g)
	}
	if got := cfg.Environments["production"]; got != (EnvironmentOverride{Label: "Prod", Order: 2, Danger: true}) {
		t.Errorf("production = %+v", got)
	}
	if got, ok := cfg.Environments["qa"]; !ok || got != (EnvironmentOverride{}) {
		t.Errorf("an added Environment without settings should be kept, got %+v (present %v)\n%s", got, ok, out)
	}
	if !cfg.Environments["legacy"].Hidden {
		t.Errorf("legacy should be hidden:\n%s", out)
	}
	if cfg.Apps["orders-api"].Label != "Orders" || !cfg.Apps["internal"].Hidden {
		t.Errorf("apps = %+v", cfg.Apps)
	}
}

func TestApplySettingsKeepsCommentsAndOtherKeys(t *testing.T) {
	out, err := ApplySettings([]byte(editableMain), editableSettings())
	if err != nil {
		t.Fatalf("ApplySettings: %v", err)
	}
	text := string(out)
	for _, want := range []string{
		"# Team configuration",
		"# TODO region",
		"# staging comes first",
		"# keep in step with the budget",
		"# access log",
		"logger: \"http.log.access\"",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("lost %q:\n%s", want, text)
		}
	}
}

func TestApplySettingsEmptyValues(t *testing.T) {
	s := editableSettings()
	s.Region = ""
	s.Apps = nil
	out, err := ApplySettings([]byte(editableMain), s)
	if err != nil {
		t.Fatalf("ApplySettings: %v", err)
	}
	text := string(out)
	if strings.Contains(text, "region:") {
		t.Errorf("an empty region should remove the key:\n%s", text)
	}
	if !strings.Contains(text, "apps: {}") {
		t.Errorf("no app overrides should be written as {}:\n%s", text)
	}
}

func TestApplySettingsRemovesDeletedEnvironments(t *testing.T) {
	s := editableSettings()
	delete(s.Environments, "staging")
	out, err := ApplySettings([]byte(editableMain), s)
	if err != nil {
		t.Fatalf("ApplySettings: %v", err)
	}
	cfg, err := parseMain("plumb.yaml", out)
	if err != nil {
		t.Fatalf("result does not parse: %v\n%s", err, out)
	}
	if _, ok := cfg.Environments["staging"]; ok {
		t.Errorf("staging should be removed:\n%s", out)
	}
	if !strings.Contains(string(out), "qa: {}") {
		t.Errorf("an Environment without settings should be written as {}:\n%s", out)
	}
}

func TestApplySettingsAddsMissingKeys(t *testing.T) {
	out, err := ApplySettings([]byte("logGroupPattern: \"/{env}/{app}\"\n"), editableSettings())
	if err != nil {
		t.Fatalf("ApplySettings: %v", err)
	}
	cfg, err := parseMain("plumb.yaml", out)
	if err != nil {
		t.Fatalf("result does not parse: %v\n%s", err, out)
	}
	if cfg.Guardrails.RequestSetCap != 300 || cfg.Environments["staging"].Label != "Staging" {
		t.Errorf("missing keys not added:\n%s", out)
	}
}

func TestApplySettingsRejectsNonMapping(t *testing.T) {
	if _, err := ApplySettings([]byte("- a\n- b\n"), editableSettings()); err == nil {
		t.Fatal("expected an error for a list document")
	}
}

func TestSettingsOfRoundTrip(t *testing.T) {
	cfg, err := Load(exampleDir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	s := SettingsOf(cfg)
	if s.Guardrails.DefaultRange != "1h" || s.Guardrails.ConfirmRangeOver != "7d" || s.Guardrails.RequestSetCap != 200 {
		t.Errorf("guardrails = %+v", s.Guardrails)
	}
	if !s.Environments["production"].Danger {
		t.Error("production should be danger")
	}
}

func TestFormatDuration(t *testing.T) {
	cases := map[time.Duration]string{
		time.Hour:                     "1h",
		90 * time.Minute:              "1h30m",
		15 * time.Minute:              "15m",
		7 * 24 * time.Hour:            "7d",
		45 * time.Second:              "45s",
		time.Hour + 5*time.Second:     "1h0m5s",
		36 * time.Hour:                "36h",
		24*time.Hour + 30*time.Minute: "24h30m",
	}
	for d, want := range cases {
		if got := FormatDuration(d); got != want {
			t.Errorf("FormatDuration(%v) = %q, want %q", d, got, want)
		}
		if back, err := ParseDuration(want); err != nil || back != d {
			t.Errorf("ParseDuration(%q) = %v, %v; want %v", want, back, err, d)
		}
	}
}

func copyExample(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	data, err := os.ReadFile(filepath.Join(exampleDir, MainFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, MainFile), data, 0o600); err != nil {
		t.Fatal(err)
	}
	// The example's board refers to a Saved Query, so bring the queries too.
	if err := os.CopyFS(filepath.Join(dir, QueriesDir), os.DirFS(filepath.Join(exampleDir, QueriesDir))); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestSaveMainWritesValidConfig(t *testing.T) {
	dir := copyExample(t)
	data, _ := ReadMain(dir)
	next, err := ApplySettings(data, Settings{
		LogGroupPatterns: []LogGroupPattern{{Pattern: "/{env}/x/{app}"}},
		Guardrails:       GuardrailSettings{DefaultRange: "2h", ConfirmRangeOver: "7d", RequestSetCap: 100},
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := SaveMain(dir, Version(data), next)
	if err != nil {
		t.Fatalf("SaveMain: %v", err)
	}
	if p := cfg.Patterns(); len(p) != 1 || p[0].Pattern != "/{env}/x/{app}" {
		t.Errorf("patterns = %+v", p)
	}
	written, _ := ReadMain(dir)
	if string(written) != string(next) {
		t.Error("file not written")
	}
	info, _ := os.Stat(MainPath(dir))
	// Windows has no Unix permission bits to keep.
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want the original 0600", info.Mode().Perm())
	}
}

func TestSaveMainRejectsInvalidConfig(t *testing.T) {
	dir := copyExample(t)
	data, _ := ReadMain(dir)
	bad := strings.Replace(string(data), "requestSetCap: 200", "requestSetCap: 5000", 1)
	if _, err := SaveMain(dir, Version(data), []byte(bad)); err == nil {
		t.Fatal("expected a validation error")
	}
	after, _ := ReadMain(dir)
	if string(after) != string(data) {
		t.Error("an invalid config must not be written")
	}
}

func TestSaveMainRejectsUnknownKeys(t *testing.T) {
	dir := copyExample(t)
	data, _ := ReadMain(dir)
	if _, err := SaveMain(dir, Version(data), append(data, []byte("bogus: 1\n")...)); err == nil {
		t.Fatal("expected an error for an unknown key")
	}
}

func TestSaveMainRejectsStaleVersion(t *testing.T) {
	dir := copyExample(t)
	data, _ := ReadMain(dir)
	_, err := SaveMain(dir, "not-the-version", data)
	if !errors.Is(err, ErrStale) {
		t.Fatalf("err = %v, want ErrStale", err)
	}
}

func TestApplySettingsKeepsLayout(t *testing.T) {
	cfg, err := parseMain("plumb.yaml", []byte(editableMain))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Guardrails.DefaultRange = Duration(time.Hour)
	cfg.Guardrails.ConfirmRangeOver = Duration(7 * 24 * time.Hour)
	cfg.Guardrails.RequestSetCap = 200
	// Unchanged values: only the formatting yaml.v3 normalises may differ.
	out, err := ApplySettings([]byte(editableMain), SettingsOf(cfg))
	if err != nil {
		t.Fatalf("ApplySettings: %v", err)
	}
	want := strings.Replace(editableMain, `{ logger: "http.log.access" }`, `{logger: "http.log.access"}`, 1)
	if string(out) != want {
		t.Errorf("layout changed:\n--- got\n%s\n--- want\n%s", out, want)
	}
}

const sourcesMain = `logGroupPattern: "/{env}/services/{app}"

logSources:
  # web server first
  - name: access
    label: Access
    match:
      prefix: { logger: "http.log.access" } # access log
    defaultColumns: [status, duration]
  - name: gateway
    match:
      equals: { type: "api_gateway" }

canonicalFields:
  status:
    type: int
    paths:
      access: status
`

func TestApplySettingsLeavesLogSourcesAloneWhenNil(t *testing.T) {
	s := editableSettings() // LogSources is nil: an older client
	out, err := ApplySettings([]byte(sourcesMain), s)
	if err != nil {
		t.Fatalf("ApplySettings: %v", err)
	}
	if !strings.Contains(string(out), `{logger: "http.log.access"} # access log`) {
		t.Errorf("logSources changed:\n%s", out)
	}
}

func TestApplySettingsEditsLogSources(t *testing.T) {
	s := editableSettings()
	s.LogSources = []LogSource{
		{Name: "gateway", Label: "Gateway", Match: Match{Equals: map[string]string{"type": "api_gateway"}}},
		{Name: "access", Label: "Web", Match: Match{Prefix: map[string]string{"logger": "http.log.access"}}, DefaultColumns: []string{"status"}},
		{Name: "jobs", Match: Match{Present: []string{"job_id"}, Equals: map[string]string{"queue": "default"}}},
	}
	out, err := ApplySettings([]byte(sourcesMain), s)
	if err != nil {
		t.Fatalf("ApplySettings: %v", err)
	}
	cfg, err := parseMain("plumb.yaml", out)
	if err != nil {
		t.Fatalf("result does not parse: %v\n%s", err, out)
	}
	if got := cfg.SourceNames(); strings.Join(got, ",") != "gateway,access,jobs" {
		t.Errorf("order = %v", got)
	}
	jobs, _ := cfg.Source("jobs")
	if jobs.Match.Present[0] != "job_id" || jobs.Match.Equals["queue"] != "default" || jobs.Label != "" {
		t.Errorf("jobs = %+v", jobs)
	}
	access, _ := cfg.Source("access")
	if access.Label != "Web" || len(access.DefaultColumns) != 1 {
		t.Errorf("access = %+v", access)
	}
	text := string(out)
	for _, kept := range []string{"# web server first", `{logger: "http.log.access"} # access log`, "canonicalFields:"} {
		if !strings.Contains(text, kept) {
			t.Errorf("lost %q:\n%s", kept, text)
		}
	}
}

func TestApplySettingsEditsRegexMatch(t *testing.T) {
	const first, second = `App\\Jobs\\\S+ it's`, `(RUNNING|DONE)\s*$`
	edit := func(main, re string) (string, Match) {
		t.Helper()
		s := editableSettings()
		s.LogSources = []LogSource{
			{Name: "access", Match: Match{Prefix: map[string]string{"logger": "http.log.access"}}},
			{Name: "worker", Match: Match{Regex: map[string]string{"@message": re}}, DefaultColumns: []string{"@message"}},
		}
		out, err := ApplySettings([]byte(main), s)
		if err != nil {
			t.Fatalf("ApplySettings: %v", err)
		}
		cfg, err := parseMain("plumb.yaml", out)
		if err != nil {
			t.Fatalf("result does not parse: %v\n%s", err, out)
		}
		worker, _ := cfg.Source("worker")
		return string(out), worker.Match
	}

	added, got := edit(sourcesMain, first)
	if got.Regex["@message"] != first {
		t.Errorf("added regex = %q\n%s", got.Regex, added)
	}
	changed, got := edit(added, second)
	if got.Regex["@message"] != second {
		t.Errorf("changed regex = %q\n%s", got.Regex, changed)
	}
	if !strings.Contains(changed, `'(RUNNING|DONE)\s*$'`) {
		t.Errorf("regex should be single-quoted, with no doubled backslashes:\n%s", changed)
	}
}

func TestApplySettingsRemovesLogSources(t *testing.T) {
	s := editableSettings()
	s.LogSources = []LogSource{{Name: "access", Match: Match{Prefix: map[string]string{"logger": "http.log.access"}}}}
	out, err := ApplySettings([]byte(sourcesMain), s)
	if err != nil {
		t.Fatalf("ApplySettings: %v", err)
	}
	cfg, err := parseMain("plumb.yaml", out)
	if err != nil {
		t.Fatalf("result does not parse: %v\n%s", err, out)
	}
	if got := cfg.SourceNames(); len(got) != 1 || got[0] != "access" {
		t.Errorf("sources = %v", got)
	}
	if access, _ := cfg.Source("access"); access.Label != "" || access.DefaultColumns != nil {
		t.Errorf("cleared fields stayed: %+v", access)
	}
}

func TestSaveMainRejectsRemovingAReferencedLogSource(t *testing.T) {
	dir := copyExample(t)
	data, _ := ReadMain(dir)
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := SettingsOf(cfg)
	s.LogSources = s.LogSources[:1] // canonicalFields still map gateway and application
	next, err := ApplySettings(data, s)
	if err != nil {
		t.Fatalf("ApplySettings: %v", err)
	}
	if _, err := SaveMain(dir, Version(data), next); err == nil || !strings.Contains(err.Error(), "unknown Log Source") {
		t.Fatalf("err = %v, want unknown Log Source", err)
	}
}

func TestWithoutKeyRemovesOnlyThatKey(t *testing.T) {
	in := []byte("# head\nregion: eu-west-1 # keep\n\nsso:\n  startUrl: https://x\n  region: eu-west-1\n\nlogGroupPattern: \"/{env}/{app}\"\n")
	out, err := WithoutKey(in, "sso")
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	if strings.Contains(got, "sso") || strings.Contains(got, "startUrl") {
		t.Errorf("sso left in:\n%s", got)
	}
	for _, want := range []string{"# head", "region: eu-west-1 # keep", `logGroupPattern: "/{env}/{app}"`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	same, err := WithoutKey(in, "absent")
	if err != nil || string(same) != string(in) {
		t.Errorf("a missing key must leave the file as it is: %v", err)
	}
}
