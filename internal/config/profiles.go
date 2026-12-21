package config

import (
	"slices"
	"strings"
)

// ExceptionClassField is the Canonical Field a profile's errors are grouped
// by. Like endpoint and status, the name is fixed.
const ExceptionClassField = "exception_class"

// Profiles configures profiles (docs/DECISIONS.md D55): a summary page for
// one value of a Canonical Field, such as a customer account or an API
// client. Fields lists which; source and failing default to the board's.
type Profiles struct {
	// Source is the Log Source with one entry per Request. Default: board.source.
	Source string `yaml:"source" json:"source"`
	// Fields are the Canonical Fields a profile can be opened for. Without
	// any there are no profiles.
	Fields []string `yaml:"fields" json:"fields"`
	// Failing is the Saved Query opened on the failing Requests, as a
	// Request Set. Default: board.failing.
	Failing string `yaml:"failing" json:"failing,omitempty"`
}

// EffectiveProfiles returns the profiles with their defaults applied, or
// nil when there is nothing to profile: no profiles.fields, or no source
// (no profiles.source and no board).
func (c *Config) EffectiveProfiles() *Profiles {
	if c.Profiles == nil || len(c.Profiles.Fields) == 0 {
		return nil
	}
	out := *c.Profiles
	out.Fields = slices.Clone(out.Fields)
	if c.Board != nil {
		out.Source = cmpOr(out.Source, c.Board.Source)
		out.Failing = cmpOr(out.Failing, c.Board.Failing)
	}
	if out.Source == "" {
		return nil
	}
	return &out
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// validateProfiles checks the profiles section.
func validateProfiles(cfg *Config, p *problems) {
	if cfg.Profiles == nil {
		return
	}
	source := cfg.Profiles.Source
	if source == "" && cfg.Board != nil {
		source = cfg.Board.Source
	}
	switch {
	case strings.TrimSpace(source) == "":
		p.add("profiles.source: required without a board (the Log Source with one entry per Request)")
		return
	case !hasSource(cfg, source):
		p.add("profiles.source: unknown Log Source %q", source)
		return
	}
	checkRequestFields(cfg, "profiles", source, p)
	if len(cfg.Profiles.Fields) == 0 {
		p.add("profiles.fields: required (the Canonical Fields to profile, e.g. [account])")
	}
	validateProfileFields(cfg, cfg.Profiles.Fields, source, p)
	if f := cfg.Profiles.Failing; f != "" {
		if _, ok := cfg.Query(f); !ok {
			p.add("profiles.failing: unknown Saved Query %q", f)
		}
	}
}

func hasSource(cfg *Config, name string) bool {
	_, ok := cfg.Source(name)
	return ok
}

func validateProfileFields(cfg *Config, names []string, source string, p *problems) {
	seen := map[string]bool{}
	for _, name := range names {
		f, ok := cfg.CanonicalFields[name]
		switch {
		case seen[name]:
			p.add("profiles.fields: %q listed twice", name)
		case !ok:
			p.add("profiles.fields: unknown Canonical Field %q", name)
		case len(f.Composite) > 0:
			p.add("profiles.fields: %q is composite; profile one of its parts instead", name)
		case f.Paths[source] == "":
			p.add("profiles.fields: Canonical Field %q has no path in Log Source %q", name, source)
		}
		seen[name] = true
	}
}

// ExceptionSources lists, in declaration order, the Log Sources where both
// the exception_class Canonical Field and field have a path: where a
// profile of field reads its exceptions.
func (c *Config) ExceptionSources(field string) []string {
	exc, ok := c.CanonicalFields[ExceptionClassField]
	if !ok {
		return nil
	}
	f := c.CanonicalFields[field]
	var out []string
	for _, s := range c.SourceNames() {
		if exc.Paths[s] != "" && f.Paths[s] != "" {
			out = append(out, s)
		}
	}
	return out
}
