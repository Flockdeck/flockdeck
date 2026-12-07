package main

import (
	"strings"
	"testing"
	"unicode/utf8"

	"rsc.io/qr"
)

// The drawing, read back square by square, is the code of the link.
func TestDrawQRIsTheCode(t *testing.T) {
	link := "https://app.flockdeck.ai/pair#1." + strings.Repeat("a", 22) + "." + strings.Repeat("b", 22) + "." + strings.Repeat("c", 64)
	drawn, err := drawQR(link)
	if err != nil {
		t.Fatal(err)
	}
	code, err := qr.Encode(link, qr.L)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(drawn, "\n"), "\n")
	if w := utf8.RuneCountInString(lines[0]); w != code.Size+8 || w > 79 {
		t.Fatal("width", w)
	}
	for row, line := range lines {
		for x, r := range []rune(line) {
			for half, light := range []bool{r == '█' || r == '▀', r == '█' || r == '▄'} {
				cx, cy := x-4, row*2+half-4
				dark := cx >= 0 && cy >= 0 && cx < code.Size && cy < code.Size && code.Black(cx, cy)
				if light == dark {
					t.Fatal("wrong square at", cx, cy)
				}
			}
		}
	}
}
