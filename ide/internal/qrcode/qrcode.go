// Package qrcode turns text into the squares of a QR code, for a pairing link
// that a phone's camera can read.
package qrcode

import (
	"strings"

	"rsc.io/qr"
)

// Rows is the QR code of text, one string per row from the top, '1' for a
// dark square and '0' for a light one. It has no quiet zone: whoever draws it
// leaves four light squares around it.
func Rows(text string) ([]string, error) {
	code, err := qr.Encode(text, qr.L)
	if err != nil {
		return nil, err
	}
	rows := make([]string, code.Size)
	var b strings.Builder
	for y := range code.Size {
		b.Reset()
		for x := range code.Size {
			if code.Black(x, y) {
				b.WriteByte('1')
			} else {
				b.WriteByte('0')
			}
		}
		rows[y] = b.String()
	}
	return rows, nil
}
