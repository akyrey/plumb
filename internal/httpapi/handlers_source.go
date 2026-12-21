package httpapi

import (
	"fmt"
	"log/slog"
	"net/http"

	"github.com/akyrey/plumb/internal/configsource"
)

// Choosing where the team config comes from (docs/adr/0007): plumb's own
// folder, a folder of the user's, or a git repository plumb keeps pulled,
// which is read-only.

// sourceView describes the team config source in use.
type sourceView struct {
	Source configsource.Source `json:"source"`
	// Description names the source for people: a path or a repository.
	Description string `json:"description"`
	// Dir is the folder holding plumb.yaml.
	Dir string `json:"dir"`
	// ReadOnly is set for git sources: plumb refuses to edit them.
	ReadOnly bool `json:"readOnly"`
	// CanChange is false when --config or $PLUMB_CONFIG chose the source.
	CanChange bool   `json:"canChange"`
	Pinned    bool   `json:"pinned"`
	Revision  string `json:"revision,omitempty"`
	// SyncError says why the last pull failed; the previous one is in use.
	SyncError string `json:"syncError,omitempty"`
	// StartError says why the chosen source could not be used at start.
	StartError string `json:"startError,omitempty"`
}

type sourceInput struct {
	Source configsource.Source `json:"source"`
}

func (s *Server) sourceView() sourceView {
	src := s.state().src
	return sourceView{
		Source:      src.Source,
		Description: src.Source.Describe(),
		Dir:         src.Dir,
		ReadOnly:    src.Source.ReadOnly(),
		CanChange:   s.canChangeSource(),
		Pinned:      s.deps.Pinned,
		Revision:    src.Revision,
		SyncError:   src.SyncError,
		StartError:  s.sourceError(),
	}
}

func (s *Server) canChangeSource() bool {
	return s.deps.Sources != nil && !s.deps.Pinned
}

// requireWritable refuses to change a read-only team config. It writes the
// error response itself.
func (s *Server) requireWritable(w http.ResponseWriter) bool {
	src := s.state().src.Source
	if !src.ReadOnly() {
		return true
	}
	fail(w, http.StatusForbidden, CodeReadOnly, fmt.Sprintf(
		"the team config comes from %s and is read-only in plumb: change it in the repository, then pull", src.Describe()))
	return false
}

func (s *Server) handleGetConfigSource(w http.ResponseWriter, _ *http.Request) {
	ok(w, s.sourceView())
}

// handlePutConfigSource switches to another source, if its config is valid,
// and remembers it for next time.
func (s *Server) handlePutConfigSource(w http.ResponseWriter, r *http.Request) {
	if !s.canChangeSource() {
		fail(w, http.StatusForbidden, CodeReadOnly, "the team config was chosen with --config or $PLUMB_CONFIG: restart plumb without it to choose here")
		return
	}
	var in sourceInput
	if !decode(w, r, &in) {
		return
	}
	src, err := in.Source.Normalize()
	if err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	s.sourceMu.Lock()
	defer s.sourceMu.Unlock()
	prepared, err := s.deps.Sources.Prepare(r.Context(), src, true)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, CodeConfig, err.Error())
		return
	}
	previous := s.state().src
	if _, err := s.switchTo(prepared); err != nil {
		fail(w, http.StatusUnprocessableEntity, CodeConfig, fmt.Sprintf("%s: %s", src.Describe(), err))
		return
	}
	if err := s.deps.Sources.Remember(r.Context(), src); err != nil {
		// Not saved, so not in use either: the next start would differ.
		slog.Error("remember team config source", "err", err)
		if _, rerr := s.switchTo(previous); rerr != nil {
			slog.Error("switch back to the previous team config source", "err", rerr)
		}
		fail(w, http.StatusInternalServerError, CodeConfig, err.Error())
		return
	}
	s.mu.Lock()
	s.sourceErr = ""
	s.mu.Unlock()
	slog.Info("team config source changed", "source", src.Describe())
	ok(w, s.sourceView())
}

// handlePullConfigSource fetches the latest commit of a git source and
// loads it; other sources are just re-read from disk.
func (s *Server) handlePullConfigSource(w http.ResponseWriter, r *http.Request) {
	s.sourceMu.Lock()
	defer s.sourceMu.Unlock()
	current := s.state().src
	if current.Source.Kind != configsource.KindGit || s.deps.Sources == nil {
		if _, err := s.reload(); err != nil {
			fail(w, http.StatusUnprocessableEntity, CodeConfig, err.Error())
			return
		}
		ok(w, s.sourceView())
		return
	}
	prepared, err := s.deps.Sources.Prepare(r.Context(), current.Source, true)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, CodeConfig, err.Error())
		return
	}
	if prepared.SyncError != "" {
		fail(w, http.StatusBadGateway, CodeUpstream, prepared.SyncError)
		return
	}
	if _, err := s.switchTo(prepared); err != nil {
		fail(w, http.StatusUnprocessableEntity, CodeConfig, fmt.Sprintf(
			"commit %s has an invalid team config, so the previous one is still in use: %s", prepared.Revision, err))
		return
	}
	ok(w, s.sourceView())
}
