package config

import (
	"strings"
	"testing"
)

// boardMain has what a board needs: a Gateway source with endpoint (composite)
// and status Canonical Fields.
const boardMain = `logGroupPattern: "/{env}/services/{app}"
logSources:
  - name: gateway
    match:
      equals: { type: api_gateway }
  - name: application
    match:
      present: [level]
canonicalFields:
  request_id:
    paths:
      gateway: requestId
  http_method:
    paths:
      gateway: method
  route:
    paths:
      gateway: route
  endpoint:
    composite: [http_method, route]
  status:
    type: int
    paths:
      gateway: status
`

const goodBoard = `board:
  source: gateway
  latency: { path: Latency, unit: ms }
  trend: true
  failing: logs
  minRequests: 20
  thresholds:
    serverErrorPercent: 1
    clientErrorPercent: 10
    p95Ms: 800
    p99Ms: 2000
`

var boardQueries = map[string]string{"logs.yaml": "name: Logs\nquery: fields @timestamp\n"}

func TestLoadBoard(t *testing.T) {
	cfg, err := Load(writeConfig(t, boardMain+goodBoard, boardQueries))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	b := cfg.Board
	if b == nil {
		t.Fatal("board not loaded")
	}
	if b.Name != DefaultBoardName {
		t.Errorf("name = %q, want default %q", b.Name, DefaultBoardName)
	}
	if b.Source != "gateway" || b.Latency.Path != "Latency" || b.Latency.Unit != UnitMs || !b.Trend || b.Failing != "logs" {
		t.Errorf("board = %+v", b)
	}
	if b.MinRequests != 20 || b.Thresholds.ServerErrorPercent != 1 || b.Thresholds.ClientErrorPercent != 10 ||
		b.Thresholds.P95Ms != 800 || b.Thresholds.P99Ms != 2000 {
		t.Errorf("thresholds = %+v, minRequests = %d", b.Thresholds, b.MinRequests)
	}
}

func TestBoardIsOptional(t *testing.T) {
	cfg, err := Load(writeConfig(t, boardMain, nil))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Board != nil {
		t.Errorf("board = %+v, want nil", cfg.Board)
	}
}

func TestBoardDefaultsLatencyUnitToMs(t *testing.T) {
	main := boardMain + "board:\n  source: gateway\n  latency: { path: Latency }\n"
	cfg, err := Load(writeConfig(t, main, nil))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Board.Latency.Unit != UnitMs {
		t.Errorf("unit = %q, want ms", cfg.Board.Latency.Unit)
	}
}

func TestBoardEndpointColumns(t *testing.T) {
	cfg, err := Load(writeConfig(t, boardMain+goodBoard, boardQueries))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := strings.Join(cfg.EndpointParts(), ","); got != "http_method,route" {
		t.Errorf("EndpointParts = %s", got)
	}
}

func TestBoardValidation(t *testing.T) {
	without := func(s, cut string) string { return strings.Replace(s, cut, "", 1) }
	tests := []struct {
		name  string
		main  string
		board string
		want  string
	}{
		{"unknown source", boardMain, strings.Replace(goodBoard, "source: gateway", "source: nope", 1), `board.source: unknown Log Source "nope"`},
		{"missing source", boardMain, without(goodBoard, "  source: gateway\n"), "board.source: required"},
		{"missing latency path", boardMain, strings.Replace(goodBoard, "path: Latency, ", "", 1), "board.latency.path: required"},
		{"bad latency unit", boardMain, strings.Replace(goodBoard, "unit: ms", "unit: h", 1), `board.latency.unit "h" must be s or ms`},
		{"unknown failing query", boardMain, strings.Replace(goodBoard, "failing: logs", "failing: nope", 1), `board.failing: unknown Saved Query "nope"`},
		{"percent over 100", boardMain, strings.Replace(goodBoard, "serverErrorPercent: 1", "serverErrorPercent: 120", 1), "board.thresholds.serverErrorPercent: must be between 0 and 100, got 120"},
		{"negative latency", boardMain, strings.Replace(goodBoard, "p95Ms: 800", "p95Ms: -1", 1), "board.thresholds.p95Ms: must not be negative, got -1"},
		{"negative minRequests", boardMain, strings.Replace(goodBoard, "minRequests: 20", "minRequests: -2", 1), "board.minRequests: must not be negative, got -2"},
		{"no endpoint field", without(boardMain, "  endpoint:\n    composite: [http_method, route]\n"), goodBoard, `board: needs a Canonical Field named "endpoint"`},
		{"endpoint not in source", strings.Replace(boardMain, "      gateway: route\n", "      application: route\n", 1), goodBoard, `board: Canonical Field "route" (part of endpoint) has no path in Log Source "gateway"`},
		{"no status field", without(boardMain, "  status:\n    type: int\n    paths:\n      gateway: status\n"), goodBoard, `board: needs a Canonical Field named "status"`},
		{"status not in source", strings.Replace(boardMain, "      gateway: status\n", "      application: status\n", 1), goodBoard, `board: Canonical Field "status" has no path in Log Source "gateway"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(writeConfig(t, tt.main+tt.board, boardQueries))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("want error containing %q, got %v", tt.want, err)
			}
		})
	}
}

func TestBoardRejectsUnknownKeys(t *testing.T) {
	_, err := Load(writeConfig(t, boardMain+goodBoard+"  colour: red\n", boardQueries))
	if err == nil || !strings.Contains(err.Error(), "colour") {
		t.Fatalf("want unknown key error, got %v", err)
	}
}
