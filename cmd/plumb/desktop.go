//go:build desktop

package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"runtime"
	"sync"
	"sync/atomic"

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

// The Wails runtime tells Go the page is ready; until then Wails holds
// back ExecJS, which is how plumb:// links reach an open window.
const (
	wailsRuntimePath = "/wails/runtime.js"
	wailsRuntimeTag  = `<script type="module" src="` + wailsRuntimePath + `"></script>`
)

// wailsRuntime serves only wailsRuntimePath (the bundled runtime script).
var wailsRuntime = application.BundledAssetFileServer(emptyFS{})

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
	if h == nil {
		http.Error(w, "plumb is starting", http.StatusServiceUnavailable)
		return
	}
	(*h).ServeHTTP(w, r)
}

// start builds the server and opens the window. The team config is set up
// in the UI (Team config… > Source); plumb starts with its own copy of the
// example config until then, so there is nothing to ask before the window.
func (s *desktopShell) start() {
	prefs, err := loadDesktopPrefs(s.prefsPath)
	if err != nil {
		slog.Warn("ignoring desktop prefs", "err", err)
	}
	// prefs.ConfigDir is the folder picked before sources existed: it
	// becomes the saved source the first time (openTeamConfig).
	hooks := desktopHooks{openURL: s.app.Browser.OpenURL, saveFile: s.saveFile, extraHead: wailsRuntimeTag}
	srv, closeStore, err := newServer(context.Background(), s.flags, prefs.ConfigDir, hooks)
	if err != nil {
		s.quitWith(fmt.Errorf("load team config: %w", err))
		return
	}
	h := srv.Handler()
	s.handler.Store(&h)
	s.mu.Lock()
	s.closeStore = closeStore
	s.mu.Unlock()
	s.openWindow(s.takeStartURL(), prefs.Window)
}

// takeStartURL returns the page to open: the Trail of a link that arrived
// before the server was ready, if any, else the start page.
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
func (s *desktopShell) openWindow(url string, saved *windowBounds) *application.WebviewWindow {
	// Screens are queried outside the lock: it dispatches to the main thread.
	opts, place := s.windowOptions(url, saved)
	w := s.app.Window.NewWithOptions(opts)
	s.trackBounds(w)
	if place != nil {
		s.placeWhenReady(w, *place)
	}

	s.mu.Lock()
	s.window = w
	s.mu.Unlock()
	return w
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
	file.Add("Team Config Source…").SetAccelerator("CmdOrCtrl+Shift+O").OnClick(func(*application.Context) {
		s.dispatch(teamConfigSourceEvent)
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

// exportFileMode is the permission of a saved export: logs may hold
// sensitive data, so only the owner can read it.
const exportFileMode = 0o600

// saveFile asks where to save an export, suggesting name, and writes
// content there. It reports false when the user cancels the dialog.
func (s *desktopShell) saveFile(name string, content []byte) (bool, error) {
	dialog := s.app.Dialog.SaveFile().
		SetFilename(name).
		CanCreateDirectories(true)
	if w := s.app.Window.Current(); w != nil {
		dialog = dialog.AttachToWindow(w)
	}
	path, err := dialog.PromptForSingleSelection()
	if err != nil {
		return false, fmt.Errorf("save dialog: %w", err)
	}
	if path == "" {
		return false, nil
	}
	if err := os.WriteFile(path, content, exportFileMode); err != nil {
		return false, err
	}
	return true, nil
}

func (s *desktopShell) showError(title string, err error) {
	slog.Error(title, "err", err)
	s.app.Dialog.Error().SetTitle(title).SetMessage(err.Error()).Show()
}

func (s *desktopShell) quitWith(err error) {
	s.showError("plumb could not start", err)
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
