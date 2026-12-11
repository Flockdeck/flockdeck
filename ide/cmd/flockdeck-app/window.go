package main

import (
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// appWindow is the app's one window onto the host's page. Closing it frees
// the page; the app, its tray and the host keep running, and Open makes it
// again. Commands for the page wait until it says it is ready.
type appWindow struct {
	app *application.App
	// opened is told of each window made, for the badge, which belongs to a
	// window on Windows.
	opened func()

	mu      sync.Mutex
	url     string // the page, or "" for html
	html    string // why there is no page
	w       *application.WebviewWindow
	ready   bool
	pending []command
}

// Open shows the window, making it if it is closed, and brings it to the
// front.
func (a *appWindow) Open() {
	a.mu.Lock()
	w, made := a.window()
	a.mu.Unlock()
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
func (a *appWindow) start() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.window()
}

// window is the open window, made if there is none. a.mu is held.
func (a *appWindow) window() (*application.WebviewWindow, bool) {
	if a.w != nil {
		return a.w, false
	}
	w := a.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "Flockdeck", Width: 1440, Height: 900, MinWidth: 700, MinHeight: 500,
		BackgroundColour: application.NewRGB(0x17, 0x18, 0x1b),
		URL:              a.url,
		HTML:             a.html,
	})
	w.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.w == w {
			a.w, a.ready, a.pending = nil, false, nil
		}
	})
	a.w, a.ready = w, false
	return w, true
}

// Do opens the window and hands the page c, once it is ready.
func (a *appWindow) Do(c command) {
	a.Open()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.w == nil {
		return
	}
	if !a.ready {
		a.pending = append(a.pending, c)
		return
	}
	a.w.ExecJS(commandScript(c))
}

// Ready is told that the page has its sessions, and hands it the commands
// that waited.
func (a *appWindow) Ready(from application.Window) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.w == nil || from != application.Window(a.w) {
		return
	}
	a.ready = true
	for _, c := range a.pending {
		a.w.ExecJS(commandScript(c))
	}
	a.pending = nil
}

// SetURL points the window at the host's page, as it is after the host
// started again. A window that is open loads it.
func (a *appWindow) SetURL(url string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if url == a.url {
		return
	}
	a.url, a.html = url, ""
	if a.w != nil {
		a.ready = false
		a.w.SetURL(url)
	}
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
