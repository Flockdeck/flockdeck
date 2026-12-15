package main

import "github.com/wailsapp/wails/v3/pkg/application"

// geometry is where the window was and how large, in the system's
// device-independent pixels, and whether it filled the screen. A zero Width
// is none kept.
type geometry struct {
	X, Y, Width, Height int
	Maximised           bool `json:",omitempty"`
}

const (
	defaultWidth, defaultHeight = 1440, 900
	minWidth, minHeight         = 700, 500
	// gripWidth and gripHeight are how much of the window's top edge must be
	// on a screen to put it back there: enough to take hold of and drag.
	gripWidth, gripHeight = 120, 24
)

// screens is the work area of each screen, the part not under a taskbar or
// menu bar, and the primary screen's.
type screens struct {
	areas   []application.Rect
	primary application.Rect
}

func screensOf(all []*application.Screen) screens {
	var s screens
	for _, sc := range all {
		s.areas = append(s.areas, sc.WorkArea)
		if sc.IsPrimary || len(s.areas) == 1 {
			s.primary = sc.WorkArea
		}
	}
	return s
}

// place is where the window opens: where it last was, if enough of its top
// edge is still on a screen, kept within that screen; or else the default
// size, made to fit the primary screen, in its middle. Before the screens are
// known, it is where it last was, and false with none kept, for the system
// to place it.
func place(last geometry, on screens) (geometry, bool) {
	// A size the window could not have had is none kept: the file is
	// damaged, or not the app's.
	if last.Width < minWidth || last.Height < minHeight {
		last = geometry{Maximised: last.Maximised}
	}
	if len(on.areas) == 0 {
		if last.Width == 0 {
			return geometry{Width: defaultWidth, Height: defaultHeight}, false
		}
		return last, true
	}
	if last.Width != 0 {
		if area, ok := holding(last, on.areas); ok {
			g := within(last, area)
			g.Maximised = last.Maximised
			return g, true
		}
	}
	a := on.primary
	g := within(geometry{Width: min(defaultWidth, a.Width*9/10), Height: min(defaultHeight, a.Height*9/10)}, a)
	g.X, g.Y = a.X+(a.Width-g.Width)/2, a.Y+(a.Height-g.Height)/2
	g.Maximised = last.Maximised
	return g, true
}

// holding is the screen that has the most of g's top edge, if that is enough
// to take hold of.
func holding(g geometry, areas []application.Rect) (application.Rect, bool) {
	top := application.Rect{X: g.X, Y: g.Y, Width: g.Width, Height: gripHeight}
	best, most := application.Rect{}, 0
	for _, a := range areas {
		w, h := overlap(top.X, top.Width, a.X, a.Width), overlap(top.Y, top.Height, a.Y, a.Height)
		if w >= min(gripWidth, g.Width) && h >= gripHeight/2 && w*h > most {
			best, most = a, w*h
		}
	}
	return best, most > 0
}

// overlap is how much of the span from a, n long, lies in the one from b, m long.
func overlap(a, n, b, m int) int { return max(0, min(a+n, b+m)-max(a, b)) }

// within is g made no larger than the area and moved wholly into it, and no
// smaller than the window allows where the area has room.
func within(g geometry, a application.Rect) geometry {
	g.Width = max(min(g.Width, a.Width), min(minWidth, a.Width))
	g.Height = max(min(g.Height, a.Height), min(minHeight, a.Height))
	g.X = max(a.X, min(g.X, a.X+a.Width-g.Width))
	g.Y = max(a.Y, min(g.Y, a.Y+a.Height-g.Height))
	return g
}
