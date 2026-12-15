package spawn

import (
	"bufio"
	"bytes"
	"testing"
)

// FuzzReadLine feeds what Claude writes to the team's MCP server through the
// reader of its request lines, at a small limit so that long lines are tried.
func FuzzReadLine(f *testing.F) {
	f.Add([]byte("{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"tools/list\"}\r\n{}\n"))
	f.Add(bytes.Repeat([]byte("x"), 40))
	f.Fuzz(func(t *testing.T, b []byte) {
		const limit = 16
		r := bufio.NewReaderSize(bytes.NewReader(b), 16)
		for range 8 {
			line, err := readLine(r, limit)
			if len(line) > limit+2 {
				t.Fatalf("a line of %d bytes came back, past %d", len(line), limit)
			}
			if err != nil && err != errLineTooLong {
				return
			}
		}
	})
}
