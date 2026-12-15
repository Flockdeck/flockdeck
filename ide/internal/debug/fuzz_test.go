package debug

import (
	"bufio"
	"bytes"
	"testing"
)

// FuzzReadMessage feeds what a debug adapter writes through the reader of its
// framed messages.
func FuzzReadMessage(f *testing.F) {
	f.Add([]byte("Content-Length: 46\r\n\r\n{\"seq\":1,\"type\":\"event\",\"event\":\"initialized\"}"))
	f.Add([]byte("Content-Length: 4194304\r\n\r\n{"))
	f.Add([]byte("Content-Length: 11\r\n\r\n[[[[[]]]]]]"))
	f.Fuzz(func(t *testing.T, b []byte) {
		br := bufio.NewReader(bytes.NewReader(b))
		for range 4 {
			if _, err := ReadMessage(br); err != nil {
				return
			}
		}
	})
}
