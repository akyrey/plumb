package demo

import (
	"context"
	"testing"
	"time"

	"github.com/akyrey/plumb/internal/insights"
)

// runIn runs q over every App of env between from and to before now.
func runIn(t *testing.T, svc *insights.Service, q, env string, from, to time.Duration) insights.Result {
	t.Helper()
	groups := make([]string, 0, len(apps))
	for _, app := range apps {
		groups = append(groups, LogGroupName(env, app))
	}
	res, err := svc.Run(context.Background(), insights.Request{
		Query: q, LogGroups: groups, Start: now.Add(-from), End: now.Add(-to), Limit: insights.MaxLimit,
	})
	if err != nil {
		t.Fatalf("run %q: %v", q, err)
	}
	return res
}

func hasValue(rows []insights.Row, col, want string) bool {
	for _, r := range rows {
		if r[col] == want {
			return true
		}
	}
	return false
}

// Compare (DECISIONS D54) has something to find in the demo: production's
// last hour has an incident (a new exception and a new Message Pattern) that
// neither the hour before it nor staging has, and staging logs a pattern
// production never does.
func TestDemoDiffersForCompare(t *testing.T) {
	_, _, svc := setup(t)
	const byClass = "filter ispresent(context.exception.class) | stats count(*) as count by context.exception.class"
	const byPattern = "pattern message"
	tests := []struct {
		name, query, env, col, value string
		from, to                     time.Duration
		want                         bool
	}{
		{"exception in production's last hour", byClass, "production", "context.exception.class", incidentException, time.Hour, 0, true},
		{"no exception in production's hour before", byClass, "production", "context.exception.class", incidentException, 2 * time.Hour, time.Hour, false},
		{"no exception in staging", byClass, "staging", "context.exception.class", incidentException, time.Hour, 0, false},
		{"timeout pattern in production's last hour", byPattern, "production", colPattern, incidentPattern, time.Hour, 0, true},
		{"no timeout pattern the day before", byPattern, "production", colPattern, incidentPattern, 25 * time.Hour, 24 * time.Hour, false},
		{"feature flag pattern in staging", byPattern, "staging", colPattern, stagingPattern, time.Hour, 0, true},
		{"no feature flag pattern in production", byPattern, "production", colPattern, stagingPattern, time.Hour, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := runIn(t, svc, tt.query, tt.env, tt.from, tt.to)
			if got := hasValue(res.Rows, tt.col, tt.value); got != tt.want {
				t.Errorf("%s = %q present: %v, want %v (rows %v)", tt.col, tt.value, got, tt.want, res.Rows)
			}
		})
	}
}

// The incident makes the failing Endpoint's 5xx jump against the previous hour.
func TestDemoIncidentRaisesServerErrors(t *testing.T) {
	_, _, svc := setup(t)
	const q = `filter status >= 500 and route = "` + incidentRoute + `" | stats count(*) as errors`
	last := runIn(t, svc, q, "production", time.Hour, 0)
	before := runIn(t, svc, q, "production", 2*time.Hour, time.Hour)
	l, b := num(t, last.Rows[0], "errors"), 0.0
	if len(before.Rows) > 0 && before.Rows[0]["errors"] != "" {
		b = num(t, before.Rows[0], "errors")
	}
	if l < b+incidentRequests/2 {
		t.Errorf("5xx last hour %v, hour before %v: want a clear jump", l, b)
	}
}
