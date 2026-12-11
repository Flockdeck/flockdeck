// Command flockdeck-app is a thin window onto the local host. It starts the
// host when none is running, and closing it leaves the host running. It is its
// own module, so that the host builds without a webview toolkit.
package main

import (
	"context"
	_ "embed"
	"html"
	"log"
	"os"
	"slices"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/jmwri/flockdeck/ide/internal/desk"
	"github.com/jmwri/flockdeck/ide/internal/state"
)

// icon is the Flockdeck mark at 256 px. A build without ide/build/winres has no
// icon resource, so the window and taskbar take this one.
//
//go:embed icon.png
var icon []byte

// version is set by the linker.
var version = "dev"

// background is the argument that starts the host and shows no window, which
// is how the host starts at sign-in on Windows.
const background = "--background"

func main() {
	dir, err := state.Dir()
	url, page := "", ""
	if err == nil {
		url, err = openHost(dir, 20*time.Second)
	}
	if slices.Contains(os.Args[1:], background) {
		if err != nil {
			log.Fatal(err)
		}
		return
	}
	if err == nil {
		url = desk.AppURL(url)
	}
	if err != nil {
		page = "<!doctype html><title>Flockdeck</title><body style=\"font:14px sans-serif;padding:24px\"><p>" +
			html.EscapeString(err.Error()) + "</p>"
	}
	var app *application.App
	app = application.New(application.Options{
		Name:        "Flockdeck",
		Description: "Flockdeck " + version,
		Icon:        icon,
		Mac:         application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		// Choose folder... in the window opens the system's own dialog.
		RawMessageHandler: func(w application.Window, message string, from *application.OriginInfo) {
			onMessage(app, w, message, from)
		},
	})
	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "Flockdeck", Width: 1440, Height: 900, MinWidth: 700, MinHeight: 500,
		BackgroundColour: application.NewRGB(0x17, 0x18, 0x1b),
		URL:              url,
		HTML:             page,
	})
	if dir != "" {
		// A host that was stopped and started again has a new address, which
		// the page cannot find for itself. One that failed to start, or that
		// has gone away (a crash, say), is started again, unless it was quit
		// from the window's menu or Settings.
		keep := &desk.Keeper{Dir: dir, Down: 10 * time.Second, Every: 15 * time.Second}
		go func() {
			for range time.Tick(2 * time.Second) {
				next, ok := desk.URL(dir)
				if keep.Restart(time.Now(), ok) {
					var err error
					next, err = openHost(dir, 10*time.Second)
					ok = err == nil
				}
				if ok && desk.AppURL(next) != url {
					url = desk.AppURL(next)
					window.SetURL(url)
				}
			}
		}()
	}
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// openHost is the running host's page, starting the host first when there is
// none and waiting for it for at most wait.
func openHost(dir string, wait time.Duration) (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	return desk.Open(ctx, dir, func() error { return desk.Serve(desk.HostProgram(self)) })
}
