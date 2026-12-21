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

// The demo has a noisy, failing Account and a quiet one, so profiles look
// different from one another (D55).
func TestAccountProfilesDifferInDemo(t *testing.T) {
	_, c, svc := setup(t)
	totals := func(account string) profileTotals {
		in := query.Input{Profile: "account", Filters: []fields.Filter{{Field: "account", Op: fields.OpEq, Values: []string{account}}}}
		q, err := c.Profile(in)
		if err != nil {
			t.Fatal(err)
		}
		out := profileTotals{counterparts: map[string]bool{}}
		for _, row := range run(t, svc, q).Rows {
			out.requests += num(t, row, query.BoardRequests)
			out.server += num(t, row, query.BoardServerErrors)
			out.counterparts[row["api_key"]] = true
		}
		return out
	}
	noisy, quiet := totals(NoisyAccount), totals(QuietAccount)
	if noisy.requests < 3*quiet.requests || quiet.requests == 0 {
		t.Errorf("requests: noisy %v, quiet %v", noisy.requests, quiet.requests)
	}
	if noisy.server/noisy.requests < 0.08 || quiet.server != 0 {
		t.Errorf("5xx: noisy %v/%v, quiet %v/%v", noisy.server, noisy.requests, quiet.server, quiet.requests)
	}
	if len(quiet.counterparts) != 1 || len(noisy.counterparts) < 3 {
		t.Errorf("API keys: noisy %v, quiet %v", noisy.counterparts, quiet.counterparts)
	}

	exc, err := c.ProfileExceptions(query.Input{Profile: "account", Filters: []fields.Filter{{Field: "account", Op: fields.OpEq, Values: []string{NoisyAccount}}}})
	if err != nil {
		t.Fatal(err)
	}
	rows := run(t, svc, exc).Rows
	if len(rows) == 0 || rows[0][query.LastSeenAlias] == "" || rows[0]["exception_class"] == "" {
		t.Errorf("exceptions = %v", rows)
	}
}
