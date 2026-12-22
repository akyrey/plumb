package config

import (
	"errors"
	"fmt"
	"strings"
)

// Placeholders a log group pattern and an App name template can hold.
const (
	EnvPlaceholder = "{env}"
	AppPlaceholder = "{app}"
)

// LogGroupPattern says where plumb finds Apps' log groups, such as
// "/{env}/services/{app}". A pattern without {env} matches log groups shared
// by every Environment, such as "/global/{app}". App renames the Apps the
// pattern finds, such as "{app}-worker", so that two patterns finding the
// same name keep separate Apps; empty means "{app}".
//
// In plumb.yaml an entry is either the pattern alone or a mapping:
//
//	logGroupPatterns:
//	  - "/{env}/services/{app}"
//	  - { pattern: "/{env}/workers/{app}", app: "{app}-worker" }
type LogGroupPattern struct {
	Pattern string `yaml:"pattern" json:"pattern"`
	App     string `yaml:"app,omitempty" json:"app,omitempty"`
}

// UnmarshalYAML reads an entry written as a plain string or as a mapping.
func (p *LogGroupPattern) UnmarshalYAML(unmarshal func(any) error) error {
	var s string
	if err := unmarshal(&s); err == nil {
		*p = LogGroupPattern{Pattern: s}
		return nil
	}
	var m map[string]string
	if err := unmarshal(&m); err != nil {
		return errors.New(`a log group pattern is a string or a mapping with pattern and app, e.g. { pattern: "/{env}/workers/{app}", app: "{app}-worker" }`)
	}
	for k := range m {
		if k != "pattern" && k != "app" {
			return fmt.Errorf("unknown key %q in a log group pattern (want pattern, app)", k)
		}
	}
	*p = LogGroupPattern{Pattern: m["pattern"], App: m["app"]}
	return nil
}

// Shared reports whether the pattern has no {env}: its Apps belong to every
// Environment.
func (p LogGroupPattern) Shared() bool {
	return !strings.Contains(p.Pattern, EnvPlaceholder)
}

// AppName returns the name of the App whose log group matched {app} with raw.
func (p LogGroupPattern) AppName(raw string) string {
	if p.App == "" {
		return raw
	}
	return strings.Replace(p.App, AppPlaceholder, raw, 1)
}

// Patterns returns the log group patterns in order: logGroupPattern (the
// older, single-pattern key) first, then logGroupPatterns. The first
// pattern that matches a log group wins.
func (c *Config) Patterns() []LogGroupPattern {
	out := make([]LogGroupPattern, 0, len(c.LogGroupPatterns)+1)
	if c.LogGroupPattern != "" {
		out = append(out, LogGroupPattern{Pattern: c.LogGroupPattern})
	}
	return append(out, c.LogGroupPatterns...)
}

func validatePatterns(cfg *Config, p *problems) {
	if cfg.LogGroupPattern != "" && len(cfg.LogGroupPatterns) > 0 {
		p.add("use logGroupPatterns or logGroupPattern, not both: move %q into logGroupPatterns", cfg.LogGroupPattern)
		return
	}
	pats := cfg.Patterns()
	if len(pats) == 0 {
		p.add("logGroupPatterns is required, e.g. [\"/{env}/services/{app}\"]")
		return
	}
	key := "logGroupPatterns"
	if cfg.LogGroupPattern != "" {
		key = "logGroupPattern"
	}
	seen := map[string]bool{}
	withEnv := false
	for i, pat := range pats {
		where := fmt.Sprintf("%s[%d]", key, i)
		if key == "logGroupPattern" {
			where = key
		}
		for _, problem := range PatternProblems(pat) {
			p.add("%s: %s", where, problem)
		}
		if seen[pat.Pattern] {
			p.add("%s: %q is listed twice", where, pat.Pattern)
		}
		seen[pat.Pattern] = true
		withEnv = withEnv || !pat.Shared()
	}
	if !withEnv {
		p.add("%s: at least one pattern needs {env}, e.g. \"/{env}/services/{app}\": a pattern without it is shared by the Environments the others find", key)
	}
}

// PatternProblems lists what is wrong with one log group pattern.
func PatternProblems(pat LogGroupPattern) []string {
	var out []string
	s := pat.Pattern
	switch {
	case s == "":
		out = append(out, "pattern is empty, e.g. \"/{env}/services/{app}\"")
	case strings.Count(s, AppPlaceholder) != 1 || strings.Count(s, EnvPlaceholder) > 1:
		out = append(out, fmt.Sprintf("pattern %q must contain {app} exactly once and {env} at most once", s))
	case strings.Count(s, "{") != strings.Count(s, AppPlaceholder)+strings.Count(s, EnvPlaceholder):
		out = append(out, fmt.Sprintf("pattern %q may only use the placeholders {env} and {app}", s))
	}
	if pat.App != "" && (strings.Count(pat.App, AppPlaceholder) != 1 || strings.ContainsAny(strings.ReplaceAll(pat.App, AppPlaceholder, ""), "{}/")) {
		out = append(out, fmt.Sprintf("app %q must contain {app} exactly once, e.g. \"{app}-worker\", and no other placeholder or /", pat.App))
	}
	return out
}
