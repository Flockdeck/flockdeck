package qrcode

import (
	"strings"
	"testing"
)

// A pairing link's code is square, of the version its length needs, and has
// the patterns a camera finds it by.
func TestALinkIsAReadableCode(t *testing.T) {
	link := "https://app.flockdeck.ai/pair#1." + strings.Repeat("a", 22) + "." + strings.Repeat("b", 22) + "." + strings.Repeat("c", 64)
	rows, err := Rows(link)
	if err != nil {
		t.Fatal(err)
	}
	// 143 bytes at the lowest correction need version 7: 17 + 4*7 squares.
	const size = 45
	if len(rows) != size {
		t.Fatal("rows", len(rows))
	}
	for _, r := range rows {
		if len(r) != size || strings.Trim(r, "01") != "" {
			t.Fatalf("row %q", r)
		}
	}
	// The three finder patterns: a dark ring, a light ring and a dark 3x3 core.
	finder := []string{"1111111", "1000001", "1011101", "1011101", "1011101", "1000001", "1111111"}
	for _, at := range [][2]int{{0, 0}, {size - 7, 0}, {0, size - 7}} {
		for i, want := range finder {
			if got := rows[at[1]+i][at[0] : at[0]+7]; got != want {
				t.Fatalf("finder at %v, row %d: %s", at, i, got)
			}
		}
	}
	// The timing patterns between them alternate, starting dark.
	for i := 8; i < size-8; i++ {
		want := "10"[i%2]
		if rows[6][i] != want || rows[i][6] != want {
			t.Fatal("timing at", i)
		}
	}
	// The same text gives the same code; other text another.
	again, _ := Rows(link)
	other, _ := Rows(link + "d")
	if strings.Join(again, "") != strings.Join(rows, "") || strings.Join(other, "") == strings.Join(rows, "") {
		t.Fatal("the code does not follow the text")
	}
}
