package main

import "html"

// noHostPage is what the window shows when the host did not start: why, and,
// where the app keeps trying, that the window shows Flockdeck once it does.
// It has the window's own colours, so that it is not a white page in a dark
// window.
func noHostPage(err error, retrying bool) string {
	next := "Start Flockdeck again once that is put right."
	if retrying {
		next = "Flockdeck keeps trying to start it, and this window shows Flockdeck as soon as it does."
	}
	return `<!doctype html><title>Flockdeck</title>` +
		`<body style="margin:0;padding:32px;background:#17181b;color:#e6e6e6;font:14px/1.5 system-ui,sans-serif">` +
		`<h1 style="font-size:18px;font-weight:600;margin:0 0 12px">Flockdeck's host did not start</h1>` +
		`<p style="margin:0 0 12px">` + html.EscapeString(err.Error()) + `</p>` +
		`<p style="margin:0;color:#a0a0a8">` + next + `</p>`
}
