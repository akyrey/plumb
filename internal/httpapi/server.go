// Package httpapi exposes plumb's JSON API and serves the embedded UI.
package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/akyrey/plumb/internal/awsx"
	"github.com/akyrey/plumb/internal/catalog"
	"github.com/akyrey/plumb/internal/config"
	"github.com/akyrey/plumb/internal/configsource"
	"github.com/akyrey/plumb/internal/fields"
	"github.com/akyrey/plumb/internal/insights"
	"github.com/akyrey/plumb/internal/livetail"
	"github.com/akyrey/plumb/internal/personal"
	"github.com/akyrey/plumb/internal/query"
)

// TokenHeader carries the per-process session token on API calls.
const TokenHeader = "X-Plumb-Token"

// tailPath is the Server-Sent Events route for Live Tail.
const tailPath = "/api/tail"

// catalogTTL is how long discovered log groups are cached.
const catalogTTL = 5 * time.Minute

// LogsAPI is everything plumb needs from the CloudWatch Logs client.
type LogsAPI interface {
	catalog.Lister
	insights.API
}

// Deps are the server's collaborators.
type Deps struct {
	// Source is the team config to start with, ready on disk.
	Source configsource.Prepared
	// SourceError says why the source the user chose could not be used at
	// start, when Source is plumb's own config in its place.
	SourceError string
	// Sources switches the team config source from the UI; nil when it
	// cannot be changed.
	Sources SourceManager
	// Pinned is set when --config or $PLUMB_CONFIG chose the source, which
	// the UI then cannot change.
	Pinned bool
	Logs   LogsAPI
	STS    awsx.IdentityGetter
	Region string
	Store  *personal.Store
	Tail   livetail.Starter
	// Auth handles AWS SSO sign-in; nil when there is nothing to sign in to.
	Auth Auth
	// Connection lets the UI change the AWS settings; nil in demo mode.
	Connection Connection
	// RegionFlag is --region, which takes precedence in the team settings.
	RegionFlag string
	// UI is the built frontend; nil serves a placeholder page.
	UI  fs.FS
	Now func() time.Time
	// Token authenticates API calls; generated when empty.
	Token string
	// OpenURL opens a page in the system browser. Set only by the desktop
	// app, whose webview ignores window.open; nil in the browser.
	OpenURL func(url string) error
	// SaveFile asks where to save an export and writes content there,
	// reporting false when the user cancels. Set only by the desktop app,
	// whose webview drops <a download> clicks; nil in the browser.
	SaveFile func(name string, content []byte) (saved bool, err error)
	// ExtraHead is markup appended to index.html's <head>. The desktop app
	// uses it to load its webview runtime.
	ExtraHead string
	// Version is the running build's version, shown in the UI.
	Version string
}

// SourceManager makes team config sources available and remembers the
// one in use (configsource.Manager).
type SourceManager interface {
	Prepare(ctx context.Context, src configsource.Source, pull bool) (configsource.Prepared, error)
	Remember(ctx context.Context, src configsource.Source) error
}

// state is everything derived from one loaded team config.
type state struct {
	src        configsource.Prepared
	cfg        *config.Config
	compiler   *query.Compiler
	classifier *fields.Classifier
	runner     *insights.Service
	translator *livetail.Translator
}

// Server is the HTTP API.
type Server struct {
	deps Deps

	// sessionsMu serialises changes to the saved AWS sessions.
	sessionsMu sync.Mutex
	// configMu serialises writes to the team config made from the UI, and
	// keeps a source switch from landing between a write's read-only check
	// and the write. Taken before loadMu.
	configMu sync.Mutex
	// loadMu serialises reloading the team config and switching its
	// source, so a reload never brings back the source switched from.
	loadMu sync.Mutex
	// sourceMu serialises source switches and pulls, which can be slow.
	sourceMu sync.Mutex

	mu        sync.RWMutex
	st        *state
	cat       *catalog.Catalog
	catLoaded time.Time
	// sourceErr is Deps.SourceError until another source is picked.
	sourceErr string
}

// New loads the team config and returns a Server.
func New(deps Deps) (*Server, error) {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.Token == "" {
		tok, err := newToken()
		if err != nil {
			return nil, err
		}
		deps.Token = tok
	}
	s := &Server{deps: deps, sourceErr: deps.SourceError}
	if _, err := s.load(deps.Source); err != nil {
		return nil, err
	}
	return s, nil
}

// Token returns the session token the UI must send.
func (s *Server) Token() string { return s.deps.Token }

func newToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate session token: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// reload re-reads the team config. On error the previous state is kept.
func (s *Server) reload() (*state, error) {
	return s.load(s.state().src)
}

// load reads the team config of src and makes it the one in use. On error
// the previous state is kept.
func (s *Server) load(src configsource.Prepared) (*state, error) {
	s.loadMu.Lock()
	defer s.loadMu.Unlock()
	if cur := s.state(); cur != nil && cur.src.Source != src.Source {
		// A reload that started before a switch must not undo it.
		return cur, nil
	}
	return s.loadLocked(src)
}

// switchTo makes src the team config source in use, if its config is valid.
func (s *Server) switchTo(src configsource.Prepared) (*state, error) {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	s.loadMu.Lock()
	defer s.loadMu.Unlock()
	return s.loadLocked(src)
}

func (s *Server) loadLocked(src configsource.Prepared) (*state, error) {
	cfg, err := config.Load(src.Dir)
	if err != nil {
		return nil, err
	}
	cl := fields.NewClassifier(cfg)
	st := &state{
		src:        src,
		cfg:        cfg,
		compiler:   query.NewCompiler(cfg),
		classifier: cl,
		runner:     insights.NewService(s.deps.Logs, cl),
		translator: livetail.NewTranslator(cfg),
	}
	s.mu.Lock()
	if s.st != nil && !sameDiscovery(s.st.cfg, cfg) {
		s.cat = nil // pattern, Apps or Environments changed: rediscover
	}
	s.st = st
	s.mu.Unlock()
	return st, nil
}

// sameDiscovery reports whether two configs discover the same Catalog.
func sameDiscovery(a, b *config.Config) bool {
	return reflect.DeepEqual(a.Patterns(), b.Patterns()) &&
		reflect.DeepEqual(a.Apps, b.Apps) &&
		reflect.DeepEqual(a.Environments, b.Environments)
}

func (s *Server) state() *state {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.st
}

func (s *Server) sourceError() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.sourceErr
}

// catalog returns the cached Catalog, refreshing it when stale or forced.
func (s *Server) catalog(ctx context.Context, force bool) (catalog.Catalog, error) {
	s.mu.RLock()
	cached, at := s.cat, s.catLoaded
	s.mu.RUnlock()
	if cached != nil && !force && s.deps.Now().Sub(at) < catalogTTL {
		return *cached, nil
	}
	cat, err := catalog.Discover(ctx, s.deps.Logs, s.state().cfg)
	if err != nil {
		return catalog.Catalog{}, err
	}
	s.mu.Lock()
	s.cat, s.catLoaded = &cat, s.deps.Now()
	s.mu.Unlock()
	return cat, nil
}

// Handler returns the root HTTP handler.
func (s *Server) Handler() http.Handler {
	api := http.NewServeMux()
	api.HandleFunc("GET /api/bootstrap", s.handleBootstrap)
	api.HandleFunc("GET /api/catalog", s.handleCatalog)
	api.HandleFunc("POST /api/auth/login", s.handleLogin)
	api.HandleFunc("GET /api/auth/login", s.handleLoginStatus)
	api.HandleFunc("POST /api/auth/logout", s.handleLogout)
	api.HandleFunc("GET /api/aws/sessions", s.handleListSessions)
	api.HandleFunc("POST /api/aws/sessions", s.handleCreateSession)
	api.HandleFunc("PUT /api/aws/sessions/{id}", s.handleUpdateSession)
	api.HandleFunc("DELETE /api/aws/sessions/{id}", s.handleDeleteSession)
	api.HandleFunc("POST /api/aws/sessions/{id}/activate", s.handleActivateSession)
	api.HandleFunc("PUT /api/aws/sessions/{id}/role", s.handleChooseRole)
	api.HandleFunc("GET /api/aws/accounts", s.handleAccounts)
	api.HandleFunc("GET /api/aws/accounts/{id}/roles", s.handleAccountRoles)
	api.HandleFunc("POST /api/config/reload", s.handleReload)
	api.HandleFunc("GET /api/config/settings", s.handleGetConfigSettings)
	api.HandleFunc("PUT /api/config/settings", s.handlePutConfigSettings)
	api.HandleFunc("GET /api/config/file", s.handleGetConfigFile)
	api.HandleFunc("PUT /api/config/file", s.handlePutConfigFile)
	api.HandleFunc("GET /api/config/source", s.handleGetConfigSource)
	api.HandleFunc("PUT /api/config/source", s.handlePutConfigSource)
	api.HandleFunc("POST /api/config/source/pull", s.handlePullConfigSource)
	api.HandleFunc("POST /api/compile", s.handleCompile)
	api.HandleFunc("POST /api/runs", s.handleStartRun)
	api.HandleFunc("GET /api/runs/{id}", s.handlePollRun)
	api.HandleFunc("DELETE /api/runs/{id}", s.handleStopRun)
	api.HandleFunc("POST /api/request-sets", s.handleRequestSet)
	api.HandleFunc("POST /api/saved-queries", s.handleSaveQuery)
	api.HandleFunc("PUT /api/saved-queries/{id}", s.handleEditQuery)
	api.HandleFunc("DELETE /api/saved-queries/{id}", s.handleDeleteQuery)
	api.HandleFunc("POST /api/tail/preview", s.handleTailPreview)
	api.HandleFunc("GET "+tailPath, s.handleTail)
	api.HandleFunc("GET /api/history", s.handleHistory)
	api.HandleFunc("GET /api/trails", s.handleTrails)
	api.HandleFunc("POST /api/trails", s.handleSaveTrail)
	api.HandleFunc("DELETE /api/trails/{id}", s.handleDeleteTrail)
	api.HandleFunc("PUT /api/favourites/{id}", s.handleFavourite(true))
	api.HandleFunc("DELETE /api/favourites/{id}", s.handleFavourite(false))
	api.HandleFunc("POST /api/open-external", s.handleOpenExternal)
	api.HandleFunc("POST /api/save-file", s.handleSaveFile)

	root := http.NewServeMux()
	root.Handle("/api/", s.requireToken(api))
	root.Handle("/", s.uiHandler())
	return localOnly(root)
}

// localOnly rejects requests whose Host is not a loopback name, which
// defeats DNS-rebinding attacks against the local server.
func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if host != "localhost" && host != "127.0.0.1" && host != "::1" && host != "[::1]" {
			http.Error(w, "plumb only answers on localhost", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// requireToken checks the session token (header, or query param for
// EventSource which cannot set headers).
func (s *Server) requireToken(next http.Handler) http.Handler {
	want := []byte(s.deps.Token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get(TokenHeader)
		if got == "" && r.URL.Path == tailPath {
			// EventSource cannot set headers: only the SSE route accepts the
			// token as a query parameter.
			got = r.URL.Query().Get("token")
		}
		if subtle.ConstantTimeCompare([]byte(got), want) != 1 {
			fail(w, http.StatusUnauthorized, CodeUnauthorized, "missing or invalid session token: reload the page")
			return
		}
		next.ServeHTTP(w, r)
	})
}

const placeholderPage = `<!doctype html><meta charset="utf-8"><title>plumb</title>
<body style="font-family:system-ui;padding:2rem"><h1>plumb</h1>
<p>The UI was not built into this binary. Run <code>make build</code> (or <code>make dev</code> for development).</p>`

// uiHandler serves the SPA, injecting the session token into index.html.
func (s *Server) uiHandler() http.Handler {
	if s.deps.UI == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, placeholderPage)
		})
	}
	files := http.FileServerFS(s.deps.UI)
	index, err := fs.ReadFile(s.deps.UI, "index.html")
	if err != nil {
		slog.Error("embedded UI has no index.html", "err", err)
	}
	head := fmt.Sprintf(`<meta name="plumb-token" content="%s">`, s.deps.Token)
	if s.deps.OpenURL != nil {
		head += desktopMeta
	}
	head += s.deps.ExtraHead
	page := strings.Replace(string(index), "</head>", head+"</head>", 1)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/")
		if path != "" && path != "index.html" {
			if _, err := fs.Stat(s.deps.UI, path); err == nil {
				files.ServeHTTP(w, r)
				return
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		fmt.Fprint(w, page)
	})
}
