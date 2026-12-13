package livetail

import (
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"

	"github.com/akyrey/plumb/internal/config"
	"github.com/akyrey/plumb/internal/fields"
)

func translator(t *testing.T) *Translator {
	t.Helper()
	cfg, err := config.Load("../../examples/team-config")
	if err != nil {
		t.Fatal(err)
	}
	return NewTranslator(cfg)
}

func TestSelector(t *testing.T) {
	tests := map[string]string{
		"extra.request_id": "$.extra.request_id",
		"a.0.b":            "$.a[0].b",
	}
	for in, want := range tests {
		if got, ok := selector(in); !ok || got != want {
			t.Errorf("selector(%q) = %q, %v", in, got, ok)
		}
	}
	if _, ok := selector("resp_headers.X-Request-Id.0"); ok {
		t.Error("hyphenated segment should not translate")
	}
}

func TestTranslate(t *testing.T) {
	tr := translator(t)
	tests := []struct {
		name        string
		sources     []string
		filters     []fields.Filter
		body        bool
		wantPattern string
		wantDropped []string
	}{
		{
			name:        "no restrictions",
			wantPattern: "",
		},
		{
			name:        "usage source plus tenant",
			sources:     []string{"usage"},
			filters:     []fields.Filter{{Field: "tenant", Op: fields.OpEq, Values: []string{"35"}}},
			wantPattern: `{ (($.type = "api_usage")) && ($.TenantId = 35 || $.TenantId = "35") }`,
		},
		{
			name:        "access prefix rule",
			sources:     []string{"access"},
			wantPattern: `{ (($.logger = "http.log.access*")) }`,
		},
		{
			name:        "application source uses present: dropped",
			sources:     []string{"application"},
			filters:     []fields.Filter{{Field: "execution_context", Op: fields.OpNeq, Values: []string{"TASK"}}},
			wantPattern: `{ ($.extra.kind != "TASK") }`,
			wantDropped: []string{"Log Source restriction (application)"},
		},
		{
			name:        "request id skips hyphenated access path",
			filters:     []fields.Filter{{Field: "request_id", Op: fields.OpIn, Values: []string{"a", "b"}}},
			wantPattern: `{ ($.requestId = "a" || $.requestId = "b" || $.extra.request_id = "a" || $.extra.request_id = "b") }`,
		},
		{
			name:        "composite and raw",
			sources:     []string{"usage"},
			filters:     []fields.Filter{{Field: "endpoint", Op: fields.OpEq, Values: []string{"GET api.x"}}, {Field: "status", Raw: true, Op: fields.OpEq, Values: []string{"500"}}},
			body:        true,
			wantPattern: `{ (($.type = "api_usage")) && (($.method = "GET") && ($.route = "api.x")) && ($.status = 500) }`,
			wantDropped: []string{"conditions written in the query text"},
		},
		{
			name:        "untranslatable raw path",
			filters:     []fields.Filter{{Field: "resp_headers.X-Request-Id.0", Raw: true, Op: fields.OpEq, Values: []string{"x"}}},
			wantDropped: []string{"resp_headers.X-Request-Id.0 = x: its paths cannot be expressed in a filter pattern"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tr.Translate(tt.sources, tt.filters, tt.body)
			if got.Pattern != tt.wantPattern {
				t.Errorf("pattern\n got  %s\n want %s", got.Pattern, tt.wantPattern)
			}
			if strings.Join(got.Dropped, "|") != strings.Join(tt.wantDropped, "|") {
				t.Errorf("dropped = %q, want %q", got.Dropped, tt.wantDropped)
			}
		})
	}
}

func TestTranslateTooLong(t *testing.T) {
	ids := make([]string, 200)
	for i := range ids {
		ids[i] = "01M9KPNX3G76B01CQKTMYPZV5R"
	}
	got := translator(t).Translate(nil, []fields.Filter{{Field: "request_id", Op: fields.OpIn, Values: ids}}, false)
	if got.Pattern != "" || len(got.Dropped) != 1 || !strings.Contains(got.Dropped[0], "1024") {
		t.Errorf("got %+v", got)
	}
}

func TestToBatch(t *testing.T) {
	b := toBatch(types.LiveTailSessionUpdate{
		SessionMetadata: &types.LiveTailSessionMetadata{Sampled: true},
		SessionResults: []types.LiveTailSessionLogEvent{{
			Timestamp: aws.Int64(1), LogGroupIdentifier: aws.String("g"), Message: aws.String("m"),
		}},
	})
	if !b.Sampled || len(b.Events) != 1 || b.Events[0].Message != "m" {
		t.Errorf("got %+v", b)
	}
}
