package config

import (
	"reflect"
	"strings"
	"testing"
)

const patternsRest = `logSources:
  - name: gateway
    match:
      equals: { type: api_gateway }
`

func TestLoadReadsPatternListOfStringsAndMappings(t *testing.T) {
	main := `logGroupPatterns:
  - "/{env}/usvcs/{app}"
  - { pattern: "/{env}/workers/{app}", app: "{app}-worker" }
  - pattern: "/global/{app}"
` + patternsRest
	cfg, err := Load(writeConfig(t, main, nil))
	if err != nil {
		t.Fatal(err)
	}
	want := []LogGroupPattern{
		{Pattern: "/{env}/usvcs/{app}"},
		{Pattern: "/{env}/workers/{app}", App: "{app}-worker"},
		{Pattern: "/global/{app}"},
	}
	if got := cfg.Patterns(); !reflect.DeepEqual(got, want) {
		t.Errorf("Patterns = %+v", got)
	}
	if !want[2].Shared() || want[0].Shared() {
		t.Error("Shared: only a pattern without {env} is shared")
	}
	if got := want[1].AppName("orders"); got != "orders-worker" {
		t.Errorf("AppName = %q", got)
	}
	if got := want[0].AppName("orders"); got != "orders" {
		t.Errorf("AppName without template = %q", got)
	}
}

func TestLoadKeepsSinglePatternKey(t *testing.T) {
	cfg, err := Load(writeConfig(t, minimalMain, nil))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Patterns(); len(got) != 1 || got[0].Pattern != "/{env}/services/{app}" {
		t.Errorf("Patterns = %+v", got)
	}
}

func TestPatternValidation(t *testing.T) {
	tests := []struct {
		name, patterns, want string
	}{
		{"both keys", "logGroupPattern: \"/{env}/a/{app}\"\nlogGroupPatterns: [\"/{env}/b/{app}\"]\n", "not both"},
		{"none", "", "logGroupPatterns is required"},
		{"only shared", "logGroupPatterns: [\"/global/{app}\"]\n", "at least one pattern needs {env}"},
		{"no app", "logGroupPatterns: [\"/{env}/x\"]\n", "logGroupPatterns[0]: pattern \"/{env}/x\" must contain {app} exactly once"},
		{"two envs", "logGroupPatterns: [\"/{env}/{env}/{app}\"]\n", "{env} at most once"},
		{"unknown placeholder", "logGroupPatterns: [\"/{env}/{team}/{app}\"]\n", "only use the placeholders"},
		{"duplicate", "logGroupPatterns: [\"/{env}/{app}\", \"/{env}/{app}\"]\n", "listed twice"},
		{"bad app template", "logGroupPatterns: [{ pattern: \"/{env}/w/{app}\", app: worker }]\n", "must contain {app} exactly once"},
		{"app template with slash", "logGroupPatterns: [{ pattern: \"/{env}/w/{app}\", app: \"w/{app}\" }]\n", "no other placeholder or /"},
		{"unknown key", "logGroupPatterns: [{ pattern: \"/{env}/w/{app}\", name: x }]\n", "unknown key \"name\""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(writeConfig(t, tt.patterns+patternsRest, nil))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("want error containing %q, got %v", tt.want, err)
			}
		})
	}
}

func TestApplySettingsKeepsSinglePatternKey(t *testing.T) {
	out, err := ApplySettings([]byte("logGroupPattern: \"/{env}/a/{app}\" # where\n"), Settings{
		LogGroupPatterns: []LogGroupPattern{{Pattern: "/{env}/b/{app}"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `logGroupPattern: "/{env}/b/{app}" # where`) || strings.Contains(string(out), "logGroupPatterns") {
		t.Errorf("out =\n%s", out)
	}
}

func TestApplySettingsWritesPatternList(t *testing.T) {
	in := "region: eu-west-1\nlogGroupPattern: \"/{env}/a/{app}\"\nguardrails: {}\n"
	pats := []LogGroupPattern{{Pattern: "/{env}/a/{app}"}, {Pattern: "/{env}/w/{app}", App: "{app}-worker"}, {Pattern: "/global/{app}"}}
	settings := Settings{
		Region:           "eu-west-1",
		LogGroupPatterns: pats,
		Guardrails:       GuardrailSettings{DefaultRange: "1h", ConfirmRangeOver: "7d", RequestSetCap: 200},
	}
	out, err := ApplySettings([]byte(in), settings)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if strings.Contains(s, "logGroupPattern:") {
		t.Errorf("the single-pattern key should be replaced:\n%s", s)
	}
	if i, j := strings.Index(s, "region"), strings.Index(s, "logGroupPatterns"); j < i {
		t.Errorf("logGroupPatterns should take the old key's place:\n%s", s)
	}
	cfg, err := parseMain("plumb.yaml", out)
	if err != nil {
		t.Fatalf("result does not parse: %v\n%s", err, s)
	}
	if !reflect.DeepEqual(cfg.Patterns(), pats) {
		t.Errorf("Patterns = %+v\n%s", cfg.Patterns(), s)
	}

	// Back to one plain pattern: the list stays a list.
	settings.LogGroupPatterns = pats[:1]
	out, err = ApplySettings(out, settings)
	if err != nil {
		t.Fatal(err)
	}
	if cfg, _ := parseMain("plumb.yaml", out); cfg == nil || len(cfg.LogGroupPatterns) != 1 || cfg.LogGroupPattern != "" {
		t.Errorf("out =\n%s", out)
	}
}
