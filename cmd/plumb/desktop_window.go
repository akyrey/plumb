//go:build desktop

package main

import (
	"log/slog"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// showDelay is how long a hidden window waits for its page before it is
// shown anyway (the page normally reports ready well within it).
const showDelay = 3 * time.Second

// windowOptions returns the main window's options. When the window was
// saved somewhere still visible it also returns that placement, and the
// window starts hidden so it can be placed before it appears.
func (s *desktopShell) windowOptions(url string, saved *windowBounds) (application.WebviewWindowOptions, *placement) {
	opts := application.WebviewWindowOptions{
		Title:     desktopName,
		Width:     windowWidth,
		Height:    windowHeight,
		MinWidth:  windowMinWidth,
		MinHeight: windowMinHeigh,
		URL:       url,
	}
	if saved == nil {
		return opts, nil
	}
	screens := s.app.Screen.GetAll()
	areas := make([]rect, len(screens))
	for i, sc := range screens {
		areas[i] = rect{X: sc.WorkArea.X, Y: sc.WorkArea.Y, Width: sc.WorkArea.Width, Height: sc.WorkArea.Height}
	}
	p, ok := placeWindow(*saved, areas, size{Width: windowMinWidth, Height: windowMinHeigh})
	if !ok {
		slog.Info("saved window position is off-screen, centring", "bounds", *saved)
		return opts, nil
	}
	opts.Hidden = true
	return opts, &p
}

// placeWhenReady moves a hidden window to p and shows it once the page is
// ready (or after showDelay). SetBounds takes the same frame and coordinate
// space Bounds reports, unlike the initial-position options, which treat X/Y
// as pixels on Retina screens and size the content area, not the frame.
func (s *desktopShell) placeWhenReady(w *application.WebviewWindow, p placement) {
	var once sync.Once
	place := func() {
		once.Do(func() {
			w.SetBounds(application.Rect{X: p.X, Y: p.Y, Width: p.Width, Height: p.Height})
			s.mu.Lock()
			s.bounds = &windowBounds{X: p.X, Y: p.Y, Width: p.Width, Height: p.Height, Maximised: p.Maximised}
			s.mu.Unlock()
			if p.Maximised {
				w.Maximise()
			}
			w.Show()
		})
	}
	w.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) { place() })
	time.AfterFunc(showDelay, place)
}

// trackBounds remembers the window's normal frame as it moves and resizes,
// and whether it is maximised on top of it. Full screen is not remembered.
func (s *desktopShell) trackBounds(w *application.WebviewWindow) {
	record := func(*application.WindowEvent) {
		if w.IsFullscreen() {
			return
		}
		maximised := w.IsMaximised()
		b := w.Bounds()
		s.mu.Lock()
		defer s.mu.Unlock()
		if maximised {
			if s.bounds != nil {
				s.bounds = &windowBounds{X: s.bounds.X, Y: s.bounds.Y, Width: s.bounds.Width, Height: s.bounds.Height, Maximised: true}
			}
			return
		}
		if b.Width > 0 && b.Height > 0 {
			s.bounds = &windowBounds{X: b.X, Y: b.Y, Width: b.Width, Height: b.Height}
		}
	}
	for _, e := range []events.WindowEventType{
		events.Common.WindowShow,
		events.Common.WindowRuntimeReady, // first frame, even if never moved
		events.Common.WindowDidMove,
		events.Common.WindowDidResize,
		events.Common.WindowMaximise,
		events.Common.WindowUnMaximise,
		events.Common.WindowClosing,
	} {
		w.OnWindowEvent(e, record)
	}
}

// saveBounds writes the last known window frame to the desktop prefs.
func (s *desktopShell) saveBounds() {
	s.mu.Lock()
	bounds := s.bounds
	s.mu.Unlock()
	if bounds == nil {
		return
	}
	err := updateDesktopPrefs(s.prefsPath, func(p desktopPrefs) desktopPrefs {
		p.Window = bounds
		return p
	})
	if err != nil {
		slog.Warn("could not remember the window position", "err", err)
	}
}
