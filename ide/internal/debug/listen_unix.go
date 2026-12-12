//go:build !windows

package debug

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/cmdline"
)

// listen waits on a Unix socket in a new folder only this user can open, so
// no other user can pose as the adapter. The folder is made under the system's
// temporary folder: a socket's path is limited to about 100 bytes, which a
// state directory under a long home folder can pass.
func listen() (*endpoint, error) {
	dir, path, err := socketPath()
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	return &endpoint{ln: ln, Addr: "unix:" + path, cleanup: func() { os.RemoveAll(dir) }}, nil
}

// socketPath is a path for a socket in a new folder only this user can open.
func socketPath() (dir, path string, err error) {
	dir, err = os.MkdirTemp("", "flockdeck-dap-")
	if err != nil {
		return "", "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		os.RemoveAll(dir)
		return "", "", err
	}
	return dir, filepath.Join(dir, "dap.sock"), nil
}

// serveAt is an address for an adapter that listens itself: a socket it
// makes in a folder only this user can open.
func serveAt() (address, error) {
	dir, path, err := socketPath()
	if err != nil {
		return address{}, err
	}
	return address{addr: path, args: []string{path}, cleanup: func() { os.RemoveAll(dir) }}, nil
}

// dial connects to the adapter's socket.
func dial(path string, timeout time.Duration) (io.ReadWriteCloser, error) {
	return net.DialTimeout("unix", path, timeout)
}

// checkPeer needs nothing more on Unix: only this user can reach the socket,
// whichever end listens.
func checkPeer(io.ReadWriteCloser, int) error { return nil }

// typedShell is the shell the terminal runs, read as a POSIX shell.
const typedShell = cmdline.POSIX
