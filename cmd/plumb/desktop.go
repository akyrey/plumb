//go:build desktop

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

var errNoConfigChosen = errors.New("no team config folder chosen")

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
	s := &desktopShell{flags: f, prefsPath: prefsPath}
	// Windows and Linux pass a clicked link as an argument on a cold start.
	if link, ok := findDeepLink(os.Args[1:]); ok {
		s.queueLink(link)
	}

	s.app = application.New(application.Options{
		Name:        desktopName,
		Description: "Drill into CloudWatch Logs Insights",
		Assets:      application.AssetOptions{Handler: probeHandler(s, http.HandlerFunc(s.serveHTTP))},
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

func (s *desktopShell) serveHTTP(w http.ResponseWriter, r *http.Request) {
	h := s.handler.Load()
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
	dir := desktopConfigDir(s.flags.config, prefs)
	if dir == "" {
		if dir, err = s.chooseConfigDir(); err != nil {
			s.quitWith(err)
			return
		}
	}
	if err := s.load(dir); err != nil {
		s.quitWith(err)
		return
	}
	s.openWindow()
}

// load builds a server for the team config in dir and swaps it in,
// closing the previous one. The folder is remembered once it loads.
func (s *desktopShell) load(dir string) error {
	srv, closeStore, err := newServer(context.Background(), s.flags, dir, s.app.Browser.OpenURL)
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
	if err := saveDesktopPrefs(s.prefsPath, desktopPrefs{ConfigDir: dir}); err != nil {
		slog.Warn("could not remember the team config folder", "err", err)
	}
	return nil
}

func (s *desktopShell) chooseConfigDir() (string, error) {
	dir, err := s.app.Dialog.OpenFile().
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
	return dir, nil
}

// changeConfigDir lets the user switch team config without restarting.
func (s *desktopShell) changeConfigDir() {
	dir, err := s.chooseConfigDir()
	if errors.Is(err, errNoConfigChosen) {
		return
	}
	if err == nil {
		err = s.load(dir)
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

func (s *desktopShell) openWindow() {
	s.mu.Lock()
	defer s.mu.Unlock()
	url := "/"
	if s.pending != "" {
		url += "#" + s.pending
		s.pending = ""
	}
	s.window = s.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     desktopName,
		Width:     windowWidth,
		Height:    windowHeight,
		MinWidth:  windowMinWidth,
		MinHeight: windowMinHeigh,
		URL:       url,
	})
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
	if w == nil {
		if frag != "" {
			s.pending = frag
		}
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()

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
	file.Add("Change Team Config Folder…").SetAccelerator("CmdOrCtrl+Shift+O").OnClick(func(*application.Context) {
		go s.changeConfigDir()
	})
	file.AddSeparator()
	file.Add("Close Window").SetAccelerator("CmdOrCtrl+W").OnClick(func(*application.Context) {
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
	s.mu.Lock()
	closeStore := s.closeStore
	s.closeStore = nil
	s.mu.Unlock()
	if closeStore != nil {
		closeStore()
	}
}
