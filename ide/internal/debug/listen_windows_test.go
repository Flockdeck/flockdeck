package debug

import (
	"net"
	"os"
	"testing"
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
	conn, err := e.acceptOne()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	defer (<-dialled).Close()
	if pid, err := ownerOf(conn.RemoteAddr().(*net.TCPAddr), conn.LocalAddr().(*net.TCPAddr)); err != nil || pid != os.Getpid() {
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
