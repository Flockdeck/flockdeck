//go:build !windows

package debug

import (
	"io"
	"net"
)

// serveAdapter serves a Unix socket as js-debug's server does, for the tests.
func serveAdapter(path string) (accept func() (io.ReadWriteCloser, error), err error) {
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	return func() (io.ReadWriteCloser, error) { return ln.Accept() }, nil
}
