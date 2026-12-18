package config

import (
	"slices"
	"strings"
)

// Canonical Fields a profile can be opened for by default, and the one its
// exceptions are grouped by. Like endpoint and status, the names are fixed.
const (
	TenantField         = "tenant"
	IntegratorField     = "integrator"
	ExceptionClassField = "exception_class"
)

// DefaultProfileFields are profiled when plumb.yaml lists no fields.
var DefaultProfileFields = []string{TenantField, IntegratorField}

// Profiles configures the Tenant / Integrator profile (docs/DECISIONS.md
// D55): a summary page for one value of a Canonical Field. Every key is
// optional; the section itself is only needed without a board, or to
// profile other fields.
type Profiles struct {
	// Source is the Log Source with one entry per Request. Default: board.source.
	Source string `yaml:"source" json:"source"`
	// Fields are the Canonical Fields a profile can be opened for. Default:
	// tenant and integrator, those of them that have a path in Source.
	Fields []string `yaml:"fields" json:"fields"`
	// Failing is the Saved Query opened on the failing Requests, as a
	// Request Set. Default: board.failing.
	Failing string `yaml:"failing" json:"failing,omitempty"`
}

// EffectiveProfiles returns the profiles with their defaults applied, or
// nil when there is nothing to profile: no source (no profiles.source and
// no board) or no field.
func (c *Config) EffectiveProfiles() *Profiles {
	var out Profiles
	if c.Profiles != nil {
		out = *c.Profiles
	}
	if c.Board != nil {
		out.Source = cmpOr(out.Source, c.Board.Source)
		out.Failing = cmpOr(out.Failing, c.Board.Failing)
	}
	if out.Source == "" {
		return nil
	}
	if len(out.Fields) == 0 {
		out.Fields = c.defaultProfileFields(out.Source)
	} else {
		out.Fields = slices.Clone(out.Fields)
	}
	if len(out.Fields) == 0 {
		return nil
	}
	return &out
}

// defaultProfileFields are the default fields that can be profiled from source.
func (c *Config) defaultProfileFields(source string) []string {
	var out []string
	for _, name := range DefaultProfileFields {
		if f, ok := c.CanonicalFields[name]; ok && f.Paths[source] != "" {
			out = append(out, name)
		}
	}
	return out
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// validateProfiles checks an explicit profiles section; the defaults
// derived from the board never fail.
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
		p.add("profiles.source: required without a board (the Log Source with one entry per Request, e.g. usage)")
		return
	case !hasSource(cfg, source):
		p.add("profiles.source: unknown Log Source %q", source)
		return
	}
	checkRequestFields(cfg, "profiles", source, p)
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
