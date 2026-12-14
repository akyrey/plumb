package main

// Window size and position memory for the desktop app. Coordinates are the
// Wails canonical space: logical points, Y down, (0,0) at the top-left of
// the primary screen (what Window.Bounds and Screen.WorkArea use).

// minVisible is how much of a saved window must still be on some screen
// for plumb to put it back there; otherwise it opens centred. It keeps the
// title bar reachable after a monitor is unplugged.
const (
	minVisibleWidth  = 200
	minVisibleHeight = 100
)

// windowBounds is what desktop.json remembers: the last normal (not
// maximised) frame, and whether the window was maximised on top of it.
type windowBounds struct {
	X         int  `json:"x"`
	Y         int  `json:"y"`
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	Maximised bool `json:"maximised,omitempty"`
}

type rect struct{ X, Y, Width, Height int }

type size struct{ Width, Height int }

// placement is the frame to give the window (Window.SetBounds) and
// whether to maximise it afterwards.
type placement struct {
	X, Y          int
	Width, Height int
	Maximised     bool
}

// placeWindow puts a saved frame back on the screen showing most of it,
// shrunk and moved to fit inside that screen's work area. It reports false
// when there is nothing usable to restore.
func placeWindow(saved windowBounds, workAreas []rect, minSize size) (placement, bool) {
	if saved.Width < minSize.Width || saved.Height < minSize.Height {
		return placement{}, false
	}
	frame := rect{X: saved.X, Y: saved.Y, Width: saved.Width, Height: saved.Height}
	best, bestArea := -1, 0
	for i, wa := range workAreas {
		w, h := overlap(frame, wa)
		if w < minVisibleWidth || h < minVisibleHeight {
			continue
		}
		if w*h > bestArea {
			best, bestArea = i, w*h
		}
	}
	if best < 0 {
		return placement{}, false
	}
	wa := workAreas[best]
	width, height := min(saved.Width, wa.Width), min(saved.Height, wa.Height)
	x := clamp(saved.X, wa.X, wa.X+wa.Width-width)
	y := clamp(saved.Y, wa.Y, wa.Y+wa.Height-height)
	return placement{X: x, Y: y, Width: width, Height: height, Maximised: saved.Maximised}, true
}

// overlap returns the width and height of the intersection of a and b.
func overlap(a, b rect) (int, int) {
	w := min(a.X+a.Width, b.X+b.Width) - max(a.X, b.X)
	h := min(a.Y+a.Height, b.Y+b.Height) - max(a.Y, b.Y)
	return max(w, 0), max(h, 0)
}

func clamp(v, lo, hi int) int {
	return max(lo, min(v, hi))
}
