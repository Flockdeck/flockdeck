package main

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// A laptop at 150% has a 1280 by 720 work area, under the taskbar's 48, and a
// second screen to its right.
var (
	laptop  = application.Rect{X: 0, Y: 0, Width: 1280, Height: 672}
	monitor = application.Rect{X: 1280, Y: 0, Width: 2560, Height: 1400}
	both    = screens{areas: []application.Rect{laptop, monitor}, primary: laptop}
)

// The window opens where it was, on whichever screen that was, kept within
// that screen. Where that screen has gone, or only a sliver of the window was
// on one, it opens in the middle of the primary screen, at a size that fits.
func TestTheWindowOpensWhereItWasIfThatIsStillOnAScreen(t *testing.T) {
	for _, c := range []struct {
		name string
		last geometry
		on   screens
		want geometry
	}{
		{"first launch: the default size, made to fit, in the middle", geometry{}, both, geometry{X: 64, Y: 34, Width: 1152, Height: 604}},
		{"where it was on the second screen", geometry{X: 1500, Y: 100, Width: 1600, Height: 1000}, both, geometry{X: 1500, Y: 100, Width: 1600, Height: 1000}},
		{"maximised on the second screen", geometry{X: 1500, Y: 100, Width: 1600, Height: 1000, Maximised: true}, both, geometry{X: 1500, Y: 100, Width: 1600, Height: 1000, Maximised: true}},
		{"the second screen unplugged", geometry{X: 1500, Y: 100, Width: 1600, Height: 1000}, screens{areas: []application.Rect{laptop}, primary: laptop}, geometry{X: 64, Y: 34, Width: 1152, Height: 604}},
		{"only a corner on the screen", geometry{X: 1200, Y: 600, Width: 900, Height: 600}, screens{areas: []application.Rect{laptop}, primary: laptop}, geometry{X: 64, Y: 34, Width: 1152, Height: 604}},
		{"title bar above the screen", geometry{X: 100, Y: -500, Width: 900, Height: 600}, screens{areas: []application.Rect{laptop}, primary: laptop}, geometry{X: 64, Y: 34, Width: 1152, Height: 604}},
		{"larger than its screen now: made to fit it", geometry{X: 100, Y: 10, Width: 1800, Height: 1000}, both, geometry{X: 0, Y: 0, Width: 1280, Height: 672}},
		{"partly off the edge: moved onto it", geometry{X: 2900, Y: 50, Width: 1200, Height: 800}, both, geometry{X: 2640, Y: 50, Width: 1200, Height: 800}},
		{"screens not known yet: where it was", geometry{X: -3000, Y: 5, Width: 900, Height: 700}, screens{}, geometry{X: -3000, Y: 5, Width: 900, Height: 700}},
	} {
		got, placed := place(c.last, c.on)
		if got != c.want || !placed {
			t.Errorf("%s: %+v (placed %v), want %+v", c.name, got, placed, c.want)
		}
	}
	if g, placed := place(geometry{}, screens{}); placed || g.Width != defaultWidth {
		t.Errorf("first launch before the screens are known: %+v placed %v, want the default size for the system to place", g, placed)
	}
}

// Where the window was is kept across a restart.
func TestWhereTheWindowWasIsKept(t *testing.T) {
	dir := t.TempDir()
	g := geometry{X: 1500, Y: 100, Width: 1600, Height: 1000, Maximised: true}
	if err := newKeptFile(dir, "app-window.json", geometry{}).save(g); err != nil {
		t.Fatal(err)
	}
	if got := newKeptFile(dir, "app-window.json", geometry{}).load(); got != g {
		t.Errorf("kept %+v, want %+v", got, g)
	}
	if got := newKeptFile("", "app-window.json", geometry{}); got.save(g) != nil || got.load() != (geometry{}) {
		t.Error("with no state directory nothing is kept, and nothing fails")
	}
}

// A kept size smaller than the window allows, or below zero, is not used,
// whether or not the screens are known yet.
func TestAKeptSizeTheWindowCouldNotHaveIsNotUsed(t *testing.T) {
	on := screensOf(nil)
	for _, last := range []geometry{{X: 10, Y: 10, Width: -5, Height: 400}, {X: 10, Y: 10, Width: 800, Height: 3}} {
		if g, placed := place(last, on); placed || g.Width != defaultWidth || g.Height != defaultHeight {
			t.Errorf("before the screens are known, %+v opens as %+v, placed %v", last, g, placed)
		}
	}
}
