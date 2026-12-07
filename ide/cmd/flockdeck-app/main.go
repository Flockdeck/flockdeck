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
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/jmwri/flockdeck/ide/internal/desk"
	"github.com/jmwri/flockdeck/ide/internal/state"
)

// icon is the Flockdeck mark at 256 px, a copy of the old app's icon-256.png
// (git tag old-app-final, ui/src). The executable carries no icon resource, so
// on Windows the window and taskbar take this one.
//
//go:embed icon.png
var icon []byte

// version is set by the linker.
var version = "dev"

func main() {
	url, page := "", ""
	dir, err := state.Dir()
	if err == nil {
		var self string
		if self, err = os.Executable(); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			url, err = desk.Open(ctx, dir, func() error { return desk.Serve(desk.HostProgram(self)) })
			cancel()
		}
	}
	if err != nil {
		page = "<!doctype html><title>Flockdeck</title><body style=\"font:14px sans-serif;padding:24px\"><p>" +
			html.EscapeString(err.Error()) + "</p>"
	}
	app := application.New(application.Options{
		Name:        "Flockdeck",
		Description: "Flockdeck " + version,
		Icon:        icon,
		Mac:         application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
	})
	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "Flockdeck", Width: 1440, Height: 900, MinWidth: 700, MinHeight: 500,
		BackgroundColour: application.NewRGB(0x17, 0x18, 0x1b),
		URL:              url,
		HTML:             page,
	})
	if dir != "" {
		// A host that was stopped and started again has a new address, which
		// the page cannot find for itself. One that failed to start is tried
		// again, less often.
		failed := err != nil
		go func() {
			var tried time.Time
			for range time.Tick(2 * time.Second) {
				next, ok := desk.URL(dir)
				if !ok && failed && time.Since(tried) > 15*time.Second {
					tried = time.Now()
					if self, err := os.Executable(); err == nil {
						ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
						next, err = desk.Open(ctx, dir, func() error { return desk.Serve(desk.HostProgram(self)) })
						ok = err == nil
						cancel()
					}
				}
				if ok && next != url {
					url, failed = next, false
					window.SetURL(next)
				}
			}
		}()
	}
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
