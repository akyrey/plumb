package query

import (
	"strings"
	"testing"
	"time"

	"github.com/akyrey/plumb/internal/config"
	"github.com/akyrey/plumb/internal/fields"
)

func newCompiler(t *testing.T) (*Compiler, *config.Config) {
	t.Helper()
	cfg, err := config.Load("../../examples/team-config")
	if err != nil {
		t.Fatal(err)
	}
	return NewCompiler(cfg), cfg
}

func savedInput(t *testing.T, cfg *config.Config, id string) Input {
	t.Helper()
	q, ok := cfg.Query(id)
	if !ok {
		t.Fatalf("no saved query %s", id)
	}
	return Input{Text: q.Query, Params: q.Params, Sources: q.Sources}
}

func TestSplitPipeline(t *testing.T) {
	tests := []struct {
		in   string
		want []string
	}{
		{"filter a = 1 | stats count(*) by b", []string{"filter a = 1", "stats count(*) by b"}},
		{"filter msg = \"a|b\" | sort x", []string{`filter msg = "a|b"`, "sort x"}},
		{"filter @message like /a|b/ | limit 5", []string{"filter @message like /a|b/", "limit 5"}},
		{"filter x =~ /c|d/", []string{"filter x =~ /c|d/"}},
		{"filter `a|b` = 1", []string{"filter `a|b` = 1"}},
		{"filter m = \"say \\\"|\\\"\" | x", []string{`filter m = "say \"|\""`, "x"}},
		{"| fields a\n| sort b\n", []string{"fields a", "sort b"}},
		{"stats count(*) / 2 as half | sort half", []string{"stats count(*) / 2 as half", "sort half"}},
	}
	for _, tt := range tests {
		got := SplitPipeline(tt.in)
		if strings.Join(got, "§") != strings.Join(tt.want, "§") {
			t.Errorf("SplitPipeline(%q)\n got  %q\n want %q", tt.in, got, tt.want)
		}
	}
}

func TestPreStatsAndFilteringPrefix(t *testing.T) {
	q := "filter status >= 500 | fields a | fields coalesce(x, y) as z | sort a | stats count(*) by route | sort count desc"
	if !HasStats(q) || HasStats("fields a | sort b") {
		t.Error("HasStats")
	}
	got := FilteringPrefix(q)
	want := []string{"filter status >= 500", "fields coalesce(x, y) as z"}
	if strings.Join(got, "§") != strings.Join(want, "§") {
		t.Errorf("FilteringPrefix = %q", got)
	}
}

func TestCompileSavedQueryWithSources(t *testing.T) {
	c, cfg := newCompiler(t)
	got, err := c.Compile(savedInput(t, cfg, "server-errors-by-endpoint"))
	if err != nil {
		t.Fatal(err)
	}
	want := `filter (ispresent(resourcePath) and ispresent(responseLatency))
| filter status >= 500
| stats count(*) as errors by httpMethod, resourcePath
| sort errors desc`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestCompileFieldParamAndFilters(t *testing.T) {
	c, cfg := newCompiler(t)
	in := savedInput(t, cfg, "request-timeline")
	in.ParamValues = map[string]string{"request": "01ABC"}
	in.Sources = []string{"gateway", "application"}
	in.Filters = []fields.Filter{{Field: "execution_context", Op: fields.OpNeq, Values: []string{"TASK"}}}
	got, err := c.Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	want := `filter (ispresent(resourcePath) and ispresent(responseLatency)) or (logger like /^app\./)
| filter not (context = "TASK")
| filter (requestId = "01ABC" or request_id = "01ABC")
| fields @timestamp, @message, @log
| sort @timestamp asc`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestCompileParams(t *testing.T) {
	c, cfg := newCompiler(t)
	in := savedInput(t, cfg, "application-errors")
	got, err := c.Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, `filter level = "error"`) {
		t.Errorf("default not applied:\n%s", got)
	}
	account := savedInput(t, cfg, "account-activity")
	account.ParamValues = map[string]string{"account": "abc"}
	if _, err := c.Compile(account); err == nil || !strings.Contains(err.Error(), "not an integer") {
		t.Errorf("want int error, got %v", err)
	}
	account.ParamValues = nil
	if _, err := c.Compile(account); err == nil || !strings.Contains(err.Error(), "needs a value") {
		t.Errorf("want required error, got %v", err)
	}
}

func TestCompileOptionalFieldParam(t *testing.T) {
	c, _ := newCompiler(t)
	got, err := c.Compile(Input{
		Text:   "filter {{t}} | stats count(*)",
		Params: []config.Param{{Name: "t", Field: "account"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, "filter ispresent(@timestamp)") {
		t.Errorf("optional unset field param should be always-true, got %s", got)
	}
	if _, err := c.Compile(Input{Text: "filter {{nope}}"}); err == nil {
		t.Error("undeclared placeholder should fail")
	}
}

func TestCompileEmptyBodyListsEntries(t *testing.T) {
	c, _ := newCompiler(t)
	got, err := c.Compile(Input{Filters: []fields.Filter{{Field: "status", Raw: true, Op: fields.OpEq, Values: []string{"500"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if got != "filter (status = 500)\n| sort @timestamp desc" {
		t.Errorf("got %q", got)
	}
}

func TestCompileFilterErrors(t *testing.T) {
	c, _ := newCompiler(t)
	_, err := c.Compile(Input{Sources: []string{"application"}, Filters: []fields.Filter{{Field: "route", Op: fields.OpEq, Values: []string{"x"}}}})
	if err == nil || !strings.Contains(err.Error(), "filter on route") {
		t.Errorf("got %v", err)
	}
	if _, err := c.Compile(Input{Sources: []string{"nope"}}); err == nil {
		t.Error("unknown source should fail")
	}
}

func TestHistogramEntriesAndRequestSet(t *testing.T) {
	c, cfg := newCompiler(t)
	in := savedInput(t, cfg, "server-errors-by-endpoint")
	in.Filters = []fields.Filter{{Field: "resourcePath", Raw: true, Op: fields.OpEq, Values: []string{"/v1/cart/items"}}}

	h, err := c.Histogram(in, 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	wantH := `filter (ispresent(resourcePath) and ispresent(responseLatency))
| filter (resourcePath = "/v1/cart/items")
| filter status >= 500
| stats count(*) as count by bin(5m)`
	if h != wantH {
		t.Errorf("histogram\n%s", h)
	}

	e, err := c.Entries(in)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(e, "| filter status >= 500\n| sort @timestamp desc") {
		t.Errorf("entries\n%s", e)
	}

	rs, err := c.RequestSet(in, "request_id")
	if err != nil {
		t.Fatal(err)
	}
	wantRS := "| fields coalesce(request_id, requestId) as plumb_request_id\n" +
		"| filter ispresent(plumb_request_id)\n" +
		"| stats max(@timestamp) as plumb_last_seen by plumb_request_id\n" +
		"| sort plumb_last_seen desc"
	if !strings.HasSuffix(rs, wantRS) {
		t.Errorf("request set\n%s", rs)
	}
	if _, err := c.RequestSet(in, "nope"); err == nil {
		t.Error("unknown request id field should fail")
	}
}

func TestBins(t *testing.T) {
	tests := []struct {
		span time.Duration
		want string
	}{
		{time.Minute, "1s"},
		{time.Hour, "1m"},
		{3 * time.Hour, "5m"},
		{24 * time.Hour, "30m"},
		{7 * 24 * time.Hour, "3h"},
		{365 * 24 * time.Hour, "24h"},
	}
	for _, tt := range tests {
		if got := FormatBin(BinFor(tt.span)); got != tt.want {
			t.Errorf("bin for %v = %s, want %s", tt.span, got, tt.want)
		}
	}
}

func TestCommandNameWhitespace(t *testing.T) {
	if CommandName("stats\ncount(*) by a") != "stats" || CommandName("\tFILTER x") != "filter" || CommandName("  ") != "" {
		t.Error("CommandName should split on any whitespace")
	}
	got := SplitPipeline("filter m\nlike /a|b/ | sort t")
	if len(got) != 2 {
		t.Errorf("regex after newline-like not respected: %q", got)
	}
}

func TestBinForBuckets(t *testing.T) {
	if got := BinForBuckets(time.Hour, SparkBuckets); got != 5*time.Minute {
		t.Errorf("1h in %d buckets = %v, want 5m", SparkBuckets, got)
	}
	if got := BinFor(time.Hour); got != time.Minute {
		t.Errorf("BinFor(1h) = %v, want 1m", got)
	}
}
