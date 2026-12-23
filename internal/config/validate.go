package config

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ValidationError lists every problem found in a team config.
type ValidationError struct {
	Problems []string
}

func (e *ValidationError) Error() string {
	return "invalid team config:\n  - " + strings.Join(e.Problems, "\n  - ")
}

type problems []string

func (p *problems) add(format string, args ...any) {
	*p = append(*p, fmt.Sprintf(format, args...))
}

var nameRE = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

// Validate checks cross-references and value constraints of a loaded config.
func Validate(cfg *Config) error {
	var p problems
	validatePatterns(cfg, &p)
	validateEnvironments(cfg, &p)
	validateSSO(cfg.SSO, &p)
	validateGuardrails(cfg, &p)
	validateSources(cfg, &p)
	validateFields(cfg, &p)
	validateTimeline(cfg, &p)
	validateQueries(cfg, &p)
	validateBoard(cfg, &p)
	validateProfiles(cfg, &p)
	if len(p) > 0 {
		return &ValidationError{Problems: p}
	}
	return nil
}

// envNameRE matches what {env} can stand for: one segment of a CloudWatch
// log group name.
var envNameRE = regexp.MustCompile(`^[A-Za-z0-9._#-]+$`)

func validateEnvironments(cfg *Config, p *problems) {
	for name := range cfg.Environments {
		if !envNameRE.MatchString(name) {
			p.add("environments.%q: name must be one part of a log group name (letters, digits, . _ - #)", name)
		}
	}
}

var (
	awsRegionRE = regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-[0-9]+$`)
	accountIDRE = regexp.MustCompile(`^[0-9]{12}$`)
	roleNameRE  = regexp.MustCompile(`^[A-Za-z0-9+=,.@_-]{1,64}$`)
)

// validateSSO checks the sso section when present. It is optional so that
// `plumb serve --demo` and `plumb validate` work without it; `plumb serve`
// requires it.
func validateSSO(s SSO, p *problems) {
	if s.IsEmpty() {
		return
	}
	checkSSO(s, "sso.", p)
}

// ValidateSSO checks a set of SSO settings, such as the personal ones
// entered in the UI. The start URL and region are required; the account and
// role may be left empty, to be chosen after signing in.
func ValidateSSO(s SSO) error {
	var p problems
	checkSSO(s, "", &p)
	if len(p) > 0 {
		return errors.New("invalid AWS settings:\n  - " + strings.Join(p, "\n  - "))
	}
	return nil
}

// ValidAccountID reports whether s looks like a 12-digit AWS account id.
func ValidAccountID(s string) bool {
	return accountIDRE.MatchString(s)
}

// ValidRegion reports whether s looks like an AWS region name.
func ValidRegion(s string) bool {
	return awsRegionRE.MatchString(s)
}

func checkSSO(s SSO, prefix string, p *problems) {
	if u, err := url.Parse(s.StartURL); err != nil || u.Scheme != "https" || u.Host == "" {
		p.add("%sstartUrl %q must be an https URL, e.g. https://my-org.awsapps.com/start", prefix, s.StartURL)
	}
	if !awsRegionRE.MatchString(s.Region) {
		p.add("%sregion %q must be an AWS region, e.g. eu-west-1", prefix, s.Region)
	}
	if s.AccountID != "" && !accountIDRE.MatchString(s.AccountID) {
		hint := ""
		if prefix != "" {
			hint = " (quote it in YAML)"
		}
		p.add("%saccountId %q must be a 12-digit AWS account id%s", prefix, s.AccountID, hint)
	}
	if s.RoleName != "" && !roleNameRE.MatchString(s.RoleName) {
		p.add("%sroleName %q must be the name of a permission set, e.g. ReadOnly", prefix, s.RoleName)
	}
}

func validateGuardrails(cfg *Config, p *problems) {
	g := cfg.Guardrails
	if g.RequestSetCap < 1 || g.RequestSetCap > MaxRequestSetCap {
		p.add("guardrails.requestSetCap must be between 1 and %d, got %d", MaxRequestSetCap, g.RequestSetCap)
	}
	if g.DefaultRange.Std() > g.ConfirmRangeOver.Std() {
		p.add("guardrails.defaultRange (%s) must not exceed confirmRangeOver (%s)", g.DefaultRange.Std(), g.ConfirmRangeOver.Std())
	}
}

func validateSources(cfg *Config, p *problems) {
	if len(cfg.LogSources) == 0 {
		p.add("logSources: define at least one Log Source")
	}
	seen := map[string]bool{}
	for i, s := range cfg.LogSources {
		where := fmt.Sprintf("logSources[%d]", i)
		if !nameRE.MatchString(s.Name) {
			p.add("%s: name %q must be lowercase letters, digits, - or _", where, s.Name)
		}
		if seen[s.Name] {
			p.add("%s: duplicate Log Source %q", where, s.Name)
		}
		seen[s.Name] = true
		if s.Match.IsEmpty() {
			p.add("%s (%s): match needs at least one of equals, prefix, regex, present", where, s.Name)
		}
		validateRegexes(fmt.Sprintf("%s (%s)", where, s.Name), s.Match.Regex, p)
	}
}

func validateRegexes(where string, regexes map[string]string, p *problems) {
	for _, path := range slices.Sorted(maps.Keys(regexes)) {
		at, re := fmt.Sprintf("%s: match.regex.%q", where, path), regexes[path]
		if re == "" {
			p.add("%s: needs a value", at)
			continue
		}
		if strings.ContainsAny(re, "\r\n") {
			p.add("%s: must be on one line", at)
		}
		if _, err := regexp.Compile(re); err != nil {
			p.add("%s: not a valid regular expression: %v", at, err)
		}
	}
}

func validateFields(cfg *Config, p *problems) {
	sources := toSet(cfg.SourceNames())
	for name, f := range cfg.CanonicalFields {
		where := "canonicalFields." + name
		if !nameRE.MatchString(name) {
			p.add("%s: name must be lowercase letters, digits, - or _", where)
		}
		validateType(where, f.Type, f.Values, p)
		if len(f.Composite) > 0 {
			validateComposite(cfg, name, f, p)
			continue
		}
		if len(f.Paths) == 0 {
			p.add("%s: needs paths (one per Log Source) or composite", where)
		}
		for src, path := range f.Paths {
			if !sources[src] {
				p.add("%s.paths: unknown Log Source %q", where, src)
			}
			if strings.TrimSpace(path) == "" {
				p.add("%s.paths.%s: empty path", where, src)
			}
		}
	}
}

func validateComposite(cfg *Config, name string, f CanonicalField, p *problems) {
	where := "canonicalFields." + name
	if len(f.Paths) > 0 {
		p.add("%s: a composite field cannot also have paths", where)
	}
	if f.Type != TypeString {
		p.add("%s: a composite field must be of type string", where)
	}
	for _, part := range f.Composite {
		pf, ok := cfg.CanonicalFields[part]
		switch {
		case part == name:
			p.add("%s: composite cannot reference itself", where)
		case !ok:
			p.add("%s.composite: unknown Canonical Field %q", where, part)
		case len(pf.Composite) > 0:
			p.add("%s.composite: %q is itself composite (nesting is not supported)", where, part)
		}
	}
}

func validateType(where, typ string, values []string, p *problems) {
	switch typ {
	case TypeString, TypeInt:
		if len(values) > 0 {
			p.add("%s: values are only allowed for type enum", where)
		}
	case TypeEnum:
		if len(values) == 0 {
			p.add("%s: type enum needs values", where)
		}
	default:
		p.add("%s: unknown type %q (want string, int or enum)", where, typ)
	}
}

func validateQueries(cfg *Config, p *problems) {
	sources := toSet(cfg.SourceNames())
	ids := map[string]bool{}
	for _, q := range cfg.Queries {
		if ids[q.ID] {
			p.add("queries/%s: two files define this Saved Query (.yaml and .yml?)", q.ID)
		}
		ids[q.ID] = true
	}
	for _, q := range cfg.Queries {
		where := "queries/" + q.ID
		if strings.TrimSpace(q.Name) == "" {
			p.add("%s: name is required", where)
		}
		if strings.TrimSpace(q.Query) == "" {
			p.add("%s: query is required", where)
		}
		for _, s := range q.Sources {
			if !sources[s] {
				p.add("%s.sources: unknown Log Source %q", where, s)
			}
		}
		validateView(where, q.View, p)
		validateParams(cfg, where, q, p)
		for i, fu := range q.FollowUps {
			fw := fmt.Sprintf("%s.followUps[%d]", where, i)
			if fu.On == "" || fu.Query == "" || fu.Label == "" {
				p.add("%s: on, label and query are required", fw)
			}
			if fu.Query != "" && !ids[fu.Query] {
				p.add("%s: unknown Saved Query %q", fw, fu.Query)
			}
		}
	}
}

func validateParams(cfg *Config, where string, q SavedQuery, p *problems) {
	declared := map[string]bool{}
	for _, prm := range q.Params {
		pw := where + ".params." + prm.Name
		if declared[prm.Name] {
			p.add("%s: duplicate param", pw)
		}
		declared[prm.Name] = true
		if prm.Field != "" {
			if _, ok := cfg.CanonicalFields[prm.Field]; !ok {
				p.add("%s: unknown Canonical Field %q", pw, prm.Field)
			}
			continue
		}
		validateType(pw, prm.Type, prm.Values, p)
		if prm.Default != "" && prm.Type == TypeInt {
			if _, err := strconv.ParseInt(prm.Default, 10, 64); err != nil {
				p.add("%s: default %q is not an int", pw, prm.Default)
			}
		}
	}
	for _, name := range Placeholders(q.Query) {
		if !declared[name] {
			p.add("%s: placeholder {{%s}} has no matching param", where, name)
		}
	}
}

func toSet(items []string) map[string]bool {
	set := make(map[string]bool, len(items))
	for _, it := range items {
		set[it] = true
	}
	return set
}
