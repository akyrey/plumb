package query

import (
	"strings"
	"testing"
	"time"

	"github.com/akyrey/plumb/internal/config"
	"github.com/akyrey/plumb/internal/fields"
)

func accountInput() Input {
	return Input{
		Text:    "filter ignored",
		Profile: "account",
		Filters: []fields.Filter{{Field: "account", Op: fields.OpEq, Values: []string{"35"}}},
	}
}

func TestProfileQueryGroupsByEndpointAndCounterpart(t *testing.T) {
	c, _ := newCompiler(t)
	got, err := c.Profile(accountInput())
	if err != nil {
		t.Fatal(err)
	}
	want := `filter (ispresent(resourcePath) and ispresent(responseLatency))
| filter (accountId = 35 or accountId = "35")
| fields httpMethod as http_method, resourcePath as route, status as plumb_status, apiKeyId as api_key
| stats count(*) as requests, sum(plumb_status >= 400) as errors, sum(plumb_status >= 500) as server_errors by http_method, route, api_key
| sort requests desc`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestAPIKeyProfileGroupsByAccount(t *testing.T) {
	c, _ := newCompiler(t)
	got, err := c.Profile(Input{Profile: "api_key", Filters: []fields.Filter{{Field: "api_key", Op: fields.OpEq, Values: []string{"k3"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "| filter (apiKeyId = \"k3\")\n") || !strings.Contains(got, "accountId as account") || !strings.Contains(got, " by http_method, route, account\n") {
		t.Errorf("got\n%s", got)
	}
}

func TestProfileTrendQuery(t *testing.T) {
	c, _ := newCompiler(t)
	got, err := c.ProfileTrend(accountInput(), 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	want := `filter (ispresent(resourcePath) and ispresent(responseLatency))
| filter (accountId = 35 or accountId = "35")
| fields status as plumb_status
| stats count(*) as requests, sum(plumb_status >= 400) as errors, sum(plumb_status >= 500) as server_errors by bin(5m)`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestProfileExceptionsQuery(t *testing.T) {
	c, _ := newCompiler(t)
	got, err := c.ProfileExceptions(accountInput())
	if err != nil {
		t.Fatal(err)
	}
	want := `filter (logger like /^app\./)
| filter (account_id = 35 or account_id = "35")
| fields error.type as exception_class
| filter ispresent(exception_class)
| stats count(*) as count, max(@timestamp) as plumb_last_seen by exception_class
| sort count desc
| limit 20`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestProfileRejectsUnprofiledFieldsAndMissingValue(t *testing.T) {
	c, _ := newCompiler(t)
	tests := []struct {
		name string
		in   Input
		want string
	}{
		{"not a profile field", Input{Profile: "route", Filters: []fields.Filter{{Field: "route", Op: fields.OpEq, Values: []string{"x"}}}}, `no profile for "route"`},
		{"no value", Input{Profile: "account"}, "needs one Account"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := c.Profile(tt.in); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("want error containing %q, got %v", tt.want, err)
			}
		})
	}
}

func TestProfileExceptionsNeedsAnExceptionSource(t *testing.T) {
	cfg := &config.Config{
		LogSources: []config.LogSource{{Name: "gateway", Match: config.Match{Present: []string{"resourcePath"}}}},
		CanonicalFields: map[string]config.CanonicalField{
			"endpoint": {Type: config.TypeString, Paths: map[string]string{"gateway": "resourcePath"}},
			"status":   {Type: config.TypeInt, Paths: map[string]string{"gateway": "status"}},
			"account":  {Type: config.TypeInt, Paths: map[string]string{"gateway": "accountId"}},
		},
		Profiles: &config.Profiles{Source: "gateway", Fields: []string{"account"}},
	}
	c := NewCompiler(cfg)
	if _, err := c.Profile(accountInput()); err != nil {
		t.Fatalf("Profile: %v", err)
	}
	if _, err := c.ProfileExceptions(accountInput()); err == nil || !strings.Contains(err.Error(), "exception_class") {
		t.Errorf("want an exception_class error, got %v", err)
	}
}
