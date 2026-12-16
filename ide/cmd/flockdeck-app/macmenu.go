package main

import (
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/jmwri/flockdeck/internal/guard"
)

// macMenu is the menu bar on a Mac: the app's menu, File, Edit, View, Go and
// Window, with the page's actions and the keys its settings give them. On
// Windows and Linux the page's own toolbar and menus have the actions, as a
// web app's window there has no menu bar.
func macMenu(actions []menuAction, s *appShell) *application.Menu {
	m := application.NewMenu()

	app := m.AddSubmenu("Flockdeck")
	app.AddRole(application.About)
	app.AddSeparator()
	addActions(app, actions, "app", s)
	app.Add("Pair a device...").OnClick(func(*application.Context) { guard.Go("pairing a device", s.Pair) })
	app.AddSeparator()
	app.AddRole(application.ServicesMenu)
	app.AddSeparator()
	app.AddRole(application.Hide)
	app.AddRole(application.HideOthers)
	app.AddRole(application.UnHide)
	app.AddSeparator()
	app.Add("Quit Flockdeck").SetAccelerator("CmdOrCtrl+q").OnClick(func(*application.Context) { guard.Go("quitting", s.Quit) })

	file := m.AddSubmenu("File")
	file.AddRole(application.CloseWindow)

	m.AddRole(application.EditMenu)

	view := m.AddSubmenu("View")
	addActions(view, actions, "view", s)
	view.AddSeparator()
	view.AddRole(application.ToggleFullscreen)

	goMenu := m.AddSubmenu("Go")
	addActions(goMenu, actions, "go", s)

	m.AddRole(application.WindowMenu)
	return m
}

// addActions adds the page's actions for one menu, each of which hands the
// page its shortcut.
func addActions(m *application.Menu, actions []menuAction, menu string, s *appShell) {
	for _, a := range actions {
		if a.Menu != menu {
			continue
		}
		id := a.ID
		item := m.Add(a.Label).OnClick(func(*application.Context) {
			guard.Go("running a menu shortcut", func() { s.win.Do(command{Kind: "shortcut", ID: id}) })
		})
		if a.Accel != "" {
			item.SetAccelerator(a.Accel)
		}
	}
}
