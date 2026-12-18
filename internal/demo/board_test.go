package demo

import (
	"strconv"
	"testing"
	"time"

	"github.com/akyrey/plumb/internal/query"
)

func num(t *testing.T, row map[string]string, col string) float64 {
	t.Helper()
	v, err := strconv.ParseFloat(row[col], 64)
	if err != nil {
		t.Fatalf("%s = %q in %v", col, row[col], row)
	}
	return v
}

func TestExecuteSumsComparisons(t *testing.T) {
	recs := []Record{
		{Computed: map[string]any{"s": 200.0}},
		{Computed: map[string]any{"s": 404.0}},
		{Computed: map[string]any{"s": 503.0}},
		{Computed: map[string]any{}},
	}
	rows, err := Execute("stats count(*) as n, sum(s >= 400) as errors, sum(s >= 500) as server", recs, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := rows[0].vals; got["n"] != "4" || got["errors"] != "2" || got["server"] != "1" {
		t.Errorf("row = %v", got)
	}
}

// The demo makes the board worth looking at: Endpoints differ in latency,
// and some fail more often than the example thresholds allow.
func TestBoardIsMeaningfulInDemo(t *testing.T) {
	cfg, c, svc := setup(t)
	q, err := c.Board(query.Input{})
	if err != nil {
		t.Fatal(err)
	}
	res := run(t, svc, q)
	if len(res.Rows) != len(routes) {
		t.Fatalf("got %d Endpoints, want %d: %v", len(res.Rows), len(routes), res.Rows)
	}
	th := cfg.Board.Thresholds
	var failing, healthy, slow, fast int
	for _, row := range res.Rows {
		requests, errs, server := num(t, row, query.BoardRequests), num(t, row, query.BoardErrors), num(t, row, query.BoardServerErrors)
		if requests == 0 || errs < server {
			t.Errorf("inconsistent counts: %v", row)
		}
		if p50, p99 := num(t, row, query.BoardP50), num(t, row, query.BoardP99); p99 < p50 {
			t.Errorf("p99 < p50: %v", row)
		}
		if 100*server/requests > th.ServerErrorPercent {
			failing++
		} else {
			healthy++
		}
		if num(t, row, query.BoardP99) > th.P99Ms {
			slow++
		} else {
			fast++
		}
	}
	if failing == 0 || healthy == 0 || slow == 0 || fast == 0 {
		t.Errorf("want a mix: failing %d, healthy %d, slow %d, fast %d", failing, healthy, slow, fast)
	}

	trend, err := c.BoardTrend(query.Input{}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	tr := run(t, svc, trend)
	if len(tr.Rows) <= len(routes) || tr.Rows[0]["bin(1h)"] == "" {
		t.Errorf("trend rows = %v", tr.Rows[:min(2, len(tr.Rows))])
	}
}
