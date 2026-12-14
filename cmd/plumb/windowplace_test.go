package main

import "testing"

func TestPlaceWindow(t *testing.T) {
	laptop := rect{X: 0, Y: 25, Width: 1512, Height: 920}         // primary, below the menu bar
	external := rect{X: 1512, Y: -300, Width: 2560, Height: 1415} // to the right, taller
	screens := []rect{laptop, external}
	minSize := size{Width: 900, Height: 600}

	for _, tc := range []struct {
		name    string
		saved   windowBounds
		screens []rect
		want    placement
		wantOK  bool
	}{
		{
			name:   "fits where it was",
			saved:  windowBounds{X: 100, Y: 80, Width: 1200, Height: 800},
			want:   placement{X: 100, Y: 80, Width: 1200, Height: 800},
			wantOK: true,
		},
		{
			name:   "on the external screen",
			saved:  windowBounds{X: 2000, Y: -200, Width: 1440, Height: 900},
			want:   placement{X: 2000, Y: -200, Width: 1440, Height: 900},
			wantOK: true,
		},
		{
			name:   "keeps maximised",
			saved:  windowBounds{X: 100, Y: 80, Width: 1200, Height: 800, Maximised: true},
			want:   placement{X: 100, Y: 80, Width: 1200, Height: 800, Maximised: true},
			wantOK: true,
		},
		{
			name:    "hanging off the edge is pulled back inside",
			saved:   windowBounds{X: 1000, Y: 600, Width: 1200, Height: 800},
			screens: []rect{laptop},
			want:    placement{X: 312, Y: 145, Width: 1200, Height: 800},
			wantOK:  true,
		},
		{
			name:    "too big for the screen now is shrunk to it",
			saved:   windowBounds{X: 0, Y: 0, Width: 3000, Height: 2000},
			screens: []rect{laptop},
			want:    placement{X: 0, Y: 25, Width: 1512, Height: 920},
			wantOK:  true,
		},
		{
			name:    "screen it was on is gone",
			saved:   windowBounds{X: 2000, Y: -200, Width: 1440, Height: 900},
			screens: []rect{laptop},
		},
		{
			name:    "barely visible is not enough",
			saved:   windowBounds{X: 1480, Y: 900, Width: 1200, Height: 800},
			screens: []rect{laptop},
		},
		{
			name:  "never saved",
			saved: windowBounds{},
		},
		{
			name:  "nonsense size",
			saved: windowBounds{X: 0, Y: 0, Width: 10, Height: 10},
		},
		{
			name:    "no screens reported",
			saved:   windowBounds{X: 100, Y: 80, Width: 1200, Height: 800},
			screens: []rect{},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := tc.screens
			if s == nil {
				s = screens
			}
			got, ok := placeWindow(tc.saved, s, minSize)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v (placement %+v)", ok, tc.wantOK, got)
			}
			if ok && got != tc.want {
				t.Errorf("placement = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestDesktopPrefsKeepWindowBounds(t *testing.T) {
	path := t.TempDir() + "/" + desktopPrefsFile
	if err := saveDesktopPrefs(path, desktopPrefs{ConfigDir: "/cfg"}); err != nil {
		t.Fatal(err)
	}
	bounds := windowBounds{X: 1, Y: 2, Width: 1300, Height: 700, Maximised: true}

	err := updateDesktopPrefs(path, func(p desktopPrefs) desktopPrefs {
		p.Window = &bounds
		return p
	})
	if err != nil {
		t.Fatal(err)
	}

	got, err := loadDesktopPrefs(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.ConfigDir != "/cfg" || got.Window == nil || *got.Window != bounds {
		t.Errorf("prefs = %+v (window %+v)", got, got.Window)
	}
}
