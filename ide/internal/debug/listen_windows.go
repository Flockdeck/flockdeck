package debug

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/jmwri/flockdeck/ide/internal/cmdline"
	"github.com/jmwri/flockdeck/ide/internal/id"
	"github.com/jmwri/flockdeck/internal/proctree"
)

// listen waits on a random loopback port. Any local process could connect
// first, so checkPeer makes sure the one that did is the adapter.
func listen() (*endpoint, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	return &endpoint{ln: ln, Addr: ln.Addr().String()}, nil
}

// typedShell is the shell the terminal runs: PowerShell, where there is one.
const typedShell = cmdline.PowerShell

// serveAt is an address for an adapter that listens itself: a named pipe
// with a new random name. A pipe's default security lets only this user and
// administrators write to it, where a loopback port would take anyone on the
// computer. Another program of this user could make the pipe first, so
// checkPeer checks the one serving it.
func serveAt() (address, error) {
	path := `\\.\pipe\flockdeck-dap-` + id.New(16)
	return address{addr: path, args: []string{path}}, nil
}

// dial connects to the pipe, for overlapped I/O, so that closing it ends a
// read under way. The server may identify the host but not act as it.
func dial(path string, _ time.Duration) (io.ReadWriteCloser, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OVERLAPPED|windows.SECURITY_SQOS_PRESENT|windows.SECURITY_IDENTIFICATION, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), path), nil
}

// peerOf is the process at the other end of a connection to an adapter.
func peerOf(conn io.ReadWriteCloser) (int, error) {
	switch c := conn.(type) {
	case net.Conn:
		remote, ok1 := c.RemoteAddr().(*net.TCPAddr)
		local, ok2 := c.LocalAddr().(*net.TCPAddr)
		if !ok1 || !ok2 {
			return 0, errors.New("not a loopback connection")
		}
		return ownerOf(remote, local)
	case *os.File:
		raw, err := c.SyscallConn()
		if err != nil {
			return 0, err
		}
		var pid uint32
		var callErr error
		if err := raw.Control(func(h uintptr) {
			if r, _, e := getNamedPipeServerProcessID.Call(h, uintptr(unsafe.Pointer(&pid))); r == 0 {
				callErr = e
			}
		}); err != nil {
			return 0, err
		}
		return int(pid), callErr
	}
	return 0, errors.New("not a connection Flockdeck makes")
}

var getExtendedTcpTable = syscall.NewLazyDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")

var getNamedPipeServerProcessID = syscall.NewLazyDLL("kernel32.dll").NewProc("GetNamedPipeServerProcessId")

// checkPeer refuses a connection whose process is not root or under it: the
// adapter runs in the terminal the host started, root being its shell. The
// process is the one that connected to the host's port, or the one serving
// the pipe the host connected to.
func checkPeer(conn io.ReadWriteCloser, root int) error {
	pid, err := peerOf(conn)
	if err != nil {
		return fmt.Errorf("could not tell which program connected as the debugger: %w", err)
	}
	if !descends(pid, root, proctree.Parents()) {
		return errors.New("a program other than the debugger connected to Flockdeck, so the session was ended")
	}
	return nil
}

// tcpRow is MIB_TCPROW_OWNER_PID. Ports are in network order in the low 16 bits.
type tcpRow struct {
	State, LocalAddr, LocalPort, RemoteAddr, RemotePort, OwningPid uint32
}

// ownerOf is the process that owns the IPv4 connection from local to remote.
func ownerOf(local, remote *net.TCPAddr) (int, error) {
	const afInet, tableOwnerPidAll, insufficientBuffer = 2, 5, 122
	size := uint32(16 << 10)
	for range 4 {
		buf := make([]byte, size)
		r, _, _ := getExtendedTcpTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, afInet, tableOwnerPidAll, 0)
		if r == insufficientBuffer {
			continue
		}
		if r != 0 {
			return 0, syscall.Errno(r)
		}
		n := *(*uint32)(unsafe.Pointer(&buf[0]))
		rowSize := unsafe.Sizeof(tcpRow{})
		for i := range uintptr(n) {
			if 4+(i+1)*rowSize > uintptr(len(buf)) {
				break
			}
			row := (*tcpRow)(unsafe.Pointer(&buf[4+i*rowSize]))
			if same(row.LocalAddr, row.LocalPort, local) && same(row.RemoteAddr, row.RemotePort, remote) {
				return int(row.OwningPid), nil
			}
		}
		return 0, errors.New("the connection is not in the system's table")
	}
	return 0, errors.New("the system's connection table kept growing")
}

func same(addr, port uint32, a *net.TCPAddr) bool {
	ip := net.IPv4(byte(addr), byte(addr>>8), byte(addr>>16), byte(addr>>24))
	return ip.Equal(a.IP) && int((port&0xff)<<8|(port>>8)&0xff) == a.Port
}
