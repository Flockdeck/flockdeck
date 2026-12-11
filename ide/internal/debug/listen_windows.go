package debug

import (
	"errors"
	"fmt"
	"net"
	"syscall"
	"unsafe"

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

// adapterCommand is the line typed into the terminal; PowerShell and cmd read
// it the same.
func adapterCommand(addr string) string { return "dlv dap --client-addr=" + addr }

var getExtendedTcpTable = syscall.NewLazyDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")

// checkPeer refuses a connection whose process is not root or under it: the
// adapter runs in the terminal the host started, root being its shell.
func checkPeer(conn net.Conn, root int) error {
	pid, err := ownerOf(conn.RemoteAddr().(*net.TCPAddr), conn.LocalAddr().(*net.TCPAddr))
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
