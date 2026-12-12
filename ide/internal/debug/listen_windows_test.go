package debug

import (
	"io"
	"net"
	"os"
	"testing"

	"golang.org/x/sys/windows"
)

// The process that made a loopback connection is found, and a connection
// from outside the terminal's tree is refused.
func TestPeerOfALoopbackConnection(t *testing.T) {
	e, err := listen()
	if err != nil {
		t.Fatal(err)
	}
	dialled := make(chan net.Conn, 1)
	go func() {
		c, err := net.Dial("tcp", e.Addr)
		if err != nil {
			t.Error(err)
		}
		dialled <- c
	}()
	conn, err := e.Connect()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	defer (<-dialled).Close()
	if pid, err := peerOf(conn); err != nil || pid != os.Getpid() {
		t.Fatalf("owner %d, %v; want %d", pid, err, os.Getpid())
	}
	if err := checkPeer(conn, os.Getppid()); err != nil {
		t.Errorf("a process under the root was refused: %v", err)
	}
	if err := checkPeer(conn, 4); err == nil {
		t.Error("a process outside the root was let in")
	}
	if _, err := net.Dial("tcp", e.Addr); err == nil {
		t.Error("the listener took a second connection")
	}
}

// serveAdapter serves a named pipe as js-debug's server does, for the tests:
// each accept waits for the next connection, on an instance of its own.
func serveAdapter(path string) (accept func() (io.ReadWriteCloser, error), err error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	return func() (io.ReadWriteCloser, error) {
		h, err := windows.CreateNamedPipe(name, windows.PIPE_ACCESS_DUPLEX|windows.FILE_FLAG_OVERLAPPED, windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT, windows.PIPE_UNLIMITED_INSTANCES, 64<<10, 64<<10, 0, nil)
		if err != nil {
			return nil, err
		}
		ev, err := windows.CreateEvent(nil, 1, 0, nil)
		if err != nil {
			windows.CloseHandle(h)
			return nil, err
		}
		defer windows.CloseHandle(ev)
		ov := windows.Overlapped{HEvent: ev}
		switch err := windows.ConnectNamedPipe(h, &ov); err {
		case nil, windows.ERROR_PIPE_CONNECTED:
		case windows.ERROR_IO_PENDING:
			windows.WaitForSingleObject(ev, windows.INFINITE)
		default:
			windows.CloseHandle(h)
			return nil, err
		}
		return os.NewFile(uintptr(h), path), nil
	}, nil
}

// The program serving the pipe js-debug listens on is found, and one outside
// the terminal's tree is refused.
func TestPeerOfAPipe(t *testing.T) {
	a, err := serveAt()
	if err != nil {
		t.Fatal(err)
	}
	accept, err := serveAdapter(a.addr)
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan io.ReadWriteCloser, 1)
	go func() {
		c, err := accept()
		if err != nil {
			t.Error(err)
		}
		served <- c
	}()
	d := &dialer{address: a, done: make(chan struct{})}
	defer d.Close()
	conn, err := d.Connect()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	server := <-served
	defer server.Close()
	if pid, err := peerOf(conn); err != nil || pid != os.Getpid() {
		t.Fatalf("server %d, %v; want %d", pid, err, os.Getpid())
	}
	if err := checkPeer(conn, os.Getppid()); err != nil {
		t.Errorf("a process under the root was refused: %v", err)
	}
	if err := checkPeer(conn, 4); err == nil {
		t.Error("a process outside the root was let in")
	}
	go server.Write([]byte("hello"))
	buf := make([]byte, 5)
	if _, err := io.ReadFull(conn, buf); err != nil || string(buf) != "hello" {
		t.Errorf("read %q, %v", buf, err)
	}
}
