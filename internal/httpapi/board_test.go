package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/akyrey/plumb/internal/personal"
)

func TestBootstrapIncludesBoard(t *testing.T) {
	h := newHarness(t, nil)
	_, env := h.do("GET", "/api/bootstrap", nil)
	var b struct {
		Config struct {
			Board *struct {
				Name            string
				Source          string
				Failing         string
				EndpointColumns []string
				Latency         struct{ Unit string }
				Thresholds      struct{ P95Ms float64 }
			}
		}
	}
	if err := json.Unmarshal(env.Data, &b); err != nil {
		t.Fatal(err)
	}
	board := b.Config.Board
	if board == nil {
		t.Fatal("no board in bootstrap")
	}
	if board.Name != "Endpoint health" || board.Source != "gateway" || board.Failing != "request-set-logs" ||
		strings.Join(board.EndpointColumns, ",") != "http_method,route" || board.Latency.Unit != "ms" || board.Thresholds.P95Ms == 0 {
		t.Errorf("board = %+v", board)
	}
}

func TestRunBoardModes(t *testing.T) {
	h := newHarness(t, nil)
	in := map[string]any{"text": "", "sources": []string{}}

	rec, env := h.do("POST", "/api/runs", scopeBody("production", hour, map[string]any{"input": in, "mode": ModeBoard, "title": "Endpoint health"}))
	var run runResponse
	json.Unmarshal(env.Data, &run)
	if rec.Code != 200 || !strings.HasPrefix(run.Query, `filter (ispresent(resourcePath) and ispresent(responseLatency))`) || !strings.Contains(run.Query, "pct(plumb_latency, 95) as p95") {
		t.Fatalf("board = %d %+v", rec.Code, run)
	}

	rec, env = h.do("POST", "/api/runs", scopeBody("production", hour, map[string]any{"input": in, "mode": ModeBoardTrend}))
	run = runResponse{}
	json.Unmarshal(env.Data, &run)
	if rec.Code != 200 || run.Bin != "5m" || !strings.Contains(run.Query, "bin(5m)") || !strings.Contains(run.Query, "server_errors") {
		t.Errorf("trend = %d %+v", rec.Code, run)
	}

	// Only the board itself goes in the history, like a histogram's query does not.
	_, env = h.do("GET", "/api/history", nil)
	var hist []personal.HistoryEntry
	json.Unmarshal(env.Data, &hist)
	if len(hist) != 1 || hist[0].Title != "Endpoint health" {
		t.Errorf("history = %+v", hist)
	}

	// The production guardrail applies to the board too.
	rec, env = h.do("POST", "/api/runs", scopeBody("production", 8*24*hour, map[string]any{"input": in, "mode": ModeBoard}))
	if rec.Code != http.StatusConflict || env.Error.Code != CodeConfirm {
		t.Errorf("want confirmation, got %d %s", rec.Code, rec.Body)
	}
}
