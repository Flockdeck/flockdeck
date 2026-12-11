package main

import (
	"io"
	"os"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/qrcode"
)

// showsQR is a variable for tests. A code is drawn only on a terminal, where
// there is a screen to point a phone at.
var showsQR = func(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && terminalFile(f)
}

// drawQR draws text as a QR code, two rows of it to a line. The light squares
// are the filled ones, so it reads the right way round on a dark terminal. It
// uses no escape sequences, which an old Windows console would print.
func drawQR(text string) (string, error) {
	rows, err := qrcode.Rows(text)
	if err != nil {
		return "", err
	}
	const quiet = 4
	light := func(x, y int) bool {
		x, y = x-quiet, y-quiet
		return x < 0 || y < 0 || x >= len(rows) || y >= len(rows) || rows[y][x] == '0'
	}
	var b strings.Builder
	side := len(rows) + 2*quiet
	for y := 0; y < side; y += 2 {
		for x := range side {
			switch top, bottom := light(x, y), light(x, y+1); {
			case top && bottom:
				b.WriteRune('█')
			case top:
				b.WriteRune('▀')
			case bottom:
				b.WriteRune('▄')
			default:
				b.WriteRune(' ')
			}
		}
		b.WriteByte('\n')
	}
	return b.String(), nil
}
