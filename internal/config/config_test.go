package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const exampleDir = "../../examples/team-config"

func TestLoadExampleConfig(t *testing.T) {
	cfg, err := Load(exampleDir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if p := cfg.Patterns(); len(p) != 1 || p[0].Pattern != "/{env}/services/{app}" {
		t.Errorf("patterns = %+v", p)
	}
	if got := cfg.SourceNames(); strings.Join(got, ",") != "access,gateway,application" {
		t.Errorf("sources = %v", got)
	}
	if cfg.Guardrails.ConfirmRangeOver.Std() != 7*24*time.Hour {
		t.Errorf("confirmRangeOver = %v", cfg.Guardrails.ConfirmRangeOver.Std())
	}
	if !cfg.Environments["production"].Danger {
		t.Error("production should be marked danger")
	}
	q, ok := cfg.Query("request-timeline")
	if !ok || q.Params[0].Field != "request_id" {
		t.Errorf("request-timeline not loaded correctly: %+v", q)
	}
	if cfg.Board == nil || cfg.Board.Source != "gateway" || cfg.Board.Failing != "request-set-logs" {
		t.Errorf("board = %+v", cfg.Board)
	}
}

func TestLoadAppliesDefaults(t *testing.T) {
	dir := writeConfig(t, minimalMain, nil)
	cfg, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Guardrails.DefaultRange.Std() != DefaultRange {
		t.Errorf("defaultRange = %v", cfg.Guardrails.DefaultRange.Std())
	}
	if cfg.Guardrails.RequestSetCap != DefaultRequestSetCap {
		t.Errorf("requestSetCap = %d", cfg.Guardrails.RequestSetCap)
	}
	if cfg.CanonicalFields["request_id"].Type != TypeString {
		t.Errorf("field type default not applied")
	}
}

func TestLoadMissingMainFile(t *testing.T) {
	_, err := Load(t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "team config not found") {
		t.Fatalf("want not-found error, got %v", err)
	}
}

func TestLoadRejectsUnknownKeys(t *testing.T) {
	dir := writeConfig(t, minimalMain+"typo: true\n", nil)
	if _, err := Load(dir); err == nil {
		t.Fatal("want error for unknown key")
	}
}

func TestValidationProblems(t *testing.T) {
	tests := []struct {
		name    string
		main    string
		queries map[string]string
		want    string
	}{
		{"pattern without app", strings.Replace(minimalMain, "/{env}/services/{app}", "/{env}/x", 1), nil, "must contain {app} exactly once"},
		{"unknown source in field", minimalMain + "      bogus: x\n", nil, `unknown Log Source "bogus"`},
		{"placeholder without param", minimalMain, map[string]string{"q.yaml": "name: Q\nquery: filter {{x}}\n"}, "placeholder {{x}} has no matching param"},
		{"unknown follow-up", minimalMain, map[string]string{"q.yaml": "name: Q\nquery: x\nfollowUps:\n  - {on: a, label: b, query: nope}\n"}, `unknown Saved Query "nope"`},
		{"param unknown field", minimalMain, map[string]string{"q.yaml": "name: Q\nquery: filter {{a}}\nparams:\n  - {name: a, field: nope}\n"}, `unknown Canonical Field "nope"`},
		{"enum without values", minimalMain, map[string]string{"q.yaml": "name: Q\nquery: filter x = {{a}}\nparams:\n  - {name: a, type: enum}\n"}, "type enum needs values"},
		{"bad int default", minimalMain, map[string]string{"q.yaml": "name: Q\nquery: filter x = {{a}}\nparams:\n  - {name: a, type: int, default: abc}\n"}, "is not an int"},
		{"sso bad start url", minimalMain + ssoBlock("http://x", "eu-west-1", "123456789012", "ReadOnly"), nil, "sso.startUrl"},
		{"sso bad region", minimalMain + ssoBlock("https://x.awsapps.com/start", "moon", "123456789012", "ReadOnly"), nil, "sso.region"},
		{"sso bad account", minimalMain + ssoBlock("https://x.awsapps.com/start", "eu-west-1", "12345", "ReadOnly"), nil, "sso.accountId"},
		{"sso bad role", minimalMain + ssoBlock("https://x.awsapps.com/start", "eu-west-1", "123456789012", "Read Only"), nil, "sso.roleName"},
		{"environment name with a slash", minimalMain + "environments:\n  \"eu/prod\": {}\n", nil, `environments."eu/prod": name`},
		{"source with an invalid regex", regexSource("a(b"), nil, `match.regex."@message": not a valid regular expression`},
		{"source with an empty regex", regexSource(""), nil, `match.regex."@message": needs a value`},
		{"source with a multi-line regex", regexSource("a\nb"), nil, `match.regex."@message": must be on one line`},
		{"query sources unknown", minimalMain, map[string]string{"q.yaml": "name: Q\nquery: x\nsources: [nope]\n"}, `unknown Log Source "nope"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := writeConfig(t, tt.main, tt.queries)
			_, err := Load(dir)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("want error containing %q, got %v", tt.want, err)
			}
		})
	}
}

// regexSource is minimalMain plus a Log Source matching @message against re.
func regexSource(re string) string {
	return strings.Replace(minimalMain, "logSources:\n", fmt.Sprintf("logSources:\n  - name: worker\n    match: { regex: { \"@message\": %q } }\n", re), 1)
}

func TestLoadSourceRegex(t *testing.T) {
	cfg, err := Load(writeConfig(t, regexSource(`App\\Jobs\\\S+`), nil))
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := cfg.Source("worker"); s.Match.Regex["@message"] != `App\\Jobs\\\S+` {
		t.Errorf("worker = %+v", s)
	}
}

func TestValidateComposite(t *testing.T) {
	cfg := &Config{
		LogGroupPattern: "/{env}/{app}",
		LogSources:      []LogSource{{Name: "a", Match: Match{Present: []string{"x"}}}},
		CanonicalFields: map[string]CanonicalField{
			"m":    {Type: TypeString, Paths: map[string]string{"a": "m"}},
			"bad":  {Type: TypeString, Composite: []string{"m", "nope", "bad"}},
			"nest": {Type: TypeString, Composite: []string{"bad"}},
		},
	}
	applyDefaults(cfg)
	err := Validate(cfg)
	if err == nil {
		t.Fatal("want error")
	}
	for _, want := range []string{`unknown Canonical Field "nope"`, "cannot reference itself", "is itself composite"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in %v", want, err)
		}
	}
}

func TestPlaceholders(t *testing.T) {
	got := Placeholders("filter {{ a }} and {{b}} or {{a}} {{ 1bad }}")
	if strings.Join(got, ",") != "a,b" {
		t.Errorf("got %v", got)
	}
	out := ReplacePlaceholders("x={{a}} y={{ b }}", func(n string) string { return strings.ToUpper(n) })
	if out != "x=A y=B" {
		t.Errorf("got %q", out)
	}
}

func TestParseDuration(t *testing.T) {
	tests := []struct {
		in      string
		want    time.Duration
		wantErr bool
	}{
		{"7d", 7 * 24 * time.Hour, false},
		{"90m", 90 * time.Minute, false},
		{" 1h ", time.Hour, false},
		{"xd", 0, true},
		{"-1h", 0, true},
		{"soon", 0, true},
	}
	for _, tt := range tests {
		got, err := ParseDuration(tt.in)
		if (err != nil) != tt.wantErr || got != tt.want {
			t.Errorf("ParseDuration(%q) = %v, %v", tt.in, got, err)
		}
	}
	var d Duration
	if err := d.UnmarshalText([]byte("2d")); err != nil || d.Std() != 48*time.Hour {
		t.Errorf("UnmarshalText: %v %v", d, err)
	}
	if b, _ := d.MarshalText(); string(b) != "48h0m0s" {
		t.Errorf("MarshalText = %s", b)
	}
}

const minimalMain = `logGroupPattern: "/{env}/services/{app}"
logSources:
  - name: gateway
    match:
      equals: { type: api_gateway }
canonicalFields:
  request_id:
    paths:
      gateway: requestId
`

func writeConfig(t *testing.T, main string, queries map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, MainFile), []byte(main), 0o600); err != nil {
		t.Fatal(err)
	}
	if len(queries) > 0 {
		qdir := filepath.Join(dir, QueriesDir)
		if err := os.Mkdir(qdir, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, body := range queries {
			if err := os.WriteFile(filepath.Join(qdir, name), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	return dir
}

func TestDuplicateQueryIDs(t *testing.T) {
	dir := writeConfig(t, minimalMain, map[string]string{"q.yaml": "name: A\nquery: x\n", "q.yml": "name: B\nquery: y\n"})
	_, err := Load(dir)
	if err == nil || !strings.Contains(err.Error(), "two files define this Saved Query") {
		t.Fatalf("got %v", err)
	}
}

func ssoBlock(startURL, region, account, role string) string {
	return "sso:\n  startUrl: \"" + startURL + "\"\n  region: \"" + region + "\"\n  accountId: \"" + account + "\"\n  roleName: \"" + role + "\"\n"
}

func TestLoadSSO(t *testing.T) {
	dir := writeConfig(t, minimalMain+ssoBlock("https://my-org.awsapps.com/start", "eu-west-1", "123456789012", "ReadOnly"), nil)
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := SSO{StartURL: "https://my-org.awsapps.com/start", Region: "eu-west-1", AccountID: "123456789012", RoleName: "ReadOnly"}
	if cfg.SSO != want {
		t.Errorf("SSO = %+v, want %+v", cfg.SSO, want)
	}
}

func TestLoadSSOWithoutAccountAndRole(t *testing.T) {
	dir := writeConfig(t, minimalMain+ssoBlock("https://my-org.awsapps.com/start", "eu-west-1", "", ""), nil)
	cfg, err := Load(dir)
	if err != nil {
		t.Fatalf("an sso section without account and role must load (they are chosen after sign-in): %v", err)
	}
	if cfg.SSO.HasRole() {
		t.Errorf("HasRole = true for %+v", cfg.SSO)
	}
}
