package catalog

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"
	"github.com/aws/smithy-go"

	"github.com/akyrey/plumb/internal/awsx"
	"github.com/akyrey/plumb/internal/config"
)

type fakeLister struct {
	pages     [][]string
	err       error
	gotPrefix string
}

func (f *fakeLister) DescribeLogGroups(_ context.Context, in *cloudwatchlogs.DescribeLogGroupsInput, _ ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.DescribeLogGroupsOutput, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.gotPrefix = aws.ToString(in.LogGroupNamePrefix)
	page := 0
	if in.NextToken != nil {
		page = 1
	}
	out := &cloudwatchlogs.DescribeLogGroupsOutput{}
	for _, n := range f.pages[page] {
		out.LogGroups = append(out.LogGroups, types.LogGroup{LogGroupName: aws.String(n), LogGroupArn: aws.String("arn:" + n)})
	}
	if page == 0 && len(f.pages) > 1 {
		out.NextToken = aws.String("next")
	}
	return out, nil
}

func testCfg() *config.Config {
	return &config.Config{
		LogGroupPattern: "/{env}/services/{app}",
		Apps:            map[string]config.AppOverride{"orders-api": {Label: "Orders API"}, "secret": {Hidden: true}},
		Environments: map[string]config.EnvironmentOverride{
			"staging":    {Order: 1},
			"production": {Order: 2, Danger: true, Label: "Production"},
			"sandbox":    {Hidden: true},
		},
	}
}

func TestDiscover(t *testing.T) {
	f := &fakeLister{pages: [][]string{
		{"/production/services/orders-api", "/production/services/payments-api", "/aws/lambda/x"},
		{"/staging/services/auth-api", "/staging/services/secret", "/staging/services/a/b", "/sandbox/services/orders-api"},
	}}
	cat, err := Discover(context.Background(), f, testCfg())
	if err != nil {
		t.Fatal(err)
	}
	if f.gotPrefix != "/" && f.gotPrefix != "" {
		t.Errorf("prefix = %q", f.gotPrefix)
	}
	if len(cat.Environments) != 2 || cat.Environments[0].Name != "staging" {
		t.Fatalf("envs (hidden sandbox must be left out) = %+v", cat.Environments)
	}
	prod := cat.Environments[1]
	if !prod.Danger || prod.Label != "Production" || len(prod.Apps) != 2 || prod.Apps[0].Label != "Orders API" {
		t.Errorf("prod = %+v", prod)
	}
	if len(cat.Environments[0].Apps) != 1 {
		t.Errorf("hidden app or nested path leaked: %+v", cat.Environments[0].Apps)
	}

	apps, err := cat.Resolve("production", []string{"payments-api"})
	if err != nil || apps[0].ARN != "arn:/production/services/payments-api" {
		t.Errorf("Resolve = %+v, %v", apps, err)
	}
	if all, _ := cat.Resolve("production", nil); len(all) != 2 {
		t.Errorf("Resolve all = %d", len(all))
	}
	if _, err := cat.Resolve("production", []string{"nope"}); err == nil {
		t.Error("unknown app should fail")
	}
	if _, err := cat.Resolve("qa", nil); err == nil {
		t.Error("unknown env should fail")
	}
}

func TestDiscoverCredentialError(t *testing.T) {
	f := &fakeLister{err: &smithy.GenericAPIError{Code: "ExpiredTokenException"}}
	_, err := Discover(context.Background(), f, testCfg())
	if !errors.Is(err, awsx.ErrCredentials) {
		t.Fatalf("want credentials error, got %v", err)
	}
}

func TestCompilePattern(t *testing.T) {
	p, err := CompilePattern("/aws/ecs/{app}-{env}")
	if err != nil {
		t.Fatal(err)
	}
	env, app, ok := p.Match("/aws/ecs/orders-api-production")
	if !ok || env != "production" || app != "orders-api" {
		t.Errorf("Match = %q %q %v", env, app, ok)
	}
	if p.prefix != "/aws/ecs/" {
		t.Errorf("prefix = %q", p.prefix)
	}
	for _, bad := range []string{"/{env}/{nope}", "/{env"} {
		if _, err := CompilePattern(bad); err == nil {
			t.Errorf("CompilePattern(%q) should fail", bad)
		}
	}
}

// prefixLister answers DescribeLogGroups from a flat list, filtered by prefix.
type prefixLister struct {
	groups      []string
	gotPrefixes []string
}

func (f *prefixLister) DescribeLogGroups(_ context.Context, in *cloudwatchlogs.DescribeLogGroupsInput, _ ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.DescribeLogGroupsOutput, error) {
	prefix := aws.ToString(in.LogGroupNamePrefix)
	f.gotPrefixes = append(f.gotPrefixes, prefix)
	out := &cloudwatchlogs.DescribeLogGroupsOutput{}
	for _, n := range f.groups {
		if strings.HasPrefix(n, prefix) {
			out.LogGroups = append(out.LogGroups, types.LogGroup{LogGroupName: aws.String(n), LogGroupArn: aws.String("arn:" + n)})
		}
	}
	return out, nil
}

func appsOf(e Environment) map[string]string {
	out := map[string]string{}
	for _, a := range e.Apps {
		out[a.Name] = a.LogGroup
	}
	return out
}

func TestDiscoverSeveralPatterns(t *testing.T) {
	f := &prefixLister{groups: []string{
		"/production/usvcs/orders", "/staging/usvcs/orders",
		"/production/workers/orders", // renamed by its pattern: kept apart from the usvc
		"/production/jobs/billing",
		"/global/gateway", "/global/secret",
		"/other/thing",
	}}
	cfg := testCfg()
	cfg.LogGroupPattern = ""
	cfg.LogGroupPatterns = []config.LogGroupPattern{
		{Pattern: "/{env}/usvcs/{app}"},
		{Pattern: "/{env}/workers/{app}", App: "{app}-worker"},
		{Pattern: "/{env}/jobs/{app}"},
		{Pattern: "/global/{app}"},
	}
	cat, err := Discover(context.Background(), f, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.gotPrefixes) != 1 || f.gotPrefixes[0] != "" {
		t.Errorf("a pattern starting with {env} lists every log group, once: prefixes = %q", f.gotPrefixes)
	}
	if len(cat.Environments) != 2 {
		t.Fatalf("envs = %+v", cat.Environments)
	}
	staging, prod := appsOf(cat.Environments[0]), appsOf(cat.Environments[1])
	wantProd := map[string]string{
		"orders": "/production/usvcs/orders", "orders-worker": "/production/workers/orders",
		"billing": "/production/jobs/billing", "gateway": "/global/gateway",
	}
	if !reflect.DeepEqual(prod, wantProd) {
		t.Errorf("production apps = %v", prod)
	}
	wantStaging := map[string]string{"orders": "/staging/usvcs/orders", "gateway": "/global/gateway"}
	if !reflect.DeepEqual(staging, wantStaging) {
		t.Errorf("staging apps (the shared gateway joins every Environment) = %v", staging)
	}
	if len(cat.Warnings) != 0 {
		t.Errorf("warnings = %v", cat.Warnings)
	}
}

func TestDiscoverKeepsFirstAppOnNameClash(t *testing.T) {
	f := &prefixLister{groups: []string{"/production/usvcs/orders", "/production/workers/orders", "/global/orders"}}
	cfg := &config.Config{LogGroupPatterns: []config.LogGroupPattern{
		{Pattern: "/{env}/usvcs/{app}"},
		{Pattern: "/{env}/workers/{app}"},
		{Pattern: "/global/{app}"},
	}}
	cat, err := Discover(context.Background(), f, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got := appsOf(cat.Environments[0]); !reflect.DeepEqual(got, map[string]string{"orders": "/production/usvcs/orders"}) {
		t.Errorf("apps = %v", got)
	}
	if len(cat.Warnings) != 2 || !strings.Contains(cat.Warnings[0], "/production/workers/orders") || !strings.Contains(cat.Warnings[0], "Set app") {
		t.Errorf("warnings = %v", cat.Warnings)
	}
}

func TestDiscoverListsEachPrefixOnce(t *testing.T) {
	f := &prefixLister{groups: []string{"/svc/a/x", "/svc/b/y", "/global/z"}}
	cfg := &config.Config{LogGroupPatterns: []config.LogGroupPattern{
		{Pattern: "/svc/{env}/{app}"},
		{Pattern: "/svc/{env}/extra/{app}"},
		{Pattern: "/global/{app}"},
	}}
	cat, err := Discover(context.Background(), f, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/global/", "/svc/"}; !reflect.DeepEqual(f.gotPrefixes, want) {
		t.Errorf("prefixes = %q, want %q", f.gotPrefixes, want)
	}
	if len(cat.Environments) != 2 || len(cat.Environments[0].Apps) != 2 {
		t.Errorf("envs = %+v", cat.Environments)
	}
}

func TestCompilePatternWithoutEnv(t *testing.T) {
	p, err := CompilePattern("/global/{app}")
	if err != nil {
		t.Fatal(err)
	}
	env, app, ok := p.Match("/global/gateway")
	if !ok || env != "" || app != "gateway" {
		t.Errorf("Match = %q %q %v", env, app, ok)
	}
}
