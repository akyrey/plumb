package query

import (
	"strings"
	"testing"
	"time"
)

// A pattern step aggregates like stats: its filtering prefix (used for the
// histogram and for listing entries) stops before the pattern command.
func TestFilteringPrefixStopsAtPattern(t *testing.T) {
	q := "filter level >= 400 | fields @timestamp, message | pattern message | sort @sampleCount desc"
	got := FilteringPrefix(q)
	if strings.Join(got, "§") != "filter level >= 400" {
		t.Errorf("FilteringPrefix = %q", got)
	}
}

func TestCompilePatternStep(t *testing.T) {
	c, _ := newCompiler(t)
	in := Input{Text: "filter level >= 400\n| pattern message\n| sort @sampleCount desc", Sources: []string{"application"}}

	q, err := c.Compile(in)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(q, "| filter level >= 400\n| pattern message\n| sort @sampleCount desc") {
		t.Errorf("compile\n%s", q)
	}

	h, err := c.Histogram(in, 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(h, "pattern") || !strings.HasSuffix(h, "| filter level >= 400\n| stats count(*) as count by bin(5m)") {
		t.Errorf("histogram\n%s", h)
	}
}
