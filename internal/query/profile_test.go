package query

import (
	"strings"
	"testing"
	"time"

	"github.com/akyrey/plumb/internal/config"
	"github.com/akyrey/plumb/internal/fields"
)

func tenantInput() Input {
	return Input{
		Text:    "filter ignored",
		Profile: "tenant",
		Filters: []fields.Filter{{Field: "tenant", Op: fields.OpEq, Values: []string{"35"}}},
	}
}

func TestProfileQueryGroupsByEndpointAndCounterpart(t *testing.T) {
	c, _ := newCompiler(t)
	got, err := c.Profile(tenantInput())
	if err != nil {
		t.Fatal(err)
	}
	want := `filter (type = "api_usage")
| filter (TenantId = 35 or TenantId = "35")
| fields method as http_method, status as plumb_status, ClientId as integrator
| stats count(*) as requests, sum(plumb_status >= 400) as errors, sum(plumb_status >= 500) as server_errors by http_method, route, integrator
| sort requests desc`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestIntegratorProfileGroupsByTenant(t *testing.T) {
	c, _ := newCompiler(t)
	got, err := c.Profile(Input{Profile: "integrator", Filters: []fields.Filter{{Field: "integrator", Op: fields.OpEq, Values: []string{"c3"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "| filter (ClientId = \"c3\")\n") || !strings.Contains(got, "TenantId as tenant") || !strings.Contains(got, " by http_method, route, tenant\n") {
		t.Errorf("got\n%s", got)
	}
}

func TestProfileTrendQuery(t *testing.T) {
	c, _ := newCompiler(t)
	got, err := c.ProfileTrend(tenantInput(), 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	want := `filter (type = "api_usage")
| filter (TenantId = 35 or TenantId = "35")
| fields status as plumb_status
| stats count(*) as requests, sum(plumb_status >= 400) as errors, sum(plumb_status >= 500) as server_errors by bin(5m)`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestProfileExceptionsQuery(t *testing.T) {
	c, _ := newCompiler(t)
	got, err := c.ProfileExceptions(tenantInput())
	if err != nil {
		t.Fatal(err)
	}
	want := `filter (ispresent(level_name) and ispresent(channel))
| filter (extra.tenantId = 35 or extra.tenantId = "35")
| fields context.exception.class as exception_class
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
		{"no value", Input{Profile: "tenant"}, "needs one Tenant"},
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
		LogSources: []config.LogSource{{Name: "usage", Match: config.Match{Equals: map[string]string{"type": "api_usage"}}}},
		CanonicalFields: map[string]config.CanonicalField{
			"endpoint": {Type: config.TypeString, Paths: map[string]string{"usage": "route"}},
			"status":   {Type: config.TypeInt, Paths: map[string]string{"usage": "status"}},
			"tenant":   {Type: config.TypeInt, Paths: map[string]string{"usage": "TenantId"}},
		},
		Profiles: &config.Profiles{Source: "usage"},
	}
	c := NewCompiler(cfg)
	if _, err := c.Profile(tenantInput()); err != nil {
		t.Fatalf("Profile: %v", err)
	}
	if _, err := c.ProfileExceptions(tenantInput()); err == nil || !strings.Contains(err.Error(), "exception_class") {
		t.Errorf("want an exception_class error, got %v", err)
	}
}
