package httpapi

import (
	"errors"
	"net/http"

	"github.com/akyrey/plumb/internal/config"
)

// Editing the team config (plumb.yaml) from the UI: a form for the common
// values and a text editor for the rest. Both check the result like
// `plumb validate` before writing, and refuse to overwrite a file that
// changed since it was read. plumb never commits: that is left to the user.
// A team config from a git repository is read-only (requireWritable).

// maxConfigBytes bounds the plumb.yaml the editor may save.
const maxConfigBytes = 512 << 10

// configSettingsView is what the settings form shows.
type configSettingsView struct {
	Path     string          `json:"path"`
	Version  string          `json:"version"`
	Settings config.Settings `json:"settings"`
}

type configSettingsInput struct {
	Version  string          `json:"version"`
	Settings config.Settings `json:"settings"`
}

// configFileView is plumb.yaml as text, for the editor.
type configFileView struct {
	Path    string `json:"path"`
	Version string `json:"version"`
	Text    string `json:"text"`
}

type configFileInput struct {
	Version string `json:"version"`
	Text    string `json:"text"`
}

func (s *Server) configDir() string {
	return s.state().cfg.Dir
}

func (s *Server) handleGetConfigSettings(w http.ResponseWriter, _ *http.Request) {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	dir := s.configDir()
	data, err := config.ReadMain(dir)
	if err != nil {
		fail(w, http.StatusInternalServerError, CodeConfig, err.Error())
		return
	}
	cfg, err := config.LoadWithMain(dir, data)
	if err != nil {
		// The form needs a valid file; the text editor can fix it.
		fail(w, http.StatusUnprocessableEntity, CodeConfig, err.Error())
		return
	}
	ok(w, configSettingsView{Path: config.MainPath(dir), Version: config.Version(data), Settings: config.SettingsOf(cfg)})
}

func (s *Server) handlePutConfigSettings(w http.ResponseWriter, r *http.Request) {
	var in configSettingsInput
	if !decode(w, r, &in) {
		return
	}
	s.configMu.Lock()
	defer s.configMu.Unlock()
	if !s.requireWritable(w) {
		return
	}
	dir := s.configDir()
	data, err := config.ReadMain(dir)
	if err != nil {
		fail(w, http.StatusInternalServerError, CodeConfig, err.Error())
		return
	}
	next, err := config.ApplySettings(data, in.Settings)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, CodeConfig, err.Error())
		return
	}
	cfg, saved := s.saveMain(w, dir, in.Version, next)
	if !saved {
		return
	}
	ok(w, configSettingsView{Path: config.MainPath(dir), Version: config.Version(next), Settings: config.SettingsOf(cfg)})
}

func (s *Server) handleGetConfigFile(w http.ResponseWriter, _ *http.Request) {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	dir := s.configDir()
	data, err := config.ReadMain(dir)
	if err != nil {
		fail(w, http.StatusInternalServerError, CodeConfig, err.Error())
		return
	}
	ok(w, configFileView{Path: config.MainPath(dir), Version: config.Version(data), Text: string(data)})
}

func (s *Server) handlePutConfigFile(w http.ResponseWriter, r *http.Request) {
	var in configFileInput
	if !decode(w, r, &in) {
		return
	}
	if len(in.Text) > maxConfigBytes {
		fail(w, http.StatusBadRequest, CodeBadRequest, "plumb.yaml is too large")
		return
	}
	s.configMu.Lock()
	defer s.configMu.Unlock()
	if !s.requireWritable(w) {
		return
	}
	dir := s.configDir()
	if _, saved := s.saveMain(w, dir, in.Version, []byte(in.Text)); !saved {
		return
	}
	ok(w, configFileView{Path: config.MainPath(dir), Version: config.Version([]byte(in.Text)), Text: in.Text})
}

// saveMain checks and writes plumb.yaml, then reloads the config. It
// writes the error response itself and reports whether it succeeded.
func (s *Server) saveMain(w http.ResponseWriter, dir, version string, data []byte) (*config.Config, bool) {
	cfg, err := config.SaveMain(dir, version, data)
	if errors.Is(err, config.ErrStale) {
		fail(w, http.StatusConflict, CodeConflict, err.Error())
		return nil, false
	}
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, CodeConfig, err.Error())
		return nil, false
	}
	if _, err := s.reload(); err != nil {
		fail(w, http.StatusUnprocessableEntity, CodeConfig, err.Error())
		return nil, false
	}
	return cfg, true
}
