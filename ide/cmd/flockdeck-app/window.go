package main

import (
	"log"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/jmwri/flockdeck/internal/guard"
)

// appWindow is the app's one window onto the host's page. Closing it frees
// the page; the app, its tray and the host keep running, and Open makes it
// again. Commands for the page wait until it says it is ready. Its lock is
// never held while a window method runs: those wait on the GUI thread,
// which may itself be waiting for the lock, as the page's messages arrive
// there.
type appWindow struct {
	app *application.App
	// opened is told of each window made, for the badge, which belongs to a
	// window on Windows.
	opened func()
	// kept is where the window was when it last moved, for the next one made,
	// in this run or the next.
	kept keptFile[geometry]
	// closed is told each time the window is closed.
	closed func()
	// losing reports whether closing the window now would lose the page's
	// unsaved edits, and leave asks the person, reporting whether to close
	// it anyway. Nil asks nothing.
	losing func() bool
	leave  func() bool
	// closeAnyway lets the next close through, once the person said to.
	closeAnyway atomic.Bool

	// making keeps one window being made at a time. Making one waits on the
	// GUI thread, so Open, which takes it, is never called there.
	making sync.Mutex

	mu      sync.Mutex
	url     string // the page, or "" for html
	html    string // why there is no page
	w       *application.WebviewWindow
	ready   bool
	pending []command
	last    geometry    // as kept
	saving  *time.Timer // keeps a move only once it stops
}

// saveAfter is how long a window stays put before where it is is kept.
const saveAfter = time.Second

// Open shows the window, making it if it is closed, and brings it to the
// front. It is not called on the GUI thread.
func (a *appWindow) Open() {
	w, made := a.window()
	if w.IsMinimised() {
		w.UnMinimise()
	}
	w.Show()
	w.Focus()
	if made && a.opened != nil {
		a.opened()
	}
}

// start makes the window before the app runs, which shows it as it starts.
func (a *appWindow) start() { a.window() }

// window is the open window, made if there is none.
func (a *appWindow) window() (*application.WebviewWindow, bool) {
	a.making.Lock()
	defer a.making.Unlock()
	a.mu.Lock()
	w, url, html := a.w, a.url, a.html
	a.mu.Unlock()
	if w != nil {
		return w, false
	}
	options := application.WebviewWindowOptions{
		Title: "Flockdeck", MinWidth: minWidth, MinHeight: minHeight,
		BackgroundColour: application.NewRGB(0x17, 0x18, 0x1b),
		URL:              url,
		HTML:             html,
	}
	g, placed := place(a.lastPlace(), screensOf(a.app.Screen.GetAll()))
	options.Width, options.Height = g.Width, g.Height
	if placed {
		options.InitialPosition, options.X, options.Y = application.WindowXY, g.X, g.Y
	}
	if g.Maximised {
		options.StartState = application.WindowStateMaximised
	}
	w = a.app.Window.NewWithOptions(options)
	for _, e := range []events.WindowEventType{events.Common.WindowDidMove, events.Common.WindowDidResize} {
		w.OnWindowEvent(e, func(*application.WindowEvent) { a.keepLater(w) })
	}
	// The page's own question before it unloads is not asked when the
	// window closes, so the app asks it.
	w.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) { a.onClosing(e.Cancel, w.Close) })
	w.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
		a.keep(w)
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.w == w {
			a.w, a.ready, a.pending = nil, false, nil
		}
		if a.closed != nil {
			// Notifying waits on the GUI thread, which this is.
			guard.Go("telling the window closed", a.closed)
		}
	})
	a.mu.Lock()
	a.w, a.ready = w, false
	// The host's page may have moved while the window was being made.
	moved := a.url != url && a.url != ""
	url = a.url
	a.mu.Unlock()
	if moved {
		w.SetURL(url)
	}
	return w, true
}

// onClosing decides a close of the window, by the person or the system: it
// goes ahead, or, while it would lose unsaved edits, is cancelled and asked
// about, and close closes it once the person says to. Asking waits for the
// answer, so it is not done on the GUI thread the close comes on.
func (a *appWindow) onClosing(cancel, close func()) {
	if a.closeAnyway.Swap(false) || a.losing == nil || !a.losing() {
		return
	}
	cancel()
	guard.Go("asking before the window closes", func() {
		if a.leave() {
			a.closeAnyway.Store(true)
			close()
		}
	})
}

// lastPlace is where the window last was: as it moved in this run, or as
// kept from the one before.
func (a *appWindow) lastPlace() geometry {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.last.Width == 0 {
		a.last = a.kept.load()
	}
	return a.last
}

// keepLater keeps where w is once it has stayed there a moment, so that a
// drag across the screen is written once.
func (a *appWindow) keepLater(w *application.WebviewWindow) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.saving != nil {
		a.saving.Stop()
	}
	a.saving = time.AfterFunc(saveAfter, func() { a.keep(w) })
}

// keep keeps where w is, for the next window. Minimised or full screen says
// nothing of where it goes; maximised keeps the place it returns to.
func (a *appWindow) keep(w *application.WebviewWindow) {
	if w.IsMinimised() || w.IsFullscreen() {
		return
	}
	maximised := w.IsMaximised()
	var b application.Rect
	if !maximised {
		b = w.Bounds()
		if b.Width == 0 {
			return
		}
	}
	a.mu.Lock()
	g := a.last
	if maximised {
		g.Maximised = true
	} else {
		g = geometry{X: b.X, Y: b.Y, Width: b.Width, Height: b.Height}
	}
	same := g == a.last
	a.last = g
	a.mu.Unlock()
	if same {
		return
	}
	if err := a.kept.save(g); err != nil {
		log.Printf("window place: %v", err)
	}
}

// fit moves a window made before the screens were known onto one, if where
// it last was is no longer on any.
func (a *appWindow) fit() {
	a.mu.Lock()
	w := a.w
	a.mu.Unlock()
	if w == nil || w.IsMaximised() {
		return
	}
	b := w.Bounds()
	g, placed := place(geometry{X: b.X, Y: b.Y, Width: b.Width, Height: b.Height}, screensOf(a.app.Screen.GetAll()))
	if placed && (application.Rect{X: g.X, Y: g.Y, Width: g.Width, Height: g.Height}) != b {
		w.SetBounds(application.Rect{X: g.X, Y: g.Y, Width: g.Width, Height: g.Height})
	}
}

// Do opens the window and hands the page c, once it is ready. Where the
// window says why there is no host, opening it is all there is to do.
func (a *appWindow) Do(c command) {
	a.Open()
	a.mu.Lock()
	w, ready := a.w, a.ready
	if w != nil && !ready {
		a.pending = waiting(a.pending, c, a.url)
	}
	a.mu.Unlock()
	if w != nil && ready {
		w.ExecJS(commandScript(c))
	}
}

// waiting is the commands that wait for page to be ready once c is added:
// the latest of each kind. With no page, only the one that says why, there
// is nothing that will be ready, and none waits.
func waiting(pending []command, c command, page string) []command {
	if page == "" {
		return pending
	}
	pending = slices.DeleteFunc(pending, func(p command) bool { return p.Kind == c.Kind })
	return append(pending, c)
}

// Ready is told that the page has its sessions, and hands it the commands
// that waited.
func (a *appWindow) Ready(from application.Window) {
	a.mu.Lock()
	w := a.w
	if w == nil || from != application.Window(w) {
		a.mu.Unlock()
		return
	}
	a.ready = true
	pending := a.pending
	a.pending = nil
	a.mu.Unlock()
	for _, c := range pending {
		w.ExecJS(commandScript(c))
	}
}

// SetURL points the window at the host's page, as it is after the host
// started again. A window that is open loads it.
func (a *appWindow) SetURL(url string) {
	a.mu.Lock()
	if url == a.url {
		a.mu.Unlock()
		return
	}
	a.url, a.html = url, ""
	w := a.w
	if w != nil {
		a.ready = false
	}
	a.mu.Unlock()
	if w != nil {
		w.SetURL(url)
	}
}

// page is the host's page the window shows, or "" when it shows why there
// is none.
func (a *appWindow) page() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.url
}

// IsOpen reports whether the window is open.
func (a *appWindow) IsOpen() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.w != nil
}

// Focused reports whether the window is open, shown and has the focus.
func (a *appWindow) Focused() bool {
	a.mu.Lock()
	w := a.w
	a.mu.Unlock()
	return w != nil && w.IsVisible() && !w.IsMinimised() && w.IsFocused()
}
