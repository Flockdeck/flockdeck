//go:build !windows

package debug

import (
	"net"
	"os"
	"path/filepath"
)

// listen waits on a Unix socket in a new folder only this user can open, so
// no other user can pose as the adapter. The folder is made under the system's
// temporary folder: a socket's path is limited to about 100 bytes, which a
// state directory under a long home folder can pass.
func listen() (*endpoint, error) {
	dir, err := os.MkdirTemp("", "flockdeck-dap-")
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	path := filepath.Join(dir, "dap.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	return &endpoint{ln: ln, Addr: "unix:" + path, cleanup: func() { os.RemoveAll(dir) }}, nil
}

// checkPeer needs nothing more on Unix: only this user can reach the socket.
func checkPeer(net.Conn, int) error { return nil }

// adapterCommand is the line typed into the terminal, quoted for a POSIX shell.
func adapterCommand(addr string) string { return "dlv dap '--client-addr=" + addr + "'" }
