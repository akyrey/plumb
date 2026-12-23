package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/akyrey/plumb/internal/awsx"
	"github.com/akyrey/plumb/internal/catalog"
	"github.com/akyrey/plumb/internal/config"
	"github.com/akyrey/plumb/internal/personal"
)

type bootstrap struct {
	Version       string           `json:"version"`
	Identity      *awsx.Identity   `json:"identity,omitempty"`
	IdentityError *errorBody       `json:"identityError,omitempty"`
	CanSignIn     bool             `json:"canSignIn"`
	CanConfigure  bool             `json:"canConfigure"`
	AWSSession    *sessionRef      `json:"awsSession,omitempty"`
	Config        configSummary    `json:"config"`
	ConfigError   string           `json:"configError,omitempty"`
	ConfigSource  sourceView       `json:"configSource"`
	Catalog       *catalog.Catalog `json:"catalog,omitempty"`
	CatalogError  *errorBody       `json:"catalogError,omitempty"`
	Favourites    []string         `json:"favourites"`
}

func errBody(err error) *errorBody {
	if errors.Is(err, awsx.ErrNotConfigured) {
		return &errorBody{Code: CodeNotConfigured, Message: err.Error()}
	}
	if errors.Is(err, awsx.ErrRoleNotChosen) {
		return &errorBody{Code: CodeRoleNotChosen, Message: awsx.ErrRoleNotChosen.Error()}
	}
	if errors.Is(err, awsx.ErrCredentials) {
		return &errorBody{Code: CodeCredentials, Message: err.Error()}
	}
	return &errorBody{Code: CodeUpstream, Message: err.Error()}
}

// handleBootstrap returns everything the UI needs on load. The team config is
// re-read each time so edits show up on refresh; if the new version is
// invalid the last good one is kept and the error reported.
func (s *Server) handleBootstrap(w http.ResponseWriter, r *http.Request) {
	var out bootstrap
	if _, err := s.reload(); err != nil {
		out.ConfigError = err.Error()
	}
	out.Config = summarize(s.state().cfg)
	out.ConfigSource = s.sourceView()
	out.Version = s.deps.Version
	out.CanSignIn = s.deps.Auth != nil
	out.CanConfigure = s.canConfigure()
	out.AWSSession = s.syncConnection(r.Context())

	if id, err := awsx.WhoAmI(r.Context(), s.deps.STS, s.region()); err != nil {
		out.IdentityError = errBody(err)
	} else {
		out.Identity = &id
	}
	if cat, err := s.catalog(r.Context(), r.URL.Query().Get("refresh") == "1"); err != nil {
		out.CatalogError = errBody(err)
	} else {
		out.Catalog = &cat
	}
	out.Favourites = []string{}
	if s.deps.Store != nil {
		if favs, err := s.deps.Store.Favourites(r.Context()); err == nil {
			out.Favourites = favs
		}
	}
	ok(w, out)
}

func (s *Server) handleCatalog(w http.ResponseWriter, r *http.Request) {
	cat, err := s.catalog(r.Context(), r.URL.Query().Get("refresh") == "1")
	if err != nil {
		failErr(w, err)
		return
	}
	ok(w, cat)
}

func (s *Server) handleReload(w http.ResponseWriter, _ *http.Request) {
	st, err := s.reload()
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, CodeConfig, err.Error())
		return
	}
	ok(w, summarize(st.cfg))
}

var queryIDRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,79}$`)

type saveQueryRequest struct {
	ID        string            `json:"id"`
	Query     config.SavedQuery `json:"query"`
	Overwrite bool              `json:"overwrite"`
}

// handleSaveQuery writes a Saved Query into the team config clone. It never
// touches git: committing and opening a PR is left to the user.
func (s *Server) handleSaveQuery(w http.ResponseWriter, r *http.Request) {
	var req saveQueryRequest
	if !decode(w, r, &req) {
		return
	}
	// Like the plumb.yaml editors: one write at a time, and the source
	// can't switch to a read-only one between the check and the write.
	s.configMu.Lock()
	defer s.configMu.Unlock()
	if !s.requireWritable(w) {
		return
	}
	if !queryIDRE.MatchString(req.ID) {
		fail(w, http.StatusBadRequest, CodeBadRequest, "id must be lowercase letters, digits and dashes (max 80)")
		return
	}
	st := s.state()
	candidate := *st.cfg
	req.Query.ID = req.ID
	candidate.Queries = append(withoutQuery(st.cfg.Queries, req.ID), req.Query)
	if err := config.Validate(&candidate); err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	path := filepath.Join(st.cfg.Dir, config.QueriesDir, req.ID+".yaml")
	if _, err := os.Stat(path); err == nil && !req.Overwrite {
		fail(w, http.StatusConflict, CodeConflict, fmt.Sprintf("a Saved Query named %s already exists", req.ID))
		return
	}
	// A .yml file with the same ID would make two queries share it.
	if _, err := os.Stat(strings.TrimSuffix(path, ".yaml") + ".yml"); err == nil {
		fail(w, http.StatusConflict, CodeConflict, fmt.Sprintf("queries/%s.yml already exists: rename or remove it first", req.ID))
		return
	}
	if err := writeQueryFile(path, req.Query); err != nil {
		failErr(w, err)
		return
	}
	if _, err := s.reload(); err != nil {
		fail(w, http.StatusUnprocessableEntity, CodeConfig, err.Error())
		return
	}
	ok(w, map[string]string{"id": req.ID, "path": path})
}

type editQueryRequest struct {
	Query config.SavedQuery `json:"query"`
}

// handleEditQuery changes an existing Saved Query in place, keeping its
// file, comments and follow-ups. Like handleSaveQuery it never touches git.
func (s *Server) handleEditQuery(w http.ResponseWriter, r *http.Request) {
	var req editQueryRequest
	if !decode(w, r, &req) {
		return
	}
	s.configMu.Lock()
	defer s.configMu.Unlock()
	if !s.requireWritable(w) {
		return
	}
	id := r.PathValue("id")
	path, err := config.EditQuery(s.state().cfg, id, req.Query)
	s.finishQueryChange(w, id, path, err)
}

// handleDeleteQuery removes a Saved Query's file. Like handleSaveQuery it
// never touches git.
func (s *Server) handleDeleteQuery(w http.ResponseWriter, r *http.Request) {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	if !s.requireWritable(w) {
		return
	}
	id := r.PathValue("id")
	path, err := config.DeleteQuery(s.state().cfg, id)
	s.finishQueryChange(w, id, path, err)
}

// finishQueryChange reports a refused change to a Saved Query, or loads the
// config again after one that was written.
func (s *Server) finishQueryChange(w http.ResponseWriter, id, path string, err error) {
	switch {
	case errors.Is(err, config.ErrQueryNotFound):
		fail(w, http.StatusNotFound, CodeNotFound, err.Error())
		return
	case errors.Is(err, config.ErrQueryStale), errors.Is(err, config.ErrQueryInUse):
		fail(w, http.StatusConflict, CodeConflict, err.Error())
		return
	case err != nil:
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	if _, err := s.reload(); err != nil {
		fail(w, http.StatusUnprocessableEntity, CodeConfig, err.Error())
		return
	}
	ok(w, map[string]string{"id": id, "path": path})
}

func withoutQuery(qs []config.SavedQuery, id string) []config.SavedQuery {
	out := make([]config.SavedQuery, 0, len(qs))
	for _, q := range qs {
		if q.ID != id {
			out = append(out, q)
		}
	}
	return out
}

func writeQueryFile(path string, q config.SavedQuery) error {
	data, err := yaml.MarshalWithOptions(q, yaml.UseLiteralStyleIfMultiline(true), yaml.OmitEmpty())
	if err != nil {
		return fmt.Errorf("encode saved query: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create queries dir: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("move into place %s: %w", path, err)
	}
	return nil
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	if !s.requireStore(w) {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > personal.HistoryLimit {
		limit = 100
	}
	h, err := s.deps.Store.History(r.Context(), limit)
	if err != nil {
		failErr(w, err)
		return
	}
	ok(w, h)
}

func (s *Server) handleTrails(w http.ResponseWriter, r *http.Request) {
	if !s.requireStore(w) {
		return
	}
	t, err := s.deps.Store.Trails(r.Context())
	if err != nil {
		failErr(w, err)
		return
	}
	ok(w, t)
}

type saveTrailRequest struct {
	Name  string `json:"name"`
	Trail string `json:"trail"`
}

func (s *Server) handleSaveTrail(w http.ResponseWriter, r *http.Request) {
	if !s.requireStore(w) {
		return
	}
	var req saveTrailRequest
	if !decode(w, r, &req) {
		return
	}
	t, err := s.deps.Store.SaveTrail(r.Context(), req.Name, req.Trail)
	if err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	ok(w, t)
}

func (s *Server) handleDeleteTrail(w http.ResponseWriter, r *http.Request) {
	if !s.requireStore(w) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, "invalid trail id")
		return
	}
	if err := s.deps.Store.DeleteTrail(r.Context(), id); err != nil {
		if errors.Is(err, personal.ErrNotFound) {
			fail(w, http.StatusNotFound, CodeNotFound, "trail not found")
			return
		}
		failErr(w, err)
		return
	}
	ok(w, map[string]bool{"deleted": true})
}

func (s *Server) handleFavourite(on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.requireStore(w) {
			return
		}
		if err := s.deps.Store.SetFavourite(r.Context(), r.PathValue("id"), on); err != nil {
			fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
			return
		}
		ok(w, map[string]bool{"favourite": on})
	}
}

func (s *Server) requireStore(w http.ResponseWriter) bool {
	if s.deps.Store == nil {
		fail(w, http.StatusServiceUnavailable, CodeConfig, "personal store is not available")
		return false
	}
	return true
}
