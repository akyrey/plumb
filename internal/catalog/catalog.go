// Package catalog discovers Apps and Environments from CloudWatch log group
// names using the team's log group patterns.
package catalog

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"

	"github.com/akyrey/plumb/internal/awsx"
	"github.com/akyrey/plumb/internal/config"
)

// Lister is the subset of the CloudWatch Logs client used for discovery.
type Lister interface {
	DescribeLogGroups(ctx context.Context, in *cloudwatchlogs.DescribeLogGroupsInput, optFns ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.DescribeLogGroupsOutput, error)
}

// App is one App deployed in one Environment.
type App struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	LogGroup string `json:"logGroup"`
	ARN      string `json:"arn"`
}

// Environment groups the Apps deployed in one stage.
type Environment struct {
	Name   string `json:"name"`
	Label  string `json:"label"`
	Danger bool   `json:"danger"`
	Apps   []App  `json:"apps"`
	order  int
}

// Catalog is the discovered set of Environments, in display order.
type Catalog struct {
	Environments []Environment `json:"environments"`
	// Warnings lists log groups left out because another log group, found
	// by an earlier pattern, already gave its App name in that Environment.
	Warnings []string `json:"warnings,omitempty"`
}

// Environment returns the named Environment.
func (c Catalog) Environment(name string) (Environment, bool) {
	for _, e := range c.Environments {
		if e.Name == name {
			return e, true
		}
	}
	return Environment{}, false
}

// Resolve returns the log groups of the given Apps in an Environment. An
// empty apps list means all Apps of the Environment.
func (c Catalog) Resolve(env string, apps []string) ([]App, error) {
	e, ok := c.Environment(env)
	if !ok {
		return nil, fmt.Errorf("unknown Environment %q", env)
	}
	if len(apps) == 0 {
		return e.Apps, nil
	}
	byName := make(map[string]App, len(e.Apps))
	for _, a := range e.Apps {
		byName[a.Name] = a
	}
	out := make([]App, 0, len(apps))
	for _, name := range apps {
		a, ok := byName[name]
		if !ok {
			return nil, fmt.Errorf("App %q has no log group in %s", name, env)
		}
		out = append(out, a)
	}
	return out, nil
}

// Pattern matches log group names against a log group pattern.
type Pattern struct {
	re     *regexp.Regexp
	prefix string
	hasEnv bool
}

// CompilePattern turns "/{env}/services/{app}" into a matcher. {env} may be
// left out, for log groups shared by every Environment.
func CompilePattern(pattern string) (Pattern, error) {
	var b strings.Builder
	b.WriteString("^")
	rest := pattern
	hasEnv := false
	for rest != "" {
		i := strings.IndexByte(rest, '{')
		if i < 0 {
			b.WriteString(regexp.QuoteMeta(rest))
			break
		}
		b.WriteString(regexp.QuoteMeta(rest[:i]))
		j := strings.IndexByte(rest[i:], '}')
		if j < 0 {
			return Pattern{}, fmt.Errorf("unclosed placeholder in %q", pattern)
		}
		switch rest[i : i+j+1] {
		case config.EnvPlaceholder:
			b.WriteString(`(?P<env>[^/]+)`)
			hasEnv = true
		case config.AppPlaceholder:
			b.WriteString(`(?P<app>[^/]+)`)
		default:
			return Pattern{}, fmt.Errorf("unknown placeholder %s in %q", rest[i:i+j+1], pattern)
		}
		rest = rest[i+j+1:]
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return Pattern{}, fmt.Errorf("compile pattern %q: %w", pattern, err)
	}
	prefix, _, _ := strings.Cut(pattern, "{")
	return Pattern{re: re, prefix: prefix, hasEnv: hasEnv}, nil
}

// Match extracts env and app from a log group name. env is empty for a
// pattern without {env}.
func (p Pattern) Match(name string) (env, app string, ok bool) {
	m := p.re.FindStringSubmatch(name)
	if m == nil {
		return "", "", false
	}
	if p.hasEnv {
		env = m[p.re.SubexpIndex("env")]
	}
	return env, m[p.re.SubexpIndex("app")], true
}

// matcher is one compiled pattern of the team config.
type matcher struct {
	Pattern
	cfg config.LogGroupPattern
}

// group is one log group returned by CloudWatch.
type group struct{ name, arn string }

// Discover lists log groups and builds the Catalog.
func Discover(ctx context.Context, api Lister, cfg *config.Config) (Catalog, error) {
	matchers, err := compileAll(cfg.Patterns())
	if err != nil {
		return Catalog{}, err
	}
	groups, err := listGroups(ctx, api, prefixes(matchers))
	if err != nil {
		return Catalog{}, err
	}
	d := newDiscovery(cfg)
	var shared []found
	for _, g := range groups {
		f, ok := match(matchers, g)
		if !ok {
			continue
		}
		if f.env == "" {
			shared = append(shared, f)
			continue
		}
		d.add(f)
	}
	// Shared log groups join every Environment the other patterns found.
	for _, f := range shared {
		for _, env := range d.order {
			d.add(found{group: f.group, env: env, app: f.app, pattern: f.pattern})
		}
	}
	return d.build(), nil
}

func compileAll(pats []config.LogGroupPattern) ([]matcher, error) {
	out := make([]matcher, 0, len(pats))
	for _, p := range pats {
		c, err := CompilePattern(p.Pattern)
		if err != nil {
			return nil, err
		}
		out = append(out, matcher{Pattern: c, cfg: p})
	}
	return out, nil
}

// prefixes returns the log group name prefixes to list: one per pattern,
// leaving out those another one covers. No prefix at all ("") lists every
// log group, when a pattern starts with a placeholder or is just "/".
func prefixes(matchers []matcher) []string {
	var all []string
	for _, m := range matchers {
		p := m.prefix
		if p == "/" {
			p = ""
		}
		all = append(all, p)
	}
	sort.Strings(all) // a prefix sorts before the prefixes it covers
	var out []string
	for _, p := range all {
		if len(out) > 0 && strings.HasPrefix(p, out[len(out)-1]) {
			continue
		}
		out = append(out, p)
	}
	return out
}

func listGroups(ctx context.Context, api Lister, prefixes []string) ([]group, error) {
	var out []group
	for _, prefix := range prefixes {
		in := &cloudwatchlogs.DescribeLogGroupsInput{}
		if prefix != "" {
			in.LogGroupNamePrefix = aws.String(prefix)
		}
		pager := cloudwatchlogs.NewDescribeLogGroupsPaginator(api, in)
		for pager.HasMorePages() {
			page, err := pager.NextPage(ctx)
			if err != nil {
				return nil, fmt.Errorf("list log groups: %w", awsx.Classify(err))
			}
			for _, g := range page.LogGroups {
				out = append(out, group{name: aws.ToString(g.LogGroupName), arn: aws.ToString(g.LogGroupArn)})
			}
		}
	}
	return out, nil
}

// found is a log group matched by a pattern: the App it belongs to, in one
// Environment ("" for a shared group, until it is added to each).
type found struct {
	group
	env, app string
	pattern  string
}

// match returns what the first pattern that matches g says about it.
func match(matchers []matcher, g group) (found, bool) {
	for _, m := range matchers {
		env, raw, ok := m.Match(g.name)
		if ok {
			return found{group: g, env: env, app: m.cfg.AppName(raw), pattern: m.cfg.Pattern}, true
		}
	}
	return found{}, false
}

// discovery collects the Environments and Apps while log groups are matched.
type discovery struct {
	cfg      *config.Config
	envs     map[string]*Environment
	order    []string
	owners   map[string]found // env + "\x00" + app -> the log group that gave the name
	warnings []string
}

func newDiscovery(cfg *config.Config) *discovery {
	return &discovery{cfg: cfg, envs: map[string]*Environment{}, owners: map[string]found{}}
}

func (d *discovery) add(f found) {
	appCfg := d.cfg.Apps[f.app]
	ov := d.cfg.Environments[f.env]
	if appCfg.Hidden || ov.Hidden {
		return
	}
	key := f.env + "\x00" + f.app
	if owner, taken := d.owners[key]; taken {
		if owner.name != f.name {
			d.warnings = append(d.warnings, fmt.Sprintf(
				"%s: log group %s (pattern %q) left out: App %q is already %s (pattern %q). Set app on one of the patterns, e.g. \"{app}-worker\", to keep both.",
				f.env, f.name, f.pattern, f.app, owner.name, owner.pattern))
		}
		return
	}
	d.owners[key] = f
	env, ok := d.envs[f.env]
	if !ok {
		env = &Environment{Name: f.env, Label: orDefault(ov.Label, f.env), Danger: ov.Danger, order: ov.Order}
		d.envs[f.env] = env
		d.order = append(d.order, f.env)
	}
	env.Apps = append(env.Apps, App{Name: f.app, Label: orDefault(appCfg.Label, f.app), LogGroup: f.name, ARN: f.arn})
}

func (d *discovery) build() Catalog {
	out := make([]Environment, 0, len(d.envs))
	for _, e := range d.envs {
		sort.Slice(e.Apps, func(i, j int) bool { return e.Apps[i].Name < e.Apps[j].Name })
		out = append(out, *e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].order != out[j].order {
			return out[i].order < out[j].order
		}
		return out[i].Name < out[j].Name
	})
	return Catalog{Environments: out, Warnings: d.warnings}
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
