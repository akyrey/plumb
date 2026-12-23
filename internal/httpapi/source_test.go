package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/akyrey/plumb/internal/config"
	"github.com/akyrey/plumb/internal/configsource"
)

// fakeSources prepares sources from folders made in the test: git URLs map
// to folders through repos.
type fakeSources struct {
	repos       map[string]string
	revision    string
	syncErr     string
	rememberErr error
	remembered  []configsource.Source
}

func (f *fakeSources) Prepare(_ context.Context, src configsource.Source, _ bool) (configsource.Prepared, error) {
	switch src.Kind {
	case configsource.KindFolder:
		if _, err := os.Stat(config.MainPath(src.Path)); err != nil {
			return configsource.Prepared{}, errors.New("no plumb.yaml in " + src.Path)
		}
		return configsource.Prepared{Source: src, Dir: src.Path}, nil
	case configsource.KindGit:
		dir, ok := f.repos[src.URL]
		if !ok {
			return configsource.Prepared{}, errors.New("git clone: repository not found")
		}
		return configsource.Prepared{Source: src, Dir: dir, Revision: f.revision, SyncError: f.syncErr}, nil
	}
	return configsource.Prepared{}, errors.New("unsupported in the fake")
}

func (f *fakeSources) Remember(_ context.Context, src configsource.Source) error {
	if f.rememberErr != nil {
		return f.rememberErr
	}
	f.remembered = append(f.remembered, src)
	return nil
}

func sourceHarness(t *testing.T, sources *fakeSources) *harness {
	t.Helper()
	return newHarnessDeps(t, func(d *Deps) { d.Sources = sources })
}

func decodeSource(t *testing.T, env envelopeIn) sourceView {
	t.Helper()
	var v sourceView
	if err := json.Unmarshal(env.Data, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

const repoURL = "git@github.com:acme/team-config.git"

func TestSwitchToGitSourceMakesConfigReadOnly(t *testing.T) {
	repo := copyExampleConfig(t)
	sources := &fakeSources{repos: map[string]string{repoURL: repo}, revision: "abc1234"}
	h := sourceHarness(t, sources)

	rec, env := h.do("PUT", "/api/config/source", sourceInput{Source: configsource.Source{Kind: configsource.KindGit, URL: " " + repoURL + " "}})
	if rec.Code != http.StatusOK {
		t.Fatalf("switch: %d %s", rec.Code, rec.Body)
	}
	v := decodeSource(t, env)
	if !v.ReadOnly || v.Revision != "abc1234" || v.Dir != repo || v.Source.URL != repoURL || !v.CanChange {
		t.Errorf("view = %+v", v)
	}
	if len(sources.remembered) != 1 || sources.remembered[0].URL != repoURL {
		t.Errorf("remembered = %+v", sources.remembered)
	}

	// Every way of writing to the team config is refused.
	for _, req := range []struct{ method, path string }{
		{"PUT", "/api/config/settings"}, {"PUT", "/api/config/file"}, {"POST", "/api/saved-queries"},
		{"PUT", "/api/saved-queries/anything"}, {"DELETE", "/api/saved-queries/anything"},
	} {
		rec, env := h.do(req.method, req.path, map[string]any{})
		if rec.Code != http.StatusForbidden || env.Error == nil || env.Error.Code != CodeReadOnly {
			t.Errorf("%s %s = %d %s", req.method, req.path, rec.Code, rec.Body)
		}
	}
	// Reading still works.
	if rec, _ := h.do("GET", "/api/config/file", nil); rec.Code != http.StatusOK {
		t.Errorf("GET file = %d", rec.Code)
	}
	// The bootstrap reports the source.
	_, env = h.do("GET", "/api/bootstrap", nil)
	var boot struct {
		ConfigSource sourceView `json:"configSource"`
	}
	_ = json.Unmarshal(env.Data, &boot)
	if !boot.ConfigSource.ReadOnly || boot.ConfigSource.Source.Kind != configsource.KindGit {
		t.Errorf("bootstrap source = %+v", boot.ConfigSource)
	}
}

func TestSwitchRefusesInvalidSourceAndKeepsCurrent(t *testing.T) {
	broken := t.TempDir()
	if err := os.WriteFile(filepath.Join(broken, config.MainFile), []byte("logGroupPattern: nope\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sources := &fakeSources{}
	h := sourceHarness(t, sources)
	before := h.srv.state().src

	tests := []struct {
		name     string
		src      configsource.Source
		wantCode int
		wantMsg  string
	}{
		{"bad input", configsource.Source{Kind: configsource.KindGit, URL: "--upload-pack=x"}, http.StatusBadRequest, "not a git repository URL"},
		{"unreachable", configsource.Source{Kind: configsource.KindGit, URL: repoURL}, http.StatusUnprocessableEntity, "repository not found"},
		{"invalid config", configsource.Folder(broken), http.StatusUnprocessableEntity, "logGroupPattern"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, env := h.do("PUT", "/api/config/source", sourceInput{Source: tt.src})
			if rec.Code != tt.wantCode || env.Error == nil || !strings.Contains(env.Error.Message, tt.wantMsg) {
				t.Errorf("got %d %s", rec.Code, rec.Body)
			}
		})
	}
	if h.srv.state().src != before || len(sources.remembered) != 0 {
		t.Errorf("a refused source must change nothing: %+v, remembered %+v", h.srv.state().src, sources.remembered)
	}
}

func TestSwitchToFolderClearsStartError(t *testing.T) {
	other := copyExampleConfig(t)
	h := newHarnessDeps(t, func(d *Deps) {
		d.Sources = &fakeSources{}
		d.SourceError = "git clone: offline"
	})
	if v := h.srv.sourceView(); v.StartError == "" {
		t.Fatal("the start error must be reported")
	}
	rec, env := h.do("PUT", "/api/config/source", sourceInput{Source: configsource.Folder(other)})
	if rec.Code != http.StatusOK {
		t.Fatalf("switch: %d %s", rec.Code, rec.Body)
	}
	if v := decodeSource(t, env); v.StartError != "" || v.ReadOnly || v.Dir != other {
		t.Errorf("view = %+v", v)
	}
	if h.srv.state().cfg.Dir != other {
		t.Errorf("config not switched: %s", h.srv.state().cfg.Dir)
	}
}

func TestPinnedSourceCannotChange(t *testing.T) {
	h := newHarnessDeps(t, func(d *Deps) {
		d.Sources = &fakeSources{}
		d.Pinned = true
	})
	rec, env := h.do("PUT", "/api/config/source", sourceInput{Source: configsource.Managed()})
	if rec.Code != http.StatusForbidden || env.Error.Code != CodeReadOnly {
		t.Errorf("pinned = %d %s", rec.Code, rec.Body)
	}
	if v := h.srv.sourceView(); v.CanChange || !v.Pinned {
		t.Errorf("view = %+v", v)
	}
}

func TestPullGitSource(t *testing.T) {
	repo := copyExampleConfig(t)
	sources := &fakeSources{repos: map[string]string{repoURL: repo}, revision: "1111111"}
	h := sourceHarness(t, sources)
	if rec, _ := h.do("PUT", "/api/config/source", sourceInput{Source: configsource.Source{Kind: configsource.KindGit, URL: repoURL}}); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}

	// A new commit with a valid config is loaded.
	sources.revision = "2222222"
	main := config.MainPath(repo)
	data, _ := os.ReadFile(main)
	if err := os.WriteFile(main, []byte(strings.Replace(string(data), "requestSetCap: 200", "requestSetCap: 77", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	rec, env := h.do("POST", "/api/config/source/pull", nil)
	if rec.Code != http.StatusOK || decodeSource(t, env).Revision != "2222222" || h.srv.state().cfg.Guardrails.RequestSetCap != 77 {
		t.Fatalf("pull: %d %s", rec.Code, rec.Body)
	}

	// A commit with an invalid config is refused; the last good one stays.
	sources.revision = "3333333"
	if err := os.WriteFile(main, []byte("logGroupPattern: nope\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec, env = h.do("POST", "/api/config/source/pull", nil)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(env.Error.Message, "3333333") {
		t.Errorf("invalid commit: %d %s", rec.Code, rec.Body)
	}
	if h.srv.sourceView().Revision != "2222222" || h.srv.state().cfg.Guardrails.RequestSetCap != 77 {
		t.Error("the previous config must stay in use")
	}

	// Offline: reported, nothing changes.
	sources.syncErr = "git fetch: could not resolve host"
	rec, env = h.do("POST", "/api/config/source/pull", nil)
	if rec.Code != http.StatusBadGateway || !strings.Contains(env.Error.Message, "resolve host") {
		t.Errorf("offline: %d %s", rec.Code, rec.Body)
	}
}

func TestPullOtherSourcesRereads(t *testing.T) {
	h := sourceHarness(t, &fakeSources{})
	main := config.MainPath(h.cfgDir)
	data, _ := os.ReadFile(main)
	if err := os.WriteFile(main, []byte(strings.Replace(string(data), "requestSetCap: 200", "requestSetCap: 55", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if rec, _ := h.do("POST", "/api/config/source/pull", nil); rec.Code != http.StatusOK || h.srv.state().cfg.Guardrails.RequestSetCap != 55 {
		t.Errorf("reread: %d %s", rec.Code, rec.Body)
	}
}

func TestReloadDoesNotUndoASwitch(t *testing.T) {
	other := copyExampleConfig(t)
	h := sourceHarness(t, &fakeSources{})
	old := h.srv.state().src
	if _, err := h.srv.switchTo(configsource.Prepared{Source: configsource.Folder(other), Dir: other}); err != nil {
		t.Fatal(err)
	}
	// A reload that read the old source before the switch.
	st, err := h.srv.load(old)
	if err != nil || st.src.Dir != other || h.srv.state().src.Dir != other {
		t.Errorf("stale reload switched back: %+v, %v", h.srv.state().src, err)
	}
}

func TestSwitchIsUndoneWhenItCannotBeSaved(t *testing.T) {
	other := copyExampleConfig(t)
	h := sourceHarness(t, &fakeSources{rememberErr: errors.New("database is locked")})
	before := h.srv.state().src
	rec, env := h.do("PUT", "/api/config/source", sourceInput{Source: configsource.Folder(other)})
	if rec.Code != http.StatusInternalServerError || !strings.Contains(env.Error.Message, "locked") {
		t.Errorf("got %d %s", rec.Code, rec.Body)
	}
	if h.srv.state().src != before {
		t.Errorf("an unsaved switch must be undone, in use: %+v", h.srv.state().src)
	}
}
