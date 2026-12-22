package httpapi

import (
	"context"
	"net/http"

	"github.com/akyrey/plumb/internal/awsx"
	"github.com/akyrey/plumb/internal/config"
)

// Auth signs the user in and out of AWS SSO. It is nil in demo mode.
type Auth interface {
	BeginLogin(ctx context.Context) (awsx.LoginStatus, error)
	LoginStatus() awsx.LoginStatus
	Logout(ctx context.Context) error
	// Accounts and AccountRoles list what the signed-in user can open, to
	// choose the session's account and role after signing in.
	Accounts(ctx context.Context) ([]awsx.Account, error)
	AccountRoles(ctx context.Context, accountID string) ([]string, error)
}

// handleLogin starts an AWS SSO sign-in. The UI opens the returned
// verification URL and polls handleLoginStatus until it settles.
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !s.requireAuth(w) {
		return
	}
	st, err := s.deps.Auth.BeginLogin(r.Context())
	if err != nil {
		failErr(w, err)
		return
	}
	ok(w, st)
}

func (s *Server) handleLoginStatus(w http.ResponseWriter, _ *http.Request) {
	if !s.requireAuth(w) {
		return
	}
	ok(w, s.deps.Auth.LoginStatus())
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if !s.requireAuth(w) {
		return
	}
	if err := s.deps.Auth.Logout(r.Context()); err != nil {
		failErr(w, err)
		return
	}
	s.mu.Lock()
	s.cat = nil // log groups are rediscovered by the next identity
	s.mu.Unlock()
	ok(w, map[string]bool{"signedOut": true})
}

// handleAccounts lists the AWS accounts the signed-in user can open.
func (s *Server) handleAccounts(w http.ResponseWriter, r *http.Request) {
	if !s.requireAuth(w) {
		return
	}
	s.syncConnection(r.Context())
	accounts, err := s.deps.Auth.Accounts(r.Context())
	if err != nil {
		failErr(w, err)
		return
	}
	ok(w, accounts)
}

// handleAccountRoles lists the roles the signed-in user can assume in one account.
func (s *Server) handleAccountRoles(w http.ResponseWriter, r *http.Request) {
	if !s.requireAuth(w) {
		return
	}
	id := r.PathValue("id")
	if !config.ValidAccountID(id) {
		fail(w, http.StatusBadRequest, CodeBadRequest, "the account id must be 12 digits")
		return
	}
	s.syncConnection(r.Context())
	roles, err := s.deps.Auth.AccountRoles(r.Context(), id)
	if err != nil {
		failErr(w, err)
		return
	}
	ok(w, roles)
}

func (s *Server) requireAuth(w http.ResponseWriter) bool {
	if s.deps.Auth == nil {
		fail(w, http.StatusNotFound, CodeNotFound, "AWS SSO sign-in is not available in this mode")
		return false
	}
	return true
}
