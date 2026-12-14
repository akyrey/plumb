package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/akyrey/plumb/internal/awsx"
	"github.com/akyrey/plumb/internal/config"
)

// fakeConnection records the settings it is switched to.
type fakeConnection struct {
	settings   awsx.Settings
	configured int
}

func (f *fakeConnection) Settings() awsx.Settings { return f.settings }

func (f *fakeConnection) Configure(s awsx.Settings) error {
	if err := s.Validate(); err != nil {
		return err
	}
	f.settings = s
	f.configured++
	return nil
}

func (f *fakeConnection) Reset() { f.settings = awsx.Settings{} }

func (f *fakeConnection) Region() string { return f.settings.LogsRegion() }

// exampleSSO is the sso section of examples/team-config/plumb.yaml.
var exampleSSO = config.SSO{StartURL: "https://my-org.awsapps.com/start", Region: "eu-west-1", AccountID: "123456789012", RoleName: "ReadOnly"}

func adminSettings() awsx.Settings {
	return awsx.Settings{
		SSO:    config.SSO{StartURL: " https://other.awsapps.com/start ", Region: "us-east-1", AccountID: "210987654321", RoleName: "Admin"},
		Region: "us-west-2",
	}
}

func readSessions(t *testing.T, rec *httptest.ResponseRecorder, env envelopeIn) sessionsView {
	t.Helper()
	if env.Error != nil {
		t.Fatalf("HTTP %d: %+v", rec.Code, env.Error)
	}
	var v sessionsView
	if err := json.Unmarshal(env.Data, &v); err != nil {
		t.Fatalf("decode sessions: %v (%s)", err, env.Data)
	}
	return v
}

func (v sessionsView) find(alias string) (sessionItem, bool) {
	for _, s := range v.Sessions {
		if s.Alias == alias {
			return s, true
		}
	}
	return sessionItem{}, false
}

func TestSessionEndpoints(t *testing.T) {
	conn := &fakeConnection{}
	h := newHarnessWith(t, nil, conn)

	// The team session is in use until another one is activated.
	_, env := h.do("GET", "/api/bootstrap", nil)
	var boot struct {
		CanConfigure bool        `json:"canConfigure"`
		AWSSession   *sessionRef `json:"awsSession"`
	}
	json.Unmarshal(env.Data, &boot)
	if !boot.CanConfigure || boot.AWSSession == nil || boot.AWSSession.ID != awsx.TeamSessionID || conn.settings.SSO != exampleSSO {
		t.Fatalf("bootstrap: %+v settings=%+v", boot, conn.settings)
	}

	rec, env := h.do("GET", "/api/aws/sessions", nil)
	v := readSessions(t, rec, env)
	if len(v.Sessions) != 1 || !v.Sessions[0].ReadOnly || v.Active != awsx.TeamSessionID {
		t.Fatalf("list: %+v", v)
	}

	// Creating without activate keeps the team session in use.
	rec, env = h.do("POST", "/api/aws/sessions", sessionInput{Alias: "Admin", Settings: adminSettings()})
	v = readSessions(t, rec, env)
	admin, ok := v.find("Admin")
	if !ok || v.Active != awsx.TeamSessionID || admin.Settings.SSO.StartURL != "https://other.awsapps.com/start" {
		t.Fatalf("create: %+v", v)
	}

	rec, env = h.do("POST", "/api/aws/sessions/"+admin.ID+"/activate", nil)
	v = readSessions(t, rec, env)
	if v.Active != admin.ID || conn.Region() != "us-west-2" || conn.settings.SSO.RoleName != "Admin" {
		t.Fatalf("activate: %+v conn=%+v", v, conn.settings)
	}

	// Editing the active session switches the connection too.
	edited := adminSettings()
	edited.SSO.RoleName = "PowerUser"
	rec, env = h.do("PUT", "/api/aws/sessions/"+admin.ID, sessionInput{Alias: "Power", Settings: edited})
	v = readSessions(t, rec, env)
	if _, ok := v.find("Power"); !ok || conn.settings.SSO.RoleName != "PowerUser" {
		t.Fatalf("update: %+v conn=%+v", v, conn.settings)
	}

	// A bootstrap keeps the chosen session.
	_, env = h.do("GET", "/api/bootstrap", nil)
	json.Unmarshal(env.Data, &boot)
	if boot.AWSSession == nil || boot.AWSSession.Alias != "Power" {
		t.Errorf("bootstrap after switch: %+v", boot.AWSSession)
	}

	// Deleting the active session goes back to the team one.
	rec, env = h.do("DELETE", "/api/aws/sessions/"+admin.ID, nil)
	v = readSessions(t, rec, env)
	if v.Active != awsx.TeamSessionID || len(v.Sessions) != 1 || conn.settings.SSO != exampleSSO {
		t.Fatalf("delete: %+v conn=%+v", v, conn.settings)
	}
}

func TestCreateSessionActivate(t *testing.T) {
	conn := &fakeConnection{}
	h := newHarnessWith(t, nil, conn)
	rec, env := h.do("POST", "/api/aws/sessions", sessionInput{Alias: "Admin", Settings: adminSettings(), Activate: true})
	v := readSessions(t, rec, env)
	if admin, _ := v.find("Admin"); v.Active != admin.ID || conn.settings.SSO.RoleName != "Admin" {
		t.Fatalf("create+activate: %+v conn=%+v", v, conn.settings)
	}
}

func TestSessionEndpointErrors(t *testing.T) {
	conn := &fakeConnection{}
	h := newHarnessWith(t, nil, conn)
	bad := adminSettings()
	bad.SSO.AccountID = "12"
	h.do("POST", "/api/aws/sessions", sessionInput{Alias: "Admin", Settings: adminSettings()})

	tests := []struct {
		name, method, path string
		body               any
		status             int
		want               string
	}{
		{"invalid settings", "POST", "/api/aws/sessions", sessionInput{Alias: "X", Settings: bad}, http.StatusBadRequest, "accountId"},
		{"duplicate alias", "POST", "/api/aws/sessions", sessionInput{Alias: "admin", Settings: adminSettings()}, http.StatusBadRequest, "already exists"},
		{"missing alias", "POST", "/api/aws/sessions", sessionInput{Settings: adminSettings()}, http.StatusBadRequest, "alias"},
		{"update unknown", "PUT", "/api/aws/sessions/nope", sessionInput{Alias: "Y", Settings: adminSettings()}, http.StatusNotFound, "no such"},
		{"update team", "PUT", "/api/aws/sessions/team", sessionInput{Alias: "Y", Settings: adminSettings()}, http.StatusBadRequest, "plumb.yaml"},
		{"delete team", "DELETE", "/api/aws/sessions/team", nil, http.StatusBadRequest, "plumb.yaml"},
		{"delete unknown", "DELETE", "/api/aws/sessions/nope", nil, http.StatusNotFound, "no such"},
		{"activate unknown", "POST", "/api/aws/sessions/nope/activate", nil, http.StatusNotFound, "no such"},
	}
	for _, tt := range tests {
		rec, env := h.do(tt.method, tt.path, tt.body)
		if rec.Code != tt.status || env.Error == nil || !strings.Contains(env.Error.Message, tt.want) {
			t.Errorf("%s: %d %+v, want %d %q", tt.name, rec.Code, env.Error, tt.status, tt.want)
		}
	}
	if conn.settings.SSO != exampleSSO {
		t.Errorf("failed requests must not switch the connection: %+v", conn.settings)
	}
}

func TestSessionsUnavailableWithoutConnection(t *testing.T) {
	h := newHarness(t, nil)
	for _, c := range [][2]string{{"GET", "/api/aws/sessions"}, {"POST", "/api/aws/sessions"}, {"DELETE", "/api/aws/sessions/x"}, {"POST", "/api/aws/sessions/x/activate"}} {
		if rec, _ := h.do(c[0], c[1], sessionInput{}); rec.Code != http.StatusNotFound {
			t.Errorf("%v: %d, want 404", c, rec.Code)
		}
	}
}

func TestNotConfiguredErrorCode(t *testing.T) {
	h := newHarness(t, awsx.ErrNotConfigured)
	_, env := h.do("GET", "/api/bootstrap", nil)
	var boot struct {
		IdentityError *errorBody `json:"identityError"`
	}
	json.Unmarshal(env.Data, &boot)
	if boot.IdentityError == nil || boot.IdentityError.Code != CodeNotConfigured {
		t.Fatalf("identityError = %+v", boot.IdentityError)
	}
}
