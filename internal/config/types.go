// Package config loads and validates the team configuration: the YAML files
// kept in a shared git repository (see docs/adr/0001).
package config

import (
	"regexp"
	"time"
)

// Field value types supported by Canonical Fields and query parameters.
const (
	TypeString = "string"
	TypeInt    = "int"
	TypeEnum   = "enum"
)

// Defaults applied when the team config leaves guardrails unset.
const (
	DefaultRange            = time.Hour
	DefaultConfirmRangeOver = 7 * 24 * time.Hour
	DefaultRequestSetCap    = 200
	MaxRequestSetCap        = 1000
)

// Config is the fully loaded team configuration.
type Config struct {
	Region string `yaml:"region"`
	SSO    SSO    `yaml:"sso"`
	// LogGroupPattern is the older, single-pattern form of LogGroupPatterns;
	// use Patterns to read either.
	LogGroupPattern  string                         `yaml:"logGroupPattern"`
	LogGroupPatterns []LogGroupPattern              `yaml:"logGroupPatterns"`
	Apps             map[string]AppOverride         `yaml:"apps"`
	Environments     map[string]EnvironmentOverride `yaml:"environments"`
	Guardrails       Guardrails                     `yaml:"guardrails"`
	LogSources       []LogSource                    `yaml:"logSources"`
	CanonicalFields  map[string]CanonicalField      `yaml:"canonicalFields"`
	Timeline         Timeline                       `yaml:"timeline"`
	// Board is the Endpoint health board; nil when the team has none.
	Board *Board `yaml:"board"`
	// Profiles configures profiles of Canonical Field values; see EffectiveProfiles.
	Profiles *Profiles `yaml:"profiles"`

	// Queries are loaded from queries/*.yaml, keyed by file name (ID).
	Queries []SavedQuery `yaml:"-"`
	// Dir is the team config directory the config was loaded from.
	Dir string `yaml:"-"`
}

// SSO tells plumb how to sign in through AWS IAM Identity Center (SSO).
// None of these values is secret: they only say where to sign in and which
// role to use. Tokens live in the OS keychain, never in ~/.aws.
type SSO struct {
	// StartURL is the AWS access portal URL, e.g. https://my-org.awsapps.com/start.
	StartURL string `yaml:"startUrl" json:"startUrl"`
	// Region is the region of the Identity Center instance.
	Region string `yaml:"region" json:"region"`
	// AccountID is the AWS account that holds the log groups. Empty means
	// it is chosen after signing in.
	AccountID string `yaml:"accountId" json:"accountId"`
	// RoleName is the permission set (role) to assume in AccountID. Empty
	// means it is chosen after signing in.
	RoleName string `yaml:"roleName" json:"roleName"`
}

// HasRole reports whether both the account and the role are given.
func (s SSO) HasRole() bool {
	return s.AccountID != "" && s.RoleName != ""
}

// IsEmpty reports whether no SSO setting is given.
func (s SSO) IsEmpty() bool {
	return s == SSO{}
}

// AppOverride customises a discovered App.
type AppOverride struct {
	Label  string `yaml:"label" json:"label,omitempty"`
	Hidden bool   `yaml:"hidden" json:"hidden,omitempty"`
}

// EnvironmentOverride customises a discovered Environment. Hidden leaves it
// out of the catalog even when its log groups exist.
type EnvironmentOverride struct {
	Label  string `yaml:"label" json:"label,omitempty"`
	Danger bool   `yaml:"danger" json:"danger,omitempty"`
	Order  int    `yaml:"order" json:"order,omitempty"`
	Hidden bool   `yaml:"hidden" json:"hidden,omitempty"`
}

// Guardrails bound how much a query may scan.
type Guardrails struct {
	DefaultRange     Duration `yaml:"defaultRange" json:"defaultRange"`
	ConfirmRangeOver Duration `yaml:"confirmRangeOver" json:"confirmRangeOver"`
	RequestSetCap    int      `yaml:"requestSetCap" json:"requestSetCap"`
}

// LogSource is a named producer of Log Entries recognised by Match.
type LogSource struct {
	Name           string   `yaml:"name" json:"name"`
	Label          string   `yaml:"label" json:"label,omitempty"`
	Match          Match    `yaml:"match" json:"match"`
	DefaultColumns []string `yaml:"defaultColumns" json:"defaultColumns,omitempty"`
}

// Match recognises a Log Source. All listed conditions must hold. A path is
// a field of a JSON entry, or, in Log Sources, @message for the whole line,
// JSON or not.
type Match struct {
	Equals map[string]string `yaml:"equals" json:"equals,omitempty"`
	Prefix map[string]string `yaml:"prefix" json:"prefix,omitempty"`
	// Regex values match anywhere in the field unless anchored. Only Log
	// Sources support it, not the timeline.jobs matches.
	Regex   map[string]string `yaml:"regex" json:"regex,omitempty"`
	Present []string          `yaml:"present" json:"present,omitempty"`
}

// IsEmpty reports whether the match has no conditions.
func (m Match) IsEmpty() bool {
	return len(m.Equals) == 0 && len(m.Prefix) == 0 && len(m.Regex) == 0 && len(m.Present) == 0
}

// CanonicalField maps one team-wide name to its path in each Log Source
// (see docs/adr/0002). A composite field is made of other Canonical Fields
// and its value is their values joined by a single space.
type CanonicalField struct {
	Label     string            `yaml:"label" json:"label,omitempty"`
	Type      string            `yaml:"type" json:"type"`
	Values    []string          `yaml:"values" json:"values,omitempty"`
	Paths     map[string]string `yaml:"paths" json:"paths,omitempty"`
	Composite []string          `yaml:"composite" json:"composite,omitempty"`
}

// SavedQuery is a named, Environment-independent query shared with the team.
type SavedQuery struct {
	ID          string     `yaml:"-" json:"id"`
	Name        string     `yaml:"name" json:"name"`
	Description string     `yaml:"description" json:"description,omitempty"`
	Tags        []string   `yaml:"tags" json:"tags,omitempty"`
	Sources     []string   `yaml:"sources" json:"sources,omitempty"`
	Params      []Param    `yaml:"params" json:"params,omitempty"`
	Query       string     `yaml:"query" json:"query"`
	FollowUps   []FollowUp `yaml:"followUps" json:"followUps,omitempty"`
	// View is how the query opens: table (default), timeline or jobs.
	View string `yaml:"view" json:"view,omitempty"`
}

// Param is a typed {{placeholder}} in a Saved Query. When Field names a
// Canonical Field, the placeholder expands to a whole filter condition on
// that field instead of a bare literal.
type Param struct {
	Name     string   `yaml:"name" json:"name"`
	Label    string   `yaml:"label" json:"label,omitempty"`
	Type     string   `yaml:"type" json:"type,omitempty"`
	Field    string   `yaml:"field" json:"field,omitempty"`
	Values   []string `yaml:"values" json:"values,omitempty"`
	Default  string   `yaml:"default" json:"default,omitempty"`
	Required bool     `yaml:"required" json:"required,omitempty"`
}

// FollowUp is a declared Drill-down: clicking a value in column On opens
// Saved Query Query, binding row columns to its params.
type FollowUp struct {
	On    string `yaml:"on" json:"on"`
	Label string `yaml:"label" json:"label"`
	Query string `yaml:"query" json:"query"`
	// Bind maps target param name -> result column. Defaults to {On: On}.
	Bind map[string]string `yaml:"bind" json:"bind,omitempty"`
	// RequestSet collects the Requests behind the clicked row first and
	// restricts the target query to them (see docs/adr/0003).
	RequestSet bool `yaml:"requestSet" json:"requestSet,omitempty"`
}

var placeholderRE = regexp.MustCompile(`\{\{\s*([A-Za-z_][A-Za-z0-9_]*)\s*\}\}`)

// Placeholders returns the distinct placeholder names used in a query, in
// order of first appearance.
func Placeholders(query string) []string {
	seen := map[string]bool{}
	var names []string
	for _, m := range placeholderRE.FindAllStringSubmatch(query, -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			names = append(names, m[1])
		}
	}
	return names
}

// ReplacePlaceholders calls fn for each placeholder and substitutes its result.
func ReplacePlaceholders(query string, fn func(name string) string) string {
	return placeholderRE.ReplaceAllStringFunc(query, func(m string) string {
		return fn(placeholderRE.FindStringSubmatch(m)[1])
	})
}

// Source returns the Log Source with the given name.
func (c *Config) Source(name string) (LogSource, bool) {
	for _, s := range c.LogSources {
		if s.Name == name {
			return s, true
		}
	}
	return LogSource{}, false
}

// Query returns the Saved Query with the given ID.
func (c *Config) Query(id string) (SavedQuery, bool) {
	for _, q := range c.Queries {
		if q.ID == id {
			return q, true
		}
	}
	return SavedQuery{}, false
}

// SourceNames returns all Log Source names in declaration order.
func (c *Config) SourceNames() []string {
	names := make([]string, 0, len(c.LogSources))
	for _, s := range c.LogSources {
		names = append(names, s.Name)
	}
	return names
}
