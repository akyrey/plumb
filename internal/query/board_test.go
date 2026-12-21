package query

import (
	"strings"
	"testing"
	"time"

	"github.com/akyrey/plumb/internal/config"
	"github.com/akyrey/plumb/internal/fields"
)

func TestBoardQuery(t *testing.T) {
	c, _ := newCompiler(t)
	got, err := c.Board(Input{})
	if err != nil {
		t.Fatal(err)
	}
	want := `filter (ispresent(resourcePath) and ispresent(responseLatency))
| fields httpMethod as http_method, resourcePath as route, status as plumb_status, responseLatency as plumb_latency
| stats count(*) as requests, sum(plumb_status >= 400) as errors, sum(plumb_status >= 500) as server_errors, pct(plumb_latency, 50) as p50, pct(plumb_latency, 95) as p95, pct(plumb_latency, 99) as p99 by http_method, route
| sort requests desc`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestBoardQueryKeepsTrailFiltersAndIgnoresText(t *testing.T) {
	c, _ := newCompiler(t)
	got, err := c.Board(Input{
		Text:    "filter nonsense",
		Sources: []string{"application"},
		Filters: []fields.Filter{{Field: "account", Op: fields.OpEq, Values: []string{"35"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `filter (ispresent(resourcePath) and ispresent(responseLatency))
| filter (accountId = 35 or accountId = "35")
| fields httpMethod as http_method, resourcePath as route, status as plumb_status, responseLatency as plumb_latency`
	if !strings.HasPrefix(got, want) {
		t.Errorf("got\n%s\nwant prefix\n%s", got, want)
	}
	if strings.Contains(got, "nonsense") {
		t.Errorf("board used the step text:\n%s", got)
	}
}

func TestBoardTrendQuery(t *testing.T) {
	c, _ := newCompiler(t)
	got, err := c.BoardTrend(Input{}, 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	want := `filter (ispresent(resourcePath) and ispresent(responseLatency))
| fields httpMethod as http_method, resourcePath as route, status as plumb_status
| stats count(*) as requests, sum(plumb_status >= 500) as server_errors by http_method, route, bin(5m)`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestBoardQuotesOddPathsAndSingleEndpointField(t *testing.T) {
	cfg := &config.Config{
		LogSources: []config.LogSource{{Name: "gateway", Match: config.Match{Equals: map[string]string{"type": "api_gateway"}}}},
		CanonicalFields: map[string]config.CanonicalField{
			"endpoint": {Type: config.TypeString, Paths: map[string]string{"gateway": "ctx.end-point"}},
			"status":   {Type: config.TypeInt, Paths: map[string]string{"gateway": "http.status"}},
		},
		Board: &config.Board{Source: "gateway", Latency: config.DurationPath{Path: "timing.total-ms", Unit: config.UnitMs}},
	}
	got, err := NewCompiler(cfg).Board(Input{})
	if err != nil {
		t.Fatal(err)
	}
	want := "| fields `ctx.end-point` as endpoint, http.status as plumb_status, `timing.total-ms` as plumb_latency\n"
	if !strings.Contains(got, want) || !strings.Contains(got, " by endpoint\n") {
		t.Errorf("got\n%s\nwant to contain\n%s", got, want)
	}
}

func TestBoardWithoutBoardConfig(t *testing.T) {
	cfg := &config.Config{LogSources: []config.LogSource{{Name: "gateway", Match: config.Match{Present: []string{"x"}}}}}
	if _, err := NewCompiler(cfg).Board(Input{}); err == nil || !strings.Contains(err.Error(), "no board") {
		t.Errorf("err = %v, want no board", err)
	}
}
