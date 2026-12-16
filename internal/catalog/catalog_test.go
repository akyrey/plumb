package catalog

import (
	"context"
	"errors"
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
