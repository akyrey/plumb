package awsx

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/sts"

	"github.com/akyrey/plumb/internal/config"
	"github.com/akyrey/plumb/internal/keychain"
)

func testConnection(t *testing.T) (*Connection, *fakeOIDC) {
	t.Helper()
	oidc := &fakeOIDC{}
	c := &Connection{newSession: func(s config.SSO) *Session {
		return newSession(s, oidc, &fakePortal{}, keychain.NewMemory())
	}}
	return c, oidc
}

func TestConnectionNotConfigured(t *testing.T) {
	c, _ := testConnection(t)
	ctx := context.Background()
	calls := map[string]error{}
	_, calls["describe"] = c.DescribeLogGroups(ctx, &cloudwatchlogs.DescribeLogGroupsInput{})
	_, calls["start"] = c.StartQuery(ctx, &cloudwatchlogs.StartQueryInput{})
	_, calls["results"] = c.GetQueryResults(ctx, &cloudwatchlogs.GetQueryResultsInput{})
	_, calls["stop"] = c.StopQuery(ctx, &cloudwatchlogs.StopQueryInput{})
	_, calls["tail"] = c.StartLiveTail(ctx, &cloudwatchlogs.StartLiveTailInput{})
	_, calls["identity"] = c.GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	_, calls["login"] = c.BeginLogin(ctx)
	calls["logout"] = c.Logout(ctx)
	for name, err := range calls {
		if !errors.Is(err, ErrNotConfigured) {
			t.Errorf("%s: want ErrNotConfigured, got %v", name, err)
		}
	}
	if st := c.LoginStatus(); st.State != LoginIdle {
		t.Errorf("LoginStatus = %+v, want idle", st)
	}
	if c.Region() != "" {
		t.Errorf("Region = %q, want empty", c.Region())
	}
}

func TestConnectionConfigure(t *testing.T) {
	c, oidc := testConnection(t)
	if err := c.Configure(Settings{SSO: testSSO}); err != nil {
		t.Fatal(err)
	}
	if c.Region() != "eu-west-1" || c.Settings().SSO != testSSO {
		t.Errorf("region %q settings %+v", c.Region(), c.Settings())
	}
	st, err := c.BeginLogin(context.Background())
	if err != nil || st.State != LoginPending {
		t.Fatalf("BeginLogin: %+v %v", st, err)
	}
	if got := strings.Join(oidc.calls, ","); !strings.Contains(got, "start "+testSSO.StartURL) {
		t.Errorf("calls = %s", got)
	}

	other := testSSO
	other.StartURL = "https://other.awsapps.com/start"
	if err := c.Configure(Settings{SSO: other, Region: "us-east-1"}); err != nil {
		t.Fatal(err)
	}
	if c.Region() != "us-east-1" {
		t.Errorf("Region = %q, want the explicit logs region", c.Region())
	}
	if st := c.LoginStatus(); st.State != LoginIdle {
		t.Errorf("switching should drop the pending sign-in, got %+v", st)
	}

	c.Reset()
	if _, err := c.GetCallerIdentity(context.Background(), &sts.GetCallerIdentityInput{}); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("after Reset: %v", err)
	}
}

func TestConnectionConfigureRejectsInvalid(t *testing.T) {
	c, _ := testConnection(t)
	tests := []struct {
		name string
		s    Settings
		want string
	}{
		{"empty", Settings{}, "startUrl"},
		{"http url", Settings{SSO: config.SSO{StartURL: "http://x", Region: "eu-west-1", AccountID: "123456789012", RoleName: "R"}}, "startUrl"},
		{"bad account", Settings{SSO: config.SSO{StartURL: "https://x.awsapps.com/start", Region: "eu-west-1", AccountID: "1", RoleName: "R"}}, "accountId"},
		{"bad logs region", Settings{SSO: testSSO, Region: "moon"}, "region \"moon\""},
	}
	for _, tt := range tests {
		err := c.Configure(tt.s)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: want error containing %q, got %v", tt.name, tt.want, err)
		}
	}
	if !c.Settings().IsEmpty() {
		t.Error("an invalid Configure must not change the settings")
	}
}

func TestTeamSettings(t *testing.T) {
	cfg := &config.Config{Region: "eu-south-1", SSO: testSSO}
	if s := TeamSettings(cfg, ""); s.Region != "eu-south-1" || s.LogsRegion() != "eu-south-1" {
		t.Errorf("config region: %+v", s)
	}
	if s := TeamSettings(cfg, "us-east-1"); s.Region != "us-east-1" {
		t.Errorf("flag region: %+v", s)
	}
	if s := TeamSettings(&config.Config{SSO: testSSO}, ""); s.LogsRegion() != "eu-west-1" {
		t.Errorf("falls back to the SSO region: %q", s.LogsRegion())
	}
}
