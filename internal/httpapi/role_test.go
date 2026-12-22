package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/akyrey/plumb/internal/awsx"
	"github.com/akyrey/plumb/internal/config"
)

func TestAccountAndRoleListing(t *testing.T) {
	h := newHarness(t, nil)
	h.auth.accounts = []awsx.Account{{ID: "210987654321", Name: "staging"}}
	h.auth.roles = map[string][]string{"210987654321": {"Admin", "ReadOnly"}}

	rec, env := h.do("GET", "/api/aws/accounts", nil)
	var accounts []awsx.Account
	json.Unmarshal(env.Data, &accounts)
	if rec.Code != http.StatusOK || len(accounts) != 1 || accounts[0].Name != "staging" {
		t.Fatalf("accounts: %d %s", rec.Code, env.Data)
	}

	rec, env = h.do("GET", "/api/aws/accounts/210987654321/roles", nil)
	var roles []string
	json.Unmarshal(env.Data, &roles)
	if rec.Code != http.StatusOK || len(roles) != 2 {
		t.Fatalf("roles: %d %s", rec.Code, env.Data)
	}

	if rec, _ := h.do("GET", "/api/aws/accounts/nope/roles", nil); rec.Code != http.StatusBadRequest {
		t.Errorf("malformed account id = %d, want 400", rec.Code)
	}

	h.auth.listErr = fmt.Errorf("list AWS accounts: %w", awsx.ErrCredentials)
	if rec, env := h.do("GET", "/api/aws/accounts", nil); rec.Code != http.StatusUnauthorized || env.Error.Code != CodeCredentials {
		t.Errorf("signed out: %d %+v, want 401 credentials", rec.Code, env.Error)
	}
}

func TestBootstrapReportsRoleNotChosen(t *testing.T) {
	h := newHarness(t, fmt.Errorf("get caller identity: failed to refresh cached credentials, %w", awsx.ErrRoleNotChosen))
	_, env := h.do("GET", "/api/bootstrap", nil)
	var b struct {
		IdentityError *errorBody `json:"identityError"`
	}
	json.Unmarshal(env.Data, &b)
	if b.IdentityError == nil || b.IdentityError.Code != CodeRoleNotChosen {
		t.Fatalf("identityError = %+v, want %s", b.IdentityError, CodeRoleNotChosen)
	}
}

func TestChooseRoleOnSavedSession(t *testing.T) {
	conn := &fakeConnection{}
	h := newHarnessWith(t, nil, conn)
	noRole := adminSettings()
	noRole.SSO.AccountID, noRole.SSO.RoleName = "", ""

	rec, env := h.do("POST", "/api/aws/sessions", sessionInput{Alias: "Later", Settings: noRole, Activate: true})
	v := readSessions(t, rec, env)
	later, _ := v.find("Later")
	if conn.settings.SSO.HasRole() {
		t.Fatalf("connection has a role before it was chosen: %+v", conn.settings.SSO)
	}

	rec, env = h.do("PUT", "/api/aws/sessions/"+later.ID+"/role", awsx.RoleChoice{AccountID: " 210987654321 ", RoleName: "Admin"})
	v = readSessions(t, rec, env)
	got, _ := v.find("Later")
	if got.Settings.SSO.AccountID != "210987654321" || conn.settings.SSO.RoleName != "Admin" {
		t.Errorf("after choosing: session %+v, connection %+v", got.Settings.SSO, conn.settings.SSO)
	}
}

func TestChooseRoleOnTeamSession(t *testing.T) {
	conn := &fakeConnection{}
	h := newHarnessWith(t, nil, conn)

	// plumb.yaml sets both: the team session's role can't be chosen.
	_, env0 := h.do("GET", "/api/aws/sessions", nil)
	var v0 sessionsView
	json.Unmarshal(env0.Data, &v0)
	if team, _ := v0.find(awsx.TeamSessionAlias); !team.RoleFixed {
		t.Errorf("team session with account and role in plumb.yaml: roleFixed = false")
	}
	if rec, _ := h.do("PUT", "/api/aws/sessions/team/role", awsx.RoleChoice{AccountID: "210987654321", RoleName: "Admin"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("choosing over plumb.yaml = %d, want 400", rec.Code)
	}

	path := filepath.Join(h.cfgDir, "plumb.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	stripped := regexp.MustCompile(`(?m)^  (accountId|roleName):.*\n`).ReplaceAll(data, nil)
	if err := os.WriteFile(path, stripped, 0o644); err != nil {
		t.Fatal(err)
	}
	h.do("GET", "/api/bootstrap", nil) // reloads plumb.yaml
	if conn.settings.SSO.HasRole() {
		t.Fatalf("team session still has a role: %+v", conn.settings.SSO)
	}

	rec, env := h.do("PUT", "/api/aws/sessions/team/role", awsx.RoleChoice{AccountID: "210987654321", RoleName: "Admin"})
	v := readSessions(t, rec, env)
	want := config.SSO{StartURL: exampleSSO.StartURL, Region: exampleSSO.Region, AccountID: "210987654321", RoleName: "Admin"}
	if team, _ := v.find(awsx.TeamSessionAlias); team.Settings.SSO != want || conn.settings.SSO != want || team.RoleFixed {
		t.Errorf("team session = %+v, connection = %+v, want %+v", team.Settings.SSO, conn.settings.SSO, want)
	}
	if after, _ := os.ReadFile(path); string(after) != string(stripped) {
		t.Error("choosing the team session's role wrote plumb.yaml")
	}
}
