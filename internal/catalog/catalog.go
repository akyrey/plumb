// Package catalog discovers Apps and Environments from CloudWatch log group
// names using the team's logGroupPattern.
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

// Pattern matches log group names against a logGroupPattern.
type Pattern struct {
	re     *regexp.Regexp
	prefix string
}

// CompilePattern turns "/{env}/services/{app}" into a matcher.
func CompilePattern(pattern string) (Pattern, error) {
	var b strings.Builder
	b.WriteString("^")
	rest := pattern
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
		case "{env}":
			b.WriteString(`(?P<env>[^/]+)`)
		case "{app}":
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
	return Pattern{re: re, prefix: prefix}, nil
}

// Match extracts env and app from a log group name.
func (p Pattern) Match(name string) (env, app string, ok bool) {
	m := p.re.FindStringSubmatch(name)
	if m == nil {
		return "", "", false
	}
	return m[p.re.SubexpIndex("env")], m[p.re.SubexpIndex("app")], true
}

// Discover lists log groups and builds the Catalog.
func Discover(ctx context.Context, api Lister, cfg *config.Config) (Catalog, error) {
	pat, err := CompilePattern(cfg.LogGroupPattern)
	if err != nil {
		return Catalog{}, err
	}
	in := &cloudwatchlogs.DescribeLogGroupsInput{}
	if pat.prefix != "" && pat.prefix != "/" {
		in.LogGroupNamePrefix = aws.String(pat.prefix)
	}
	envs := map[string]*Environment{}
	pager := cloudwatchlogs.NewDescribeLogGroupsPaginator(api, in)
	for pager.HasMorePages() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return Catalog{}, fmt.Errorf("list log groups: %w", awsx.Classify(err))
		}
		for _, g := range page.LogGroups {
			addGroup(envs, pat, cfg, aws.ToString(g.LogGroupName), aws.ToString(g.LogGroupArn))
		}
	}
	return build(envs), nil
}

func addGroup(envs map[string]*Environment, pat Pattern, cfg *config.Config, name, arn string) {
	envName, appName, ok := pat.Match(name)
	if !ok {
		return
	}
	appCfg := cfg.Apps[appName]
	ov := cfg.Environments[envName]
	if appCfg.Hidden || ov.Hidden {
		return
	}
	env, ok := envs[envName]
	if !ok {
		env = &Environment{Name: envName, Label: orDefault(ov.Label, envName), Danger: ov.Danger, order: ov.Order}
		envs[envName] = env
	}
	env.Apps = append(env.Apps, App{Name: appName, Label: orDefault(appCfg.Label, appName), LogGroup: name, ARN: arn})
}

func build(envs map[string]*Environment) Catalog {
	out := make([]Environment, 0, len(envs))
	for _, e := range envs {
		sort.Slice(e.Apps, func(i, j int) bool { return e.Apps[i].Name < e.Apps[j].Name })
		out = append(out, *e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].order != out[j].order {
			return out[i].order < out[j].order
		}
		return out[i].Name < out[j].Name
	})
	return Catalog{Environments: out}
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
