//go:build desktop

package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// desktopBuild reports whether this binary includes the native window.
const desktopBuild = true

const (
	desktopAppID   = "io.github.akyrey.plumb"
	desktopName    = "plumb"
	windowWidth    = 1440
	windowHeight   = 900
	windowMinWidth = 900
	windowMinHeigh = 600
)

var errNoConfigChosen = errors.New("no team config folder chosen")

// The Wails runtime tells Go the page is ready; until then Wails holds
// back ExecJS, which is how plumb:// links reach an open window.
const (
	wailsRuntimePath = "/wails/runtime.js"
	wailsRuntimeTag  = `<script type="module" src="` + wailsRuntimePath + `"></script>`
)

// wailsRuntime serves only wailsRuntimePath (the bundled runtime script).
var wailsRuntime = application.BundledAssetFileServer(emptyFS{})

// startingPage is shown while the team config folder is being chosen.
const startingPage = `<!DOCTYPE html>
<html><head><meta charset="utf-8"><title>plumb</title>` + wailsRuntimeTag + `
<style>
body{margin:0;height:100vh;display:grid;place-items:center;font:14px -apple-system,system-ui,sans-serif;color:#666}
@media (prefers-color-scheme:dark){body{background:#1e1e1e;color:#999}}
</style></head>
<body><p>Choose your team config folder to start.</p></body></html>`

type emptyFS struct{}

func (emptyFS) Open(string) (fs.File, error) { return nil, fs.ErrNotExist }

// appIcon is the window and Dock icon when not running from the .app
// bundle (which has its own .icns). Rendered by `make icon`.
//
//go:embed appicon.png
var appIcon []byte

// desktopShell runs plumb in a native window. The API server is the same
// one `plumb serve` uses; Wails hands it the webview's requests directly,
// so no port is opened and nothing keeps running after the window closes.
type desktopShell struct {
	app       *application.App
	flags     serveFlags
	prefsPath string

	handler atomic.Pointer[http.Handler]

	mu         sync.Mutex
	window     *application.WebviewWindow
	pending    string // Trail fragment of a link that arrived before the window
	closeStore func()
	// bounds is the window frame to remember at exit; nil until known.
	bounds *windowBounds
}

func desktop(args []string) error {
	f, err := parseServe(args)
	if err != nil {
		return err
	}
	prefsPath, err := desktopPrefsPath()
	if err != nil {
		return err
	}
	logger, closeLog, err := desktopLogger()
	if err != nil {
		return err
	}
	defer closeLog()
	s := &desktopShell{flags: f, prefsPath: prefsPath}
	// Windows and Linux pass a clicked link as an argument on a cold start.
	if link, ok := findDeepLink(os.Args[1:]); ok {
		s.queueLink(link)
	}

	s.app = application.New(application.Options{
		Name:        desktopName,
		Description: "Drill into CloudWatch Logs Insights",
		Logger:      logger,
		Icon:        appIcon,
		// Quitting (Cmd+Q, last window closed) may end the process inside
		// Wails, so cleanup runs here rather than after Run returns.
		OnShutdown: s.shutdown,
		Assets:     application.AssetOptions{Handler: http.HandlerFunc(s.serveHTTP)},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: desktopAppID,
			// A second launch (a plumb:// link, or opening the app again)
			// is relayed here and then exits.
			OnSecondInstanceLaunch: func(d application.SecondInstanceData) {
				link, _ := findDeepLink(d.Args)
				s.openLink(link)
			},
		},
	})
	s.app.Menu.Set(s.menu())
	s.app.Event.OnApplicationEvent(events.Common.ApplicationLaunchedWithUrl, func(e *application.ApplicationEvent) {
		s.openLink(e.Context().URL())
	})
	s.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		// Dialogs block, so start outside the event callback.
		go s.start()
	})

	err = s.app.Run()
	s.shutdown()
	return err
}

func desktopLogger() (*slog.Logger, func(), error) {
	path, err := desktopLogPath()
	if err != nil {
		return nil, nil, err
	}
	return openDesktopLog(path)
}

func (s *desktopShell) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == wailsRuntimePath {
		wailsRuntime.ServeHTTP(w, r)
		return
	}
	h := s.handler.Load()
	if h == nil && r.URL.Path == "/" {
		// The window opens before the team config is chosen, because the
		// folder panel is a sheet on it.
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(startingPage))
		return
	}
	if h == nil {
		http.Error(w, "plumb is starting", http.StatusServiceUnavailable)
		return
	}
	(*h).ServeHTTP(w, r)
}

// start picks the team config, builds the server and opens the window.
func (s *desktopShell) start() {
	prefs, err := loadDesktopPrefs(s.prefsPath)
	if err != nil {
		slog.Warn("ignoring desktop prefs", "err", err)
	}
	if dir := desktopConfigDir(s.flags.config, prefs); dir != "" {
		slog.Info("loading team config", "dir", dir)
		if err := s.load(dir, false); err != nil {
			s.quitWith(err)
			return
		}
		s.openWindow(s.takeStartURL(), prefs.Window)
		return
	}

	// No folder yet. The panel must be a sheet on a window: on macOS a
	// panel with no parent window never reports the folder chosen (Wails
	// 3.1.0), so the window opens first, on the startingPage.
	w, ready := s.openWindow("/", prefs.Window)
	waitForPage(w, ready)
	slog.Info("asking for the team config folder")
	dir, err := s.chooseConfigDir(w)
	if err != nil {
		s.quitWith(err)
		return
	}
	slog.Info("loading team config", "dir", dir)
	if err := s.load(dir, true); err != nil {
		s.quitWith(err)
		return
	}
	w.SetURL(s.takeStartURL())
}

// load builds a server for the team config in dir and swaps it in,
// closing the previous one. A folder the user picked (remember) is saved
// once it loads; --config and $PLUMB_CONFIG are never written to the prefs.
func (s *desktopShell) load(dir string, remember bool) error {
	hooks := desktopHooks{openURL: s.app.Browser.OpenURL, extraHead: wailsRuntimeTag}
	srv, closeStore, err := newServer(context.Background(), s.flags, dir, hooks)
	if err != nil {
		return fmt.Errorf("load team config %s: %w", dir, err)
	}
	h := srv.Handler()
	s.handler.Store(&h)

	s.mu.Lock()
	previous := s.closeStore
	s.closeStore = closeStore
	s.mu.Unlock()
	if previous != nil {
		previous()
	}
	if !remember {
		return nil
	}
	remembered := func(p desktopPrefs) desktopPrefs {
		p.ConfigDir = dir
		return p
	}
	if err := updateDesktopPrefs(s.prefsPath, remembered); err != nil {
		slog.Warn("could not remember the team config folder", "err", err)
	}
	return nil
}

// chooseConfigDir asks for the team config folder in a sheet on parent.
func (s *desktopShell) chooseConfigDir(parent *application.WebviewWindow) (string, error) {
	d := s.app.Dialog.OpenFile()
	if parent != nil {
		d = d.AttachToWindow(parent)
	}
	dir, err := d.
		CanChooseDirectories(true).
		CanChooseFiles(false).
		SetTitle("Choose your team config folder").
		SetMessage("Pick the folder that contains plumb.yaml (your clone of the team config repo).").
		SetButtonText("Use This Folder").
		PromptForSingleSelection()
	if err != nil {
		return "", fmt.Errorf("choose team config folder: %w", err)
	}
	if dir == "" {
		return "", errNoConfigChosen
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", dir, err)
	}
	return abs, nil
}

// changeConfigDir lets the user switch team config without restarting.
func (s *desktopShell) changeConfigDir() {
	s.mu.Lock()
	parent := s.window
	s.mu.Unlock()
	dir, err := s.chooseConfigDir(parent)
	if errors.Is(err, errNoConfigChosen) {
		return
	}
	if err == nil {
		err = s.load(dir, true)
	}
	if err != nil {
		s.showError("Could not switch team config", err)
		return
	}
	s.mu.Lock()
	w := s.window
	s.mu.Unlock()
	if w != nil {
		w.SetURL("/")
	}
}

// takeStartURL returns the page to open: the Trail of a link that arrived
// before the team config was loaded, if any, else the start page.
func (s *desktopShell) takeStartURL() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	url := "/"
	if s.pending != "" {
		url += "#" + s.pending
		s.pending = ""
	}
	return url
}

// openWindow opens the main window at url, where it was last time (saved).
// ready is closed once the page has loaded.
func (s *desktopShell) openWindow(url string, saved *windowBounds) (*application.WebviewWindow, <-chan struct{}) {
	// Screens are queried outside the lock: it dispatches to the main thread.
	opts, place := s.windowOptions(url, saved)
	w := s.app.Window.NewWithOptions(opts)
	ready := make(chan struct{})
	var once sync.Once
	w.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
		once.Do(func() { close(ready) })
	})
	s.trackBounds(w)
	if place != nil {
		s.placeWhenReady(w, *place)
	}

	s.mu.Lock()
	s.window = w
	s.mu.Unlock()
	return w, ready
}

// waitForPage waits until w's page has loaded (or showDelay has passed)
// and makes sure w is visible, so a sheet can be attached to it.
func waitForPage(w *application.WebviewWindow, ready <-chan struct{}) {
	select {
	case <-ready:
	case <-time.After(showDelay):
		slog.Warn("window page did not report ready")
	}
	w.Show()
}

func (s *desktopShell) queueLink(link string) {
	frag, err := deepLinkFragment(link)
	if err != nil {
		slog.Warn("ignoring link", "link", link, "err", err)
		return
	}
	s.mu.Lock()
	s.pending = frag
	s.mu.Unlock()
}

// openLink shows the Trail of a plumb://open link. An empty or invalid
// link just brings the window forward.
func (s *desktopShell) openLink(link string) {
	frag := ""
	if link != "" {
		var err error
		if frag, err = deepLinkFragment(link); err != nil {
			slog.Warn("ignoring link", "link", link, "err", err)
		}
	}
	s.mu.Lock()
	w := s.window
	if w == nil || s.handler.Load() == nil {
		if frag != "" {
			s.pending = frag
		}
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()

	slog.Info("open link", "fragment", frag)
	if frag != "" {
		// The UI follows location changes (popstate), like Back/Forward.
		js, _ := json.Marshal("#" + frag)
		w.ExecJS("location.hash = " + string(js) + ";")
	}
	w.Restore()
	w.Show()
	w.Focus()
}

func (s *desktopShell) menu() *application.Menu {
	m := s.app.Menu.New()
	if runtime.GOOS == "darwin" {
		m.AddRole(application.AppMenu)
	}
	file := m.AddSubmenu("File")
	file.Add("New Query").SetAccelerator("CmdOrCtrl+N").OnClick(func(*application.Context) {
		s.dispatch(newQueryEvent)
	})
	file.AddSeparator()
	file.Add("Change Team Config Folder…").SetAccelerator("CmdOrCtrl+Shift+O").OnClick(func(*application.Context) {
		go s.changeConfigDir()
	})
	file.AddSeparator()
	// Cmd+W closes the current Trail step, like closing a tab.
	file.Add("Close Step").SetAccelerator("CmdOrCtrl+W").OnClick(func(*application.Context) {
		s.dispatch(closeStepEvent)
	})
	file.Add("Close Window").SetAccelerator("CmdOrCtrl+Shift+W").OnClick(func(*application.Context) {
		if w := s.app.Window.Current(); w != nil {
			w.Close()
		}
	})
	// The Edit menu is what makes Cmd+C / Cmd+V work inside the webview.
	m.AddRole(application.EditMenu)
	m.AddRole(application.ViewMenu)
	m.AddRole(application.WindowMenu)
	return m
}

// dispatch fires a window event in the current window's page.
func (s *desktopShell) dispatch(event string) {
	if w := s.app.Window.Current(); w != nil {
		w.ExecJS(dispatchJS(event))
	}
}

func (s *desktopShell) showError(title string, err error) {
	slog.Error(title, "err", err)
	s.app.Dialog.Error().SetTitle(title).SetMessage(err.Error()).Show()
}

func (s *desktopShell) quitWith(err error) {
	if !errors.Is(err, errNoConfigChosen) {
		s.showError("plumb could not start", err)
	}
	s.app.Quit()
}

func (s *desktopShell) shutdown() {
	s.saveBounds()
	s.mu.Lock()
	closeStore := s.closeStore
	s.closeStore = nil
	s.mu.Unlock()
	if closeStore != nil {
		closeStore()
	}
}
