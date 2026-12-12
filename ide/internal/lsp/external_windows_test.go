package lsp

import (
	"errors"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// A server that points at a share or a device path is not followed: reading
// \\host\share would sign in to that host with the user's Windows account.
func TestExternalReadsNoShareOrDevicePath(t *testing.T) {
	m := New(Options{})
	defer m.Close()
	for _, p := range []string{`\\flockdeck-test.invalid\share\x.go`, `\\?\C:\Windows\win.ini`, `\\.\C:\Windows\win.ini`} {
		m.pointed.add(p)
		var pe *proto.Error
		if _, err := m.External(proto.LSPExternalParams{Path: p}); !errors.As(err, &pe) || pe.Code != proto.CodeForbidden {
			t.Errorf("%s: %v, want forbidden", p, err)
		}
	}
}
