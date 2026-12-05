// Command flockdeck-app is a thin window onto the local host. It starts the
// host when none is running, and closing it leaves the host running. It is its
// own module, so that the host builds without a webview toolkit.
package main

import (
	"context"
	"html"
	"log"
	"os"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/jmwri/flockdeck/ide/internal/desk"
	"github.com/jmwri/flockdeck/ide/internal/state"
)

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
		Mac:         application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
	})
	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "Flockdeck", Width: 1440, Height: 900, MinWidth: 700, MinHeight: 500,
		BackgroundColour: application.NewRGB(0x17, 0x18, 0x1b),
		URL:              url,
		HTML:             page,
	})
	if err == nil {
		// A host that was stopped and started again has a new address, which
		// the page cannot find for itself.
		go func() {
			for range time.Tick(2 * time.Second) {
				if next, ok := desk.URL(dir); ok && next != url {
					url = next
					window.SetURL(next)
				}
			}
		}()
	}
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
