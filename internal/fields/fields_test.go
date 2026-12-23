package fields

import (
	"errors"
	"strings"
	"testing"

	"github.com/akyrey/plumb/internal/config"
)

func loadCfg(t *testing.T) *config.Config {
	t.Helper()
	cfg, err := config.Load("../../examples/team-config")
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestQuotePath(t *testing.T) {
	tests := map[string]string{
		"ctx.request_id":              "ctx.request_id",
		"@timestamp":                  "@timestamp",
		"resp_headers.X-Request-Id.0": "`resp_headers.X-Request-Id.0`",
		"weird`name":                  "`weirdname`",
	}
	for in, want := range tests {
		if got := QuotePath(in); got != want {
			t.Errorf("QuotePath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLiteral(t *testing.T) {
	tests := []struct {
		typ, value, want string
		values           []string
		wantErr          bool
	}{
		{config.TypeString, `a"b\c`, `"a\"b\\c"`, nil, false},
		{config.TypeInt, " 35 ", "35", nil, false},
		{config.TypeInt, "x", "", nil, true},
		{config.TypeEnum, "WEB", `"WEB"`, []string{"WEB", "TASK"}, false},
		{config.TypeEnum, "CLI", "", []string{"WEB", "TASK"}, true},
	}
	for _, tt := range tests {
		got, err := Literal(tt.typ, tt.values, tt.value)
		if (err != nil) != tt.wantErr || got != tt.want {
			t.Errorf("Literal(%s,%q) = %q, %v", tt.typ, tt.value, got, err)
		}
	}
}

func TestCondition(t *testing.T) {
	c := NewCompiler(loadCfg(t))
	tests := []struct {
		name   string
		f      Filter
		active []string
		want   string
	}{
		{
			"canonical across all sources",
			Filter{Field: "request_id", Op: OpEq, Values: []string{"01ABC"}},
			nil,
			`(request_id = "01ABC" or requestId = "01ABC")`,
		},
		{
			"restricted to active sources",
			Filter{Field: "request_id", Op: OpEq, Values: []string{"01ABC"}},
			[]string{"application"},
			`(request_id = "01ABC")`,
		},
		{
			"int matches number or string",
			Filter{Field: "account", Op: OpEq, Values: []string{"35"}},
			nil,
			`(accountId = 35 or accountId = "35" or account_id = 35 or account_id = "35")`,
		},
		{
			"exclude",
			Filter{Field: "execution_context", Op: OpNeq, Values: []string{"TASK"}},
			nil,
			`not (context = "TASK")`,
		},
		{
			"in list",
			Filter{Field: "request_id", Op: OpIn, Values: []string{"a", "b"}},
			[]string{"gateway", "application"},
			`(requestId in ["a", "b"] or request_id in ["a", "b"])`,
		},
		{
			"composite endpoint",
			Filter{Field: "endpoint", Op: OpEq, Values: []string{"GET /v1/categories"}},
			[]string{"gateway"},
			`((httpMethod = "GET") and (resourcePath = "/v1/categories"))`,
		},
		{
			"raw number",
			Filter{Field: "status", Raw: true, Op: OpEq, Values: []string{"500"}},
			nil,
			`(status = 500)`,
		},
		{
			"raw leading zero stays string",
			Filter{Field: "code", Raw: true, Op: OpNeq, Values: []string{"035"}},
			nil,
			`not (code = "035")`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := c.Condition(tt.f, tt.active)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

func TestConditionErrors(t *testing.T) {
	c := NewCompiler(loadCfg(t))
	tests := []struct {
		name string
		f    Filter
		want string
	}{
		{"no values", Filter{Field: "account", Op: OpEq}, "has no value"},
		{"unknown field", Filter{Field: "nope", Op: OpEq, Values: []string{"x"}}, "unknown Canonical Field"},
		{"bad int", Filter{Field: "account", Op: OpEq, Values: []string{"x"}}, "not an integer"},
		{"composite parts", Filter{Field: "endpoint", Op: OpEq, Values: []string{"GET"}}, "space-separated parts"},
		{"composite in", Filter{Field: "endpoint", Op: OpIn, Values: []string{"GET a"}}, "only = and !="},
		{"bad op", Filter{Field: "x", Raw: true, Op: "gt", Values: []string{"1"}}, "unknown operator"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := c.Condition(tt.f, nil)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("want %q, got %v", tt.want, err)
			}
		})
	}
	_, err := c.Condition(Filter{Field: "route", Op: OpEq, Values: []string{"x"}}, []string{"application"})
	if !errors.Is(err, ErrNotInSources) {
		t.Errorf("want ErrNotInSources, got %v", err)
	}
}

func TestSourceExpression(t *testing.T) {
	c := NewCompiler(loadCfg(t))
	got, err := c.SourceExpression([]string{"access", "gateway", "application"})
	if err != nil {
		t.Fatal(err)
	}
	want := `(log_type = "access") or (ispresent(resourcePath) and ispresent(responseLatency)) or (logger like /^app\./)`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got, _ := c.SourceExpression(nil); got != "" {
		t.Errorf("empty sources should give no expression, got %q", got)
	}
	if _, err := c.SourceExpression([]string{"nope"}); err == nil {
		t.Error("want error for unknown source")
	}
}

const (
	accessSample  = `{"log_type":"access","remote_addr":"10.0.0.12","request_id":"01M9KMY7EVZATJZ7JR0M4BBMYH","request_method":"GET","request_uri":"/v1/account","status":200,"request_time":0.031}`
	gatewaySample = `{"requestId":"01M9KP5H1QF5MT855T5K33TCSK","httpMethod":"GET","resourcePath":"/v1/categories","status":200,"responseLatency":31,"accountId":"35"}`
	appSample     = `{"level":"debug","logger":"app.http","message":"pipe exit","request_id":"01M9KPNX3G76B01CQKTMYPZV5R","account_id":1,"context":"WEB"}`
	// headersSample has a value inside an array, as some web servers log headers.
	headersSample = `{"status":200,"request":{"method":"GET"},"resp_headers":{"X-Request-Id":["01M9KMY7EVZATJZ7JR0M4BBMYH"]}}`
)

func TestClassify(t *testing.T) {
	cl := NewClassifier(loadCfg(t))
	tests := map[string]string{
		accessSample:        "access",
		gatewaySample:       "gateway",
		appSample:           "application",
		`{"hello":"world"}`: SourceOther,
		"plain text line":   SourceOther,
	}
	for msg, want := range tests {
		if got := cl.Classify(msg); got != want {
			t.Errorf("Classify(%.30s…) = %s, want %s", msg, got, want)
		}
	}
}

// workerCfg has a JSON source and one matching a Laravel worker's text lines.
func workerCfg() *config.Config {
	return &config.Config{LogSources: []config.LogSource{
		{Name: "app", Match: config.Match{Prefix: map[string]string{"logger": "app."}}},
		{Name: "worker", Match: config.Match{Regex: map[string]string{"@message": `App\\Jobs\\\S+ \.{3,} .*(RUNNING|DONE|FAIL)\s*$`}}},
		{Name: "v1", Match: config.Match{Regex: map[string]string{"route": `^/v1/`}}},
		{Name: "banner", Match: config.Match{Prefix: map[string]string{"@message": "== "}}},
	}}
}

func TestSourceExpressionRegex(t *testing.T) {
	c := NewCompiler(workerCfg())
	tests := map[string]string{
		"worker": `(@message like /App\\Jobs\\\S+ \.{3,} .*(RUNNING|DONE|FAIL)\s*$/)`,
		"v1":     `(route like /^\/v1\//)`,
	}
	for source, want := range tests {
		if got, err := c.SourceExpression([]string{source}); err != nil || got != want {
			t.Errorf("%s: got %s (%v), want %s", source, got, err, want)
		}
	}
}

func TestRegexLiteralEscapesOnlyBareSlashes(t *testing.T) {
	tests := map[string]string{
		`a/b`:   `/a\/b/`,
		`a\/b`:  `/a\/b/`,
		`a\\/b`: `/a\\\/b/`,
		`[/]é`:  `/[\/]é/`,
	}
	for in, want := range tests {
		if got := regexLiteral(in); got != want {
			t.Errorf("regexLiteral(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestClassifyTextLines(t *testing.T) {
	cl := NewClassifier(workerCfg())
	tests := map[string]string{
		`  2026-12-23 16:12:33 App\Jobs\UserVisitJob .......................... RUNNING`:  "worker",
		`  2026-12-23 16:12:33 App\Jobs\UserVisitJob ..................... 14.72ms DONE`:  "worker",
		`  2026-12-23 16:12:33 App\Jobs\Billing\SendInvoice ................. 1m 5s FAIL`: "worker",
		`  2026-12-23 16:12:33 App\Jobs\UserVisitJob was mentioned`:                       SourceOther,
		`{"logger":"app.http"}`: "app",
		`{"route":"/v1/users"}`: "v1",
		`{"route":"/v2/users"}`: SourceOther,
		`== starting ==`:        "banner",
		``:                      SourceOther,
	}
	for msg, want := range tests {
		if got := cl.Classify(msg); got != want {
			t.Errorf("Classify(%q) = %s, want %s", msg, got, want)
		}
	}
}

func TestLookupAndStringify(t *testing.T) {
	entry := ParseMessage(headersSample)
	v, ok := Lookup(entry, "resp_headers.X-Request-Id.0")
	if !ok || Stringify(v) != "01M9KMY7EVZATJZ7JR0M4BBMYH" {
		t.Errorf("array lookup = %v, %v", v, ok)
	}
	if _, ok := Lookup(entry, "resp_headers.X-Request-Id.5"); ok {
		t.Error("out of range index should miss")
	}
	if _, ok := Lookup(entry, "status.x"); ok {
		t.Error("descending into scalar should miss")
	}
	v, _ = Lookup(entry, "status")
	if Stringify(v) != "200" {
		t.Errorf("Stringify(200) = %q", Stringify(v))
	}
	v, _ = Lookup(entry, "request")
	if !strings.HasPrefix(Stringify(v), "{") {
		t.Errorf("object should stringify as JSON, got %q", Stringify(v))
	}
	if Stringify(nil) != "" || Stringify(true) != "true" {
		t.Error("nil/bool stringify")
	}
}

func TestIsPlainNumber(t *testing.T) {
	tests := map[string]bool{
		"500": true, "-3": true, "0": true, "0.5": true, "12.25": true,
		"035": false, "NaN": false, "inf": false, "0x1p3": false, "123e4": false,
		"12345678901234567890": false, "": false, "1.": false,
	}
	for in, want := range tests {
		if got := IsPlainNumber(in); got != want {
			t.Errorf("IsPlainNumber(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestAbsentAndOperatorValidation(t *testing.T) {
	c := NewCompiler(loadCfg(t))
	got, err := c.Condition(Filter{Field: "user", Op: OpAbsent}, nil)
	if err != nil || got != "not (ispresent(remote_user) or ispresent(user_id))" {
		t.Errorf("canonical absent = %q, %v", got, err)
	}
	got, _ = c.Condition(Filter{Field: "resp_headers.X-Request-Id.0", Raw: true, Op: OpAbsent}, nil)
	if got != "not (ispresent(`resp_headers.X-Request-Id.0`))" {
		t.Errorf("raw absent = %q", got)
	}
	if _, err := c.Condition(Filter{Field: "endpoint", Op: OpAbsent}, nil); err == nil {
		t.Error("composite absent should fail")
	}
	if _, err := c.Condition(Filter{Field: "account", Op: "bogus", Values: []string{"1", "2"}}, nil); err == nil {
		t.Error("unknown operator must not compile as equality")
	}
	if got, _ := c.Condition(Filter{Field: "x", Raw: true, Op: OpEq, Values: []string{"NaN"}}, nil); got != `(x = "NaN")` {
		t.Errorf("NaN should be quoted, got %s", got)
	}
}
