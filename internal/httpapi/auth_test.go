package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"testing"

	"github.com/akyrey/plumb/internal/awsx"
)

type fakeAuth struct {
	mu        sync.Mutex
	status    awsx.LoginStatus
	beginErr  error
	loggedOut bool
	accounts  []awsx.Account
	roles     map[string][]string
	listErr   error
}

func (f *fakeAuth) Accounts(context.Context) ([]awsx.Account, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.accounts, f.listErr
}

func (f *fakeAuth) AccountRoles(_ context.Context, id string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.roles[id], f.listErr
}

func (f *fakeAuth) BeginLogin(context.Context) (awsx.LoginStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.beginErr != nil {
		return awsx.LoginStatus{}, f.beginErr
	}
	f.status = awsx.LoginStatus{State: awsx.LoginPending, UserCode: "ABCD-EFGH", VerificationURL: "https://device.example/?user_code=ABCD-EFGH"}
	return f.status, nil
}

func (f *fakeAuth) LoginStatus() awsx.LoginStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.status.State == "" {
		return awsx.LoginStatus{State: awsx.LoginIdle}
	}
	return f.status
}

func (f *fakeAuth) Logout(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.loggedOut = true
	f.status = awsx.LoginStatus{}
	return nil
}

func TestLoginFlowEndpoints(t *testing.T) {
	h := newHarness(t, nil)

	rec, env := h.do("POST", "/api/auth/login", nil)
	var st awsx.LoginStatus
	json.Unmarshal(env.Data, &st)
	if rec.Code != http.StatusOK || st.State != awsx.LoginPending || st.UserCode != "ABCD-EFGH" {
		t.Fatalf("login: %d %+v", rec.Code, st)
	}

	_, env = h.do("GET", "/api/auth/login", nil)
	json.Unmarshal(env.Data, &st)
	if st.State != awsx.LoginPending {
		t.Errorf("status = %+v", st)
	}

	rec, _ = h.do("POST", "/api/auth/logout", nil)
	if rec.Code != http.StatusOK || !h.auth.loggedOut {
		t.Errorf("logout: %d, loggedOut %v", rec.Code, h.auth.loggedOut)
	}
}

func TestLoginFailureIsReported(t *testing.T) {
	h := newHarness(t, nil)
	h.auth.beginErr = errors.New("start AWS SSO sign-in: no such start URL")
	rec, env := h.do("POST", "/api/auth/login", nil)
	if rec.Code != http.StatusBadGateway || env.Error == nil {
		t.Fatalf("login: %d %+v", rec.Code, env.Error)
	}
}

func TestBootstrapSaysWhetherSignInIsAvailable(t *testing.T) {
	h := newHarness(t, nil)
	_, env := h.do("GET", "/api/bootstrap", nil)
	var b struct{ CanSignIn bool }
	json.Unmarshal(env.Data, &b)
	if !b.CanSignIn {
		t.Error("canSignIn = false with an Auth configured")
	}
}

func TestBootstrapReportsTheVersion(t *testing.T) {
	h := newHarness(t, nil)
	h.srv.deps.Version = "v1.2.3"
	_, env := h.do("GET", "/api/bootstrap", nil)
	var b struct{ Version string }
	if err := json.Unmarshal(env.Data, &b); err != nil {
		t.Fatal(err)
	}
	if b.Version != "v1.2.3" {
		t.Errorf("version = %q, want v1.2.3", b.Version)
	}
}

func TestAuthEndpointsWithoutAuth(t *testing.T) {
	h := newHarness(t, nil)
	h.srv.deps.Auth = nil
	h.h = h.srv.Handler()
	for _, tc := range []struct{ method, path string }{
		{"POST", "/api/auth/login"}, {"GET", "/api/auth/login"}, {"POST", "/api/auth/logout"},
	} {
		if rec, _ := h.do(tc.method, tc.path, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s = %d, want 404", tc.method, tc.path, rec.Code)
		}
	}
}
