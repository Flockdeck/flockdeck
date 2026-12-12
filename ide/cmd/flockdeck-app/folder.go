package main

import (
	"net"
	"net/url"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// chooseFolder is the message the page posts for the system's folder dialog.
// The answer comes back as a flockdeck:folder event on the page's window.
const chooseFolder = "flockdeck:chooseFolder"

// chooseFolderFor shows the system's folder dialog over w and hands the page
// the answer. It runs off the message loop.
func chooseFolderFor(app *application.App, w application.Window) {
	go func() {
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

// local reports whether origin is a page on this computer, as the host's is.
func local(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	if u.Hostname() == "localhost" {
		return true
	}
	ip := net.ParseIP(u.Hostname())
	return ip != nil && ip.IsLoopback()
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
