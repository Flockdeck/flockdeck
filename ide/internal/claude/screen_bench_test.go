package claude

import (
	"strings"
	"testing"
)

// chunk is 4 KiB of what a working session draws: coloured text, cursor
// moves and the spinner's line.
var chunk = []byte(strings.Repeat("\x1b[2K\x1b[1G\x1b[38;5;174m✻\x1b[39m Thinking… \x1b[2m(esc to interrupt)\x1b[22m\r\n  some output of a tool, in words\r\n", 40)[:4096])

// The text work done on each chunk of a working session's output.
func BenchmarkScreenChunk(b *testing.B) {
	var screen screenText
	b.SetBytes(int64(len(chunk)))
	for b.Loop() {
		if text := screen.next(chunk); !strings.Contains(text, spinnerPhrase) {
			b.Fatal("wrong screen")
		}
	}
}

// Each chunk of a session's output makes one allocation, the text: it was 28
// and 39 KB for 4 KiB, when every chunk was also searched for a startup
// question and copied with the carry into new storage.
func TestAScreenChunkAllocatesOnlyItsText(t *testing.T) {
	var screen screenText
	screen.next(chunk)
	if n := testing.AllocsPerRun(20, func() { screen.next(chunk) }); n > 1 {
		t.Errorf("%.0f allocations a chunk", n)
	}
}
