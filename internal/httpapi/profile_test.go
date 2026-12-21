package httpapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/akyrey/plumb/internal/personal"
)

func TestBootstrapIncludesProfiles(t *testing.T) {
	h := newHarness(t, nil)
	_, env := h.do("GET", "/api/bootstrap", nil)
	var b struct {
		Config struct {
			Profiles *struct {
				Source           string
				Fields           []string
				Failing          string
				ExceptionSources map[string][]string
				EndpointColumns  []string
			}
		}
	}
	if err := json.Unmarshal(env.Data, &b); err != nil {
		t.Fatal(err)
	}
	p := b.Config.Profiles
	if p == nil {
		t.Fatal("no profiles in bootstrap")
	}
	if p.Source != "gateway" || strings.Join(p.Fields, ",") != "account,api_key" || p.Failing != "request-set-logs" ||
		strings.Join(p.ExceptionSources["account"], ",") != "application" || strings.Join(p.EndpointColumns, ",") != "http_method,route" {
		t.Errorf("profiles = %+v", p)
	}
}

func TestRunProfileModes(t *testing.T) {
	h := newHarness(t, nil)
	in := map[string]any{
		"text": "", "sources": []string{"gateway"}, "profile": "account",
		"filters": []map[string]any{{"field": "account", "op": "eq", "values": []string{"35"}}},
	}
	tests := []struct {
		mode, want, bin string
	}{
		{ModeProfile, " by http_method, route, api_key\n", ""},
		{ModeProfileTrend, "by bin(1m)", "1m"},
		{ModeProfileExceptions, "by exception_class", ""},
	}
	for _, tt := range tests {
		rec, env := h.do("POST", "/api/runs", scopeBody("production", hour, map[string]any{"input": in, "mode": tt.mode, "title": "Account 35"}))
		var run runResponse
		json.Unmarshal(env.Data, &run)
		if rec.Code != 200 || !strings.Contains(run.Query, tt.want) || run.Bin != tt.bin {
			t.Errorf("%s = %d %+v", tt.mode, rec.Code, run)
		}
	}
	// Only the profile's main query goes in the history.
	_, env := h.do("GET", "/api/history", nil)
	var hist []personal.HistoryEntry
	json.Unmarshal(env.Data, &hist)
	if len(hist) != 1 || hist[0].Title != "Account 35" {
		t.Errorf("history = %+v", hist)
	}
}
