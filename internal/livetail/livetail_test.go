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
		"error.type": "$.error.type",
		"a.0.b":      "$.a[0].b",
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
			name:        "access source plus status",
			sources:     []string{"access"},
			filters:     []fields.Filter{{Field: "status", Op: fields.OpEq, Values: []string{"500"}}},
			wantPattern: `{ (($.log_type = "access")) && ($.status = 500 || $.status = "500") }`,
		},
		{
			name:        "application prefix rule plus account",
			sources:     []string{"application"},
			filters:     []fields.Filter{{Field: "account", Op: fields.OpEq, Values: []string{"35"}}},
			wantPattern: `{ (($.logger = "app.*")) && ($.account_id = 35 || $.account_id = "35") }`,
		},
		{
			name:        "gateway source uses present: dropped",
			sources:     []string{"gateway"},
			filters:     []fields.Filter{{Field: "api_key", Op: fields.OpNeq, Values: []string{"k1"}}},
			wantPattern: `{ ($.apiKeyId != "k1") }`,
			wantDropped: []string{"Log Source restriction (gateway)"},
		},
		{
			name:        "request id across sources",
			filters:     []fields.Filter{{Field: "request_id", Op: fields.OpIn, Values: []string{"a", "b"}}},
			wantPattern: `{ ($.request_id = "a" || $.request_id = "b" || $.requestId = "a" || $.requestId = "b") }`,
		},
		{
			name:        "composite and raw",
			sources:     []string{"gateway"},
			filters:     []fields.Filter{{Field: "endpoint", Op: fields.OpEq, Values: []string{"GET /v1/x"}}, {Field: "status", Raw: true, Op: fields.OpEq, Values: []string{"500"}}},
			body:        true,
			wantPattern: `{ (($.httpMethod = "GET") && ($.resourcePath = "/v1/x")) && ($.status = 500) }`,
			wantDropped: []string{"Log Source restriction (gateway)", "conditions written in the query text"},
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

func TestTranslateDropsRegexSource(t *testing.T) {
	tr := NewTranslator(&config.Config{LogSources: []config.LogSource{
		{Name: "access", Match: config.Match{Equals: map[string]string{"type": "access"}}},
		{Name: "mixed", Match: config.Match{Equals: map[string]string{"type": "x"}, Regex: map[string]string{"msg": "a+"}}},
	}})
	got := tr.Translate([]string{"mixed"}, nil, false)
	if got.Pattern != "" || len(got.Dropped) != 1 || got.Dropped[0] != "Log Source restriction (mixed)" {
		t.Errorf("got %+v", got)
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
