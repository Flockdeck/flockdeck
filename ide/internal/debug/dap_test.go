package debug

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// An adapter's request to the host is refused, and a message over the cap
// ends the connection without being read.
func TestTheClientRefusesReverseRequestsAndOversizedMessages(t *testing.T) {
	host, adapter := net.Pipe()
	c := newClient(host)
	r := bufio.NewReader(adapter)
	go WriteMessage(adapter, Message{Seq: 1, Type: "request", Command: "runInTerminal"})
	reply, err := ReadMessage(r)
	if err != nil || reply.Type != "response" || reply.Success || reply.RequestSeq != 1 {
		t.Fatalf("answered %+v, %v", reply, err)
	}
	go fmt.Fprintf(adapter, "Content-Length: %d\r\n\r\n", maxMessage+1)
	<-c.done
	if !errors.Is(c.failure(), errTooLarge) {
		t.Errorf("ended with %v", c.failure())
	}
	if _, err := ReadMessage(bufio.NewReader(strings.NewReader(strings.Repeat("X-Pad: 0123456789\r\n", 1000)))); !errors.Is(err, errTooLarge) {
		t.Errorf("endless headers: %v", err)
	}
	// Small on the wire, many times larger decoded, whatever the command.
	many := `{"seq":2,"type":"event","event":"output","body":[` + strings.Repeat("{},", maxValues) + `{}]}`
	if _, err := ReadMessage(bufio.NewReader(strings.NewReader(fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(many), many)))); !errors.Is(err, errTooLarge) {
		t.Errorf("a message of %d empty objects: %v", maxValues+1, err)
	}
	if err := c.call(context.Background(), "threads", nil, nil); err == nil {
		t.Error("a call after the end went")
	}
}

func TestBreakpointsAreKeptPerProjectInOrder(t *testing.T) {
	file := BreakpointFile(filepath.Join(t.TempDir(), "breakpoints.json"))
	b, _ := OpenBreakpoints(file)
	if lines, err := b.Set("p", "cmd/main.go", []int{9, 3, 9}); err != nil || !reflect.DeepEqual(lines, []int{3, 9}) {
		t.Fatalf("kept %v, %v", lines, err)
	}
	for _, path := range []string{"../x.go", ".git/config", "a/.git/hooks/x", ".GIT/x", ""} {
		if _, err := b.Set("p", path, []int{1}); err == nil {
			t.Errorf("%q was taken", path)
		}
	}
	if _, err := b.Set("p", "a.go", []int{0}); err == nil {
		t.Error("line 0 was taken")
	}
	again, _ := OpenBreakpoints(file)
	if got := again.Of("p"); !reflect.DeepEqual(got, Lines{"cmd/main.go": {3, 9}}) || len(again.Of("q")) != 0 {
		t.Errorf("after reopening: %v", got)
	}
	many := make([]int, 501)
	for i := range many {
		many[i] = i + 1
	}
	if _, err := b.Set("p", "big.go", many); err == nil || !strings.Contains(err.Error(), "500") {
		t.Errorf("501 breakpoints: %v", err)
	}
	b.Set("p", "cmd/main.go", nil)
	b.Forget(func(string) bool { return false })
	if len(b.Of("p")) != 0 {
		t.Error("a forgotten project kept its breakpoints")
	}
}

// What goes to the window is cut at a character's start, however long the
// adapter made it.
func TestLongTextIsCutForTheWindow(t *testing.T) {
	if got := cut(strings.Repeat("é", 10), 5); got != "éé…" {
		t.Errorf("cut to %q", got)
	}
	if got := cut("short", 512); got != "short" {
		t.Errorf("cut to %q", got)
	}
}
