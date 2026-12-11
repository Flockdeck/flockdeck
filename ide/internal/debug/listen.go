package debug

import (
	"errors"
	"net"
	"time"
)

// acceptWithin is how long the adapter has to connect once its terminal starts.
const acceptWithin = 10 * time.Second

// endpoint is where the host waits for the adapter to connect: Addr is what
// Delve's --client-addr takes.
type endpoint struct {
	ln   net.Listener
	Addr string
	// cleanup removes what listening made, such as a socket's folder.
	cleanup func()
}

// acceptOne takes the one connection the adapter makes, then closes the
// listener, so nothing else can connect after it.
func (e *endpoint) acceptOne() (net.Conn, error) {
	defer e.close()
	if d, ok := e.ln.(interface{ SetDeadline(time.Time) error }); ok {
		_ = d.SetDeadline(time.Now().Add(acceptWithin))
	}
	conn, err := e.ln.Accept()
	if err != nil {
		var timeout net.Error
		if errors.As(err, &timeout) && timeout.Timeout() {
			return nil, errors.New("the debugger did not start within 10 seconds; is dlv installed in the terminal's shell?")
		}
		return nil, err
	}
	return conn, nil
}

func (e *endpoint) close() {
	e.ln.Close()
	if e.cleanup != nil {
		e.cleanup()
	}
}

// descends is whether pid is root or runs under it.
func descends(pid, root int, parents map[int]int) bool {
	for range 64 {
		if pid == root {
			return true
		}
		parent, ok := parents[pid]
		if !ok || parent == pid || parent == 0 {
			return false
		}
		pid = parent
	}
	return false
}
