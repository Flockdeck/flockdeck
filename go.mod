module github.com/jmwri/flockdeck

go 1.27.0

toolchain go1.27.5

// Every release from v0.3.31 is under the PolyForm Noncommercial License
// 1.0.0. The releases retracted below were published under the MIT License,
// before the relicense, so they are withdrawn from the go command's view of
// this module. (This block is kept apart from the directive by a blank line on
// purpose: a comment directly above a retract becomes its rationale.)

retract [v0.1.0, v0.3.30] // Published under a different licence (MIT); use v0.3.31 or later.

require (
	github.com/aymanbagabas/go-pty v0.2.3
	github.com/coder/websocket v1.8.15
	github.com/yuin/goldmark v1.8.6
	golang.org/x/sys v0.51.0
	golang.org/x/text v0.45.0
	rsc.io/qr v0.2.0
)

require (
	github.com/creack/pty v1.1.24 // indirect
	github.com/u-root/u-root v0.16.0 // indirect
	golang.org/x/crypto v0.61.0 // indirect
)

replace github.com/aymanbagabas/go-pty => ./third_party/go-pty
