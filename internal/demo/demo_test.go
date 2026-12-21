package demo

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"

	"github.com/akyrey/plumb/internal/config"
	"github.com/akyrey/plumb/internal/fields"
	"github.com/akyrey/plumb/internal/insights"
	"github.com/akyrey/plumb/internal/livetail"
	"github.com/akyrey/plumb/internal/query"
)

var now = time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

func setup(t *testing.T) (*config.Config, *query.Compiler, *insights.Service) {
	t.Helper()
	cfg, err := config.Load("../../examples/team-config")
	if err != nil {
		t.Fatal(err)
	}
	b := NewBackend(now, 2)
	return cfg, query.NewCompiler(cfg), insights.NewService(b, fields.NewClassifier(cfg), insights.WithPolling(time.Millisecond, time.Millisecond))
}

func run(t *testing.T, svc *insights.Service, q string) insights.Result {
	t.Helper()
	res, err := svc.Run(context.Background(), insights.Request{
		Query:     q,
		LogGroups: []string{LogGroupName("production", "orders-api"), LogGroupName("production", "payments-api")},
		Start:     now.Add(-24 * time.Hour), End: now, Limit: insights.MaxLimit,
	})
	if err != nil {
		t.Fatalf("run %q: %v", q, err)
	}
	return res
}

// Every example Saved Query compiles and runs on the demo engine.
func TestExampleQueriesRun(t *testing.T) {
	cfg, c, svc := setup(t)
	values := map[string]string{"request": "01M9X", "account": "35", "level": "error"}
	for _, q := range cfg.Queries {
		t.Run(q.ID, func(t *testing.T) {
			text, err := c.Compile(query.Input{Text: q.Query, Params: q.Params, ParamValues: values, Sources: q.Sources})
			if err != nil {
				t.Fatal(err)
			}
			run(t, svc, text)
		})
	}
}

func TestDrillDownFlow(t *testing.T) {
	cfg, c, svc := setup(t)
	errs, _ := cfg.Query("server-errors-by-endpoint")
	in := query.Input{Text: errs.Query, Sources: errs.Sources}
	q, _ := c.Compile(in)
	res := run(t, svc, q)
	if len(res.Rows) == 0 || res.Rows[0]["errors"] == "" || res.Rows[0]["resourcePath"] == "" {
		t.Fatalf("no grouped errors: %+v", res.Rows)
	}

	// Request Set for the top endpoint.
	in.Filters = []fields.Filter{{Field: "route", Op: fields.OpEq, Values: []string{res.Rows[0]["resourcePath"]}}}
	rsq, err := c.RequestSet(in, "request_id")
	if err != nil {
		t.Fatal(err)
	}
	set := run(t, svc, rsq)
	if len(set.Rows) == 0 {
		t.Fatalf("empty request set for %s", rsq)
	}
	ids := []string{}
	for _, r := range set.Rows {
		ids = append(ids, r[query.RequestIDAlias])
	}

	// Logs of those Requests come from every Log Source.
	logs, _ := cfg.Query("request-set-logs")
	lq, _ := c.Compile(query.Input{Text: logs.Query, Filters: []fields.Filter{{Field: "request_id", Op: fields.OpIn, Values: ids}}})
	entries := run(t, svc, lq)
	seen := map[string]bool{}
	for _, r := range entries.Rows {
		seen[r[insights.FieldSource]] = true
	}
	for _, src := range []string{"access", "gateway", "application"} {
		if !seen[src] {
			t.Errorf("no %s entries in request set logs (seen %v)", src, seen)
		}
	}

	// Histogram buckets.
	h, _ := c.Histogram(in, 30*time.Minute)
	hist := run(t, svc, h)
	if len(hist.Rows) == 0 || hist.Rows[0]["bin(30m)"] == "" {
		t.Errorf("histogram rows = %+v", hist.Rows[:min(2, len(hist.Rows))])
	}
}

func TestExpr(t *testing.T) {
	rec := Record{JSON: fields.ParseMessage(`{"a":{"b":[{"c":"x-1"}]},"n":"35","s":500,"k":"WEB"}`)}
	tests := map[string]bool{
		`(a.b.0.c = "x-1")`:             true,
		"`a.b.0.c` = \"x-1\"":           true,
		`n = 35 or n = "35"`:            true,
		`s >= 500 and not (k = "TASK")`: true,
		`k in ["TASK", "CLI"]`:          false,
		`a.b.0.c like /^x-\d$/`:         true,
		`ispresent(missing)`:            false,
		`ispresent(k) and s < 400`:      false,
		`a.b.0.c not like /^y/`:         true,
		`missing != "x"`:                false,
	}
	for e, want := range tests {
		expr, err := ParseExpr(e)
		if err != nil {
			t.Errorf("%s: %v", e, err)
			continue
		}
		if got := expr(rec); got != want {
			t.Errorf("%s = %v, want %v", e, got, want)
		}
	}
	for _, bad := range []string{`a =`, `(a = 1`, `"unterminated`, `a = 1 )`} {
		if _, err := ParseExpr(bad); err == nil {
			t.Errorf("%s should fail", bad)
		}
	}
}

func TestBackendAPIs(t *testing.T) {
	b := NewBackend(now, 1)
	out, _ := b.DescribeLogGroups(context.Background(), &cloudwatchlogs.DescribeLogGroupsInput{LogGroupNamePrefix: aws.String("/production/")})
	if len(out.LogGroups) != 3 {
		t.Errorf("groups = %d", len(out.LogGroups))
	}
	if _, err := b.StartQuery(context.Background(), &cloudwatchlogs.StartQueryInput{QueryString: aws.String("unknowncmd x")}); err == nil {
		t.Error("unsupported command should fail")
	}
	id, _ := b.GetCallerIdentity(context.Background(), nil)
	if aws.ToString(id.Account) != Account {
		t.Error("identity")
	}
	if _, err := b.GetQueryResults(context.Background(), &cloudwatchlogs.GetQueryResultsInput{QueryId: aws.String("nope")}); err == nil {
		t.Error("unknown query should fail")
	}
	b.StopQuery(context.Background(), &cloudwatchlogs.StopQueryInput{QueryId: aws.String("x")})
}

func TestTail(t *testing.T) {
	b := NewBackend(now, 1)
	b.TailEvery = time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	got := 0
	err := b.Tail(ctx, []string{arnPrefix + LogGroupName("staging", "auth-api")}, "", func(batch livetail.Batch) {
		got += len(batch.Events)
		if !strings.HasPrefix(batch.Events[0].LogGroup, arnPrefix) {
			t.Errorf("log group = %s", batch.Events[0].LogGroup)
		}
		cancel()
	})
	if err != nil || got == 0 {
		t.Errorf("tail: %v, %d events", err, got)
	}
	if err := b.Tail(context.Background(), nil, "", nil); err == nil {
		t.Error("no groups should fail")
	}
}
