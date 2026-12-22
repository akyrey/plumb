package httpapi

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/akyrey/plumb/internal/config"
)

func getSettings(t *testing.T, h *harness) configSettingsView {
	t.Helper()
	rec, env := h.do("GET", "/api/config/settings", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET settings: %d %s", rec.Code, rec.Body)
	}
	var v configSettingsView
	if err := json.Unmarshal(env.Data, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestConfigSettingsRoundTrip(t *testing.T) {
	h := newHarness(t, nil)
	v := getSettings(t, h)
	if v.Settings.Guardrails.ConfirmRangeOver != "7d" || v.Version == "" {
		t.Fatalf("view = %+v", v)
	}
	v.Settings.Guardrails.RequestSetCap = 321
	rec, _ := h.do("PUT", "/api/config/settings", configSettingsInput{Version: v.Version, Settings: v.Settings})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT settings: %d %s", rec.Code, rec.Body)
	}
	data, _ := os.ReadFile(filepath.Join(h.cfgDir, "plumb.yaml"))
	if !strings.Contains(string(data), "requestSetCap: 321") || !strings.Contains(string(data), "# Team configuration for plumb") {
		t.Errorf("plumb.yaml =\n%s", data)
	}
	if got := h.srv.state().cfg.Guardrails.RequestSetCap; got != 321 {
		t.Errorf("config not reloaded: requestSetCap = %d", got)
	}
}

func TestConfigSettingsRejectsStaleVersion(t *testing.T) {
	h := newHarness(t, nil)
	v := getSettings(t, h)
	rec, _ := h.do("PUT", "/api/config/settings", configSettingsInput{Version: "old", Settings: v.Settings})
	if rec.Code != http.StatusConflict {
		t.Errorf("stale = %d %s", rec.Code, rec.Body)
	}
}

func TestConfigSettingsRejectsInvalidValues(t *testing.T) {
	h := newHarness(t, nil)
	v := getSettings(t, h)
	before, _ := os.ReadFile(filepath.Join(h.cfgDir, "plumb.yaml"))
	v.Settings.LogGroupPatterns = []config.LogGroupPattern{{Pattern: "/no/placeholders"}}
	rec, env := h.do("PUT", "/api/config/settings", configSettingsInput{Version: v.Version, Settings: v.Settings})
	if rec.Code != http.StatusUnprocessableEntity || env.Error == nil || !strings.Contains(env.Error.Message, "logGroupPattern") {
		t.Errorf("invalid = %d %s", rec.Code, rec.Body)
	}
	after, _ := os.ReadFile(filepath.Join(h.cfgDir, "plumb.yaml"))
	if string(after) != string(before) {
		t.Error("an invalid config must not be written")
	}
}

func TestConfigFileRoundTrip(t *testing.T) {
	h := newHarness(t, nil)
	rec, env := h.do("GET", "/api/config/file", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET file: %d %s", rec.Code, rec.Body)
	}
	var v configFileView
	if err := json.Unmarshal(env.Data, &v); err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(v.Text, "requestSetCap: 200", "requestSetCap: 150", 1)
	rec, _ = h.do("PUT", "/api/config/file", configFileInput{Version: v.Version, Text: text})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT file: %d %s", rec.Code, rec.Body)
	}
	if got := h.srv.state().cfg.Guardrails.RequestSetCap; got != 150 {
		t.Errorf("requestSetCap = %d", got)
	}
	// The old version is now stale.
	rec, _ = h.do("PUT", "/api/config/file", configFileInput{Version: v.Version, Text: v.Text})
	if rec.Code != http.StatusConflict {
		t.Errorf("stale = %d", rec.Code)
	}
}

func TestConfigFileRejectsBrokenYAML(t *testing.T) {
	h := newHarness(t, nil)
	_, env := h.do("GET", "/api/config/file", nil)
	var v configFileView
	_ = json.Unmarshal(env.Data, &v)
	rec, _ := h.do("PUT", "/api/config/file", configFileInput{Version: v.Version, Text: v.Text + "\nbogusKey: 1\n"})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("unknown key = %d %s", rec.Code, rec.Body)
	}
	rec, _ = h.do("PUT", "/api/config/file", configFileInput{Version: v.Version, Text: strings.Repeat("x", maxConfigBytes+1)})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("too large = %d", rec.Code)
	}
}
