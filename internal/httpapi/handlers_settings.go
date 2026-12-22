package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/akyrey/plumb/internal/awsx"
)

// Connection is the AWS backend whose settings the UI can change.
type Connection interface {
	Settings() awsx.Settings
	Configure(awsx.Settings) error
	Reset()
	Region() string
}

// sessionRef names the AWS session in use, for the header.
type sessionRef struct {
	ID    string `json:"id"`
	Alias string `json:"alias"`
}

// sessionItem is one row of the sessions dialog.
type sessionItem struct {
	awsx.NamedSession
	// ReadOnly marks the team session, which is edited in plumb.yaml.
	ReadOnly bool `json:"readOnly,omitempty"`
	// RoleFixed marks a session whose account and role cannot be chosen:
	// the team session when plumb.yaml sets both.
	RoleFixed bool `json:"roleFixed,omitempty"`
}

// sessionsView is what the AWS sessions dialog shows.
type sessionsView struct {
	Sessions []sessionItem `json:"sessions"`
	// Active is the id of the session in use; empty when none is.
	Active string `json:"active"`
}

// sessionInput creates or edits a saved session.
type sessionInput struct {
	Alias    string        `json:"alias"`
	Settings awsx.Settings `json:"settings"`
	// Activate also switches to the session once saved.
	Activate bool `json:"activate"`
}

func (s *Server) canConfigure() bool {
	return s.deps.Connection != nil && s.deps.Store != nil
}

func (s *Server) requireConnection(w http.ResponseWriter) bool {
	if !s.canConfigure() {
		fail(w, http.StatusNotFound, CodeNotFound, "AWS sessions cannot be changed in this mode")
		return false
	}
	return true
}

// region is the region of the log groups currently queried.
func (s *Server) region() string {
	if s.deps.Connection != nil {
		return s.deps.Connection.Region()
	}
	return s.deps.Region
}

func (s *Server) teamSettings() awsx.Settings {
	return awsx.TeamSettings(s.state().cfg, s.deps.RegionFlag)
}

// syncConnection points the connection at the active session (it changes
// when sessions are edited, or when plumb.yaml's sso section does) and
// returns that session, or nil when none is set up.
func (s *Server) syncConnection(ctx context.Context) *sessionRef {
	if !s.canConfigure() {
		return nil
	}
	s.sessionsMu.Lock()
	defer s.sessionsMu.Unlock()
	return s.syncConnectionLocked(ctx)
}

func (s *Server) syncConnectionLocked(ctx context.Context) *sessionRef {
	l, err := awsx.LoadSessions(ctx, s.deps.Store)
	if err != nil {
		slog.Warn("could not read the AWS sessions", "err", err)
		return nil
	}
	active, found := l.ActiveSession(s.teamSettings())
	if err := s.applySettings(active.Settings); err != nil {
		slog.Warn("could not switch to the AWS session", "session", active.Alias, "err", err)
		return nil
	}
	if !found {
		return nil
	}
	return &sessionRef{ID: active.ID, Alias: active.Alias}
}

// applySettings switches the connection when settings differ from the
// current ones, and forgets the log groups found with the previous ones.
func (s *Server) applySettings(settings awsx.Settings) error {
	if settings == s.deps.Connection.Settings() {
		return nil
	}
	if settings.SSO.IsEmpty() {
		s.deps.Connection.Reset()
	} else if err := s.deps.Connection.Configure(settings); err != nil {
		return err
	}
	s.mu.Lock()
	s.cat = nil
	s.mu.Unlock()
	return nil
}

func (s *Server) sessionsView(l awsx.Sessions) sessionsView {
	team := s.teamSettings()
	items := make([]sessionItem, 0, len(l.Saved)+1)
	if !team.SSO.IsEmpty() {
		items = append(items, sessionItem{
			NamedSession: awsx.NamedSession{ID: awsx.TeamSessionID, Alias: awsx.TeamSessionAlias, Settings: l.TeamSettings(team)},
			ReadOnly:     true,
			RoleFixed:    team.SSO.HasRole(),
		})
	}
	for _, saved := range l.Saved {
		items = append(items, sessionItem{NamedSession: saved})
	}
	view := sessionsView{Sessions: items}
	if active, ok := l.ActiveSession(team); ok {
		view.Active = active.ID
	}
	return view
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	if !s.requireConnection(w) {
		return
	}
	l, err := awsx.LoadSessions(r.Context(), s.deps.Store)
	if err != nil {
		fail(w, http.StatusInternalServerError, CodeConfig, err.Error())
		return
	}
	ok(w, s.sessionsView(l))
}

// changeSessions applies change to the saved sessions, stores the result,
// switches the connection to the active session and answers with the list.
func (s *Server) changeSessions(w http.ResponseWriter, r *http.Request, change func(awsx.Sessions) (awsx.Sessions, error)) {
	s.sessionsMu.Lock()
	defer s.sessionsMu.Unlock()
	cur, err := awsx.LoadSessions(r.Context(), s.deps.Store)
	if err != nil {
		fail(w, http.StatusInternalServerError, CodeConfig, err.Error())
		return
	}
	next, err := change(cur)
	switch {
	case errors.Is(err, awsx.ErrSessionNotFound):
		fail(w, http.StatusNotFound, CodeNotFound, err.Error())
		return
	case errors.Is(err, awsx.ErrInvalidSession):
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	case err != nil:
		fail(w, http.StatusInternalServerError, CodeConfig, err.Error())
		return
	}
	if err := awsx.SaveSessions(r.Context(), s.deps.Store, next); err != nil {
		fail(w, http.StatusInternalServerError, CodeConfig, err.Error())
		return
	}
	s.syncConnectionLocked(r.Context())
	ok(w, s.sessionsView(next))
}

// putSession saves in and activates it when asked, or when no session is
// in use yet so that the first session works right away.
func (s *Server) putSession(l awsx.Sessions, id string, in sessionInput) (awsx.Sessions, error) {
	team := s.teamSettings()
	next, err := l.Put(awsx.NamedSession{ID: id, Alias: in.Alias, Settings: trimSettings(in.Settings)})
	if err != nil {
		return awsx.Sessions{}, err
	}
	if _, inUse := l.ActiveSession(team); in.Activate || !inUse {
		return next.Activate(id, team)
	}
	return next, nil
}

func (s *Server) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	if !s.requireConnection(w) {
		return
	}
	var in sessionInput
	if !decode(w, r, &in) {
		return
	}
	id, err := awsx.NewSessionID()
	if err != nil {
		fail(w, http.StatusInternalServerError, CodeConfig, err.Error())
		return
	}
	s.changeSessions(w, r, func(l awsx.Sessions) (awsx.Sessions, error) {
		return s.putSession(l, id, in)
	})
}

func (s *Server) handleUpdateSession(w http.ResponseWriter, r *http.Request) {
	if !s.requireConnection(w) {
		return
	}
	id := r.PathValue("id")
	if id == awsx.TeamSessionID {
		fail(w, http.StatusBadRequest, CodeBadRequest, "the team session is edited in the sso section of plumb.yaml")
		return
	}
	var in sessionInput
	if !decode(w, r, &in) {
		return
	}
	s.changeSessions(w, r, func(l awsx.Sessions) (awsx.Sessions, error) {
		if _, found := l.Find(id); !found {
			return awsx.Sessions{}, awsx.ErrSessionNotFound
		}
		return s.putSession(l, id, in)
	})
}

func (s *Server) handleDeleteSession(w http.ResponseWriter, r *http.Request) {
	if !s.requireConnection(w) {
		return
	}
	id := r.PathValue("id")
	if id == awsx.TeamSessionID {
		fail(w, http.StatusBadRequest, CodeBadRequest, "the team session comes from plumb.yaml: remove its sso section instead")
		return
	}
	s.changeSessions(w, r, func(l awsx.Sessions) (awsx.Sessions, error) {
		return l.Remove(id)
	})
}

func (s *Server) handleActivateSession(w http.ResponseWriter, r *http.Request) {
	if !s.requireConnection(w) {
		return
	}
	id := r.PathValue("id")
	s.changeSessions(w, r, func(l awsx.Sessions) (awsx.Sessions, error) {
		return l.Activate(id, s.teamSettings())
	})
}

// handleChooseRole sets the account and role of a session, picked after
// signing in. It works on the team session too: the choice is kept in the
// personal store and fills what plumb.yaml leaves empty.
func (s *Server) handleChooseRole(w http.ResponseWriter, r *http.Request) {
	if !s.requireConnection(w) {
		return
	}
	id := r.PathValue("id")
	var in awsx.RoleChoice
	if !decode(w, r, &in) {
		return
	}
	choice := awsx.RoleChoice{AccountID: strings.TrimSpace(in.AccountID), RoleName: strings.TrimSpace(in.RoleName)}
	s.changeSessions(w, r, func(l awsx.Sessions) (awsx.Sessions, error) {
		return l.ChooseRole(id, choice, s.teamSettings())
	})
}

func trimSettings(in awsx.Settings) awsx.Settings {
	out := in
	out.SSO.StartURL = strings.TrimSpace(in.SSO.StartURL)
	out.SSO.Region = strings.TrimSpace(in.SSO.Region)
	out.SSO.AccountID = strings.TrimSpace(in.SSO.AccountID)
	out.SSO.RoleName = strings.TrimSpace(in.SSO.RoleName)
	out.Region = strings.TrimSpace(in.Region)
	return out
}
