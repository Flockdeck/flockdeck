package main

import (
	"net/url"

	"github.com/jmwri/flockdeck/internal/guard"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// chooseFolder is the message the page posts for the system's folder dialog.
// The answer comes back as a flockdeck:folder event on the page's window.
const chooseFolder = "flockdeck:chooseFolder"

// chooseFolderFor shows the system's folder dialog over w and hands the page
// the answer. It runs off the message loop.
func chooseFolderFor(app *application.App, w application.Window) {
	go func() {
		defer guard.Recover("choosing a project folder")
		path, err := app.Dialog.OpenFile().
			CanChooseFiles(false).
			CanChooseDirectories(true).
			CanCreateDirectories(true).
			SetTitle("Choose a project folder").
			AttachToWindow(w).
			PromptForSingleSelection()
		w.ExecJS(folderReply(path, err))
	}()
}

// fromPage reports whether origin, where a message came from, is the host's
// page the window shows: its scheme, address and port. Any other page on this
// computer, such as a development server a link in the window opened, is not
// heard. On Windows origin is the sender's whole address, and elsewhere its
// origin; either reads the same here.
func fromPage(origin, page string) bool {
	o, err := url.Parse(origin)
	if err != nil || o.Scheme != "http" && o.Scheme != "https" || o.Host == "" {
		return false
	}
	p, err := url.Parse(page)
	if err != nil || p.Host == "" {
		return false
	}
	return o.Scheme == p.Scheme && o.Host == p.Host
}

// folderReply is the script that hands the chosen folder to the page: its
// path, nothing when the dialog was cancelled, or why it could not be shown.
func folderReply(path string, err error) string {
	var r struct {
		Path  string `json:"path,omitempty"`
		Error string `json:"error,omitempty"`
	}
	if err != nil {
		r.Error = err.Error()
	} else {
		r.Path = path
	}
	return pageEvent("flockdeck:folder", r)
}
