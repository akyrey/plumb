package demo

import (
	"testing"

	"github.com/akyrey/plumb/internal/fields"
	"github.com/akyrey/plumb/internal/query"
)

type profileTotals struct {
	requests, server float64
	counterparts     map[string]bool
}

// The demo has a noisy, failing Tenant and a quiet one, so profiles look
// different from one another (D55).
func TestTenantProfilesDifferInDemo(t *testing.T) {
	_, c, svc := setup(t)
	totals := func(tenant string) profileTotals {
		in := query.Input{Profile: "tenant", Filters: []fields.Filter{{Field: "tenant", Op: fields.OpEq, Values: []string{tenant}}}}
		q, err := c.Profile(in)
		if err != nil {
			t.Fatal(err)
		}
		out := profileTotals{counterparts: map[string]bool{}}
		for _, row := range run(t, svc, q).Rows {
			out.requests += num(t, row, query.BoardRequests)
			out.server += num(t, row, query.BoardServerErrors)
			out.counterparts[row["integrator"]] = true
		}
		return out
	}
	noisy, quiet := totals(NoisyTenant), totals(QuietTenant)
	if noisy.requests < 3*quiet.requests || quiet.requests == 0 {
		t.Errorf("requests: noisy %v, quiet %v", noisy.requests, quiet.requests)
	}
	if noisy.server/noisy.requests < 0.08 || quiet.server != 0 {
		t.Errorf("5xx: noisy %v/%v, quiet %v/%v", noisy.server, noisy.requests, quiet.server, quiet.requests)
	}
	if len(quiet.counterparts) != 1 || len(noisy.counterparts) < 3 {
		t.Errorf("integrators: noisy %v, quiet %v", noisy.counterparts, quiet.counterparts)
	}

	exc, err := c.ProfileExceptions(query.Input{Profile: "tenant", Filters: []fields.Filter{{Field: "tenant", Op: fields.OpEq, Values: []string{NoisyTenant}}}})
	if err != nil {
		t.Fatal(err)
	}
	rows := run(t, svc, exc).Rows
	if len(rows) == 0 || rows[0][query.LastSeenAlias] == "" || rows[0]["exception_class"] == "" {
		t.Errorf("exceptions = %v", rows)
	}
}
