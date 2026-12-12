package main

import (
	"slices"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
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

	// making keeps one window being made at a time. Making one waits on the
	// GUI thread, so Open, which takes it, is never called there.
	making sync.Mutex

	mu      sync.Mutex
	url     string // the page, or "" for html
	html    string // why there is no page
	w       *application.WebviewWindow
	ready   bool
	pending []command
}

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
	w = a.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "Flockdeck", Width: 1440, Height: 900, MinWidth: 700, MinHeight: 500,
		BackgroundColour: application.NewRGB(0x17, 0x18, 0x1b),
		URL:              url,
		HTML:             html,
	})
	w.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.w == w {
			a.w, a.ready, a.pending = nil, false, nil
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
