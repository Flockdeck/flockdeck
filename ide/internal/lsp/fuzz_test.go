package lsp

import (
	"bufio"
	"bytes"
	"testing"
)

// FuzzReadMessage feeds what a language server writes, which comes from a
// program the project names, through the reader of its framed messages.
func FuzzReadMessage(f *testing.F) {
	f.Add([]byte("Content-Length: 2\r\n\r\n{}"))
	f.Add([]byte("content-length:  5\r\nContent-Type: x\r\n\r\n[1,2]Content-Length: 0\r\n\r\n"))
	f.Add([]byte("Content-Length: 33554432\r\n\r\n{"))
	f.Fuzz(func(t *testing.T, b []byte) {
		br := bufio.NewReader(bytes.NewReader(b))
		for range 4 {
			m, err := readMessage(br)
			if err != nil {
				return
			}
			if len(m) > maxMessage {
				t.Fatalf("a message of %d bytes was read", len(m))
			}
		}
	})
}
