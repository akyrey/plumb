package demo

import (
	"strconv"
	"strings"
	"testing"

	"github.com/akyrey/plumb/internal/fields"
	"github.com/akyrey/plumb/internal/query"
)

func TestTemplateOf(t *testing.T) {
	tests := map[string]string{
		"Order 1234 paid": "Order <*> paid",
		"job 0b5e4c6a-1f6e-4a39-9a0e-7c1b2f9d0e11 done in 35ms": "job <*> done in <*>",
		"status=500 for /v1/orders":                             "status=<*> for /v1/orders",
		"retry req_8f2c91 after v2":                             "retry <*> after v2",
		"  spaced   out  ":                                      "spaced out",
		`{"account_id":35,"context":"WEB"}`:                     `{"account_id":<*>,"context":"WEB"}`,
		"no variables here":                                     "no variables here",
		"":                                                      "",
	}
	for in, want := range tests {
		if got := templateOf(in); got != want {
			t.Errorf("templateOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSeverityOf(t *testing.T) {
	tests := map[string]string{"Payment Error <*>": "ERROR", "Exception thrown": "ERROR", "Warning: slow": "WARN", "ok": "INFO"}
	for in, want := range tests {
		if got := severityOf(in); got != want {
			t.Errorf("severityOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPatternCommand(t *testing.T) {
	recs := []Record{}
	for _, m := range []string{`{"message":"Order 1 paid"}`, `{"message":"Order 22 paid"}`, `{"message":"Order 3 failed: Error 500"}`, `{"other":1}`} {
		recs = append(recs, Record{JSON: fields.ParseMessage(m)})
	}
	rows, err := Execute("pattern message | sort @sampleCount desc", recs, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	first := rows[0]
	if first.vals["@pattern"] != "Order <*> paid" || first.vals["@sampleCount"] != "2" || first.vals["@severityLabel"] != "INFO" {
		t.Errorf("first = %+v", first.vals)
	}
	if r, _ := strconv.ParseFloat(first.vals["@ratio"], 64); r < 0.66 || r > 0.67 {
		t.Errorf("ratio = %s", first.vals["@ratio"])
	}
	if rows[1].vals["@severityLabel"] != "ERROR" {
		t.Errorf("second = %+v", rows[1].vals)
	}
	if strings.Join(first.keys, ",") != "@pattern,@sampleCount,@ratio,@severityLabel" {
		t.Errorf("keys = %v", first.keys)
	}
}

func TestPatternCommandNeedsField(t *testing.T) {
	if _, err := Execute("pattern", nil, 0); err == nil {
		t.Error("pattern without a field should fail")
	}
}

// The whole flow on demo data: group Application errors by pattern, then
// list the entries of the top pattern with the regex filter the UI builds.
func TestPatternDrillDown(t *testing.T) {
	_, c, svc := setup(t)
	in := query.Input{Text: "filter level = \"error\"\n| pattern message\n| sort @sampleCount desc", Sources: []string{"application"}}
	q, err := c.Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	res := run(t, svc, q)
	if len(res.Rows) == 0 || res.Rows[0]["@pattern"] == "" {
		t.Fatalf("no patterns: %+v", res.Rows)
	}
	top := res.Rows[0]
	n, _ := strconv.Atoi(top["@sampleCount"])

	// patternRegex in web/src/lib/patterns.ts, for a template with no metacharacters.
	re := "^\\s*" + strings.ReplaceAll(strings.ReplaceAll(regexpQuote(top["@pattern"]), "<\\*>", ".*?"), " ", "\\s+") + "\\s*$"
	eq, err := c.Compile(query.Input{Text: "filter level = \"error\"\n| filter message like /" + re + "/\n| sort @timestamp desc", Sources: []string{"application"}})
	if err != nil {
		t.Fatal(err)
	}
	entries := run(t, svc, eq)
	if len(entries.Rows) != n {
		t.Errorf("entries = %d, want %d (pattern %q)", len(entries.Rows), n, top["@pattern"])
	}
}

func regexpQuote(s string) string {
	r := strings.NewReplacer(".", "\\.", "*", "\\*", "(", "\\(", ")", "\\)", ":", ":", "/", "\\/")
	return r.Replace(s)
}
