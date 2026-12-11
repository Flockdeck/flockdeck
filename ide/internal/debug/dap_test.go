package debug

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"github.com/jmwri/flockdeck/ide/proto"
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
	kept, err := b.Set("p", "cmd/main.go", []proto.DebugBreakpoint{{Line: 9}, {Line: 3}, {Line: 9, Condition: " i > 2 ", Hits: ">= 2"}})
	if want := []proto.DebugBreakpoint{{Line: 3}, {Line: 9, Condition: "i > 2", Hits: ">= 2"}}; err != nil || !reflect.DeepEqual(kept, want) {
		t.Fatalf("kept %v, %v", kept, err)
	}
	for _, path := range []string{"../x.go", ".git/config", "a/.git/hooks/x", ".GIT/x", ""} {
		if _, err := b.Set("p", path, at(1)); err == nil {
			t.Errorf("%q was taken", path)
		}
	}
	for _, bp := range []proto.DebugBreakpoint{
		{Line: 0},
		{Line: 1, Condition: "call f()"},
		{Line: 1, Condition: "dlv config"},
		{Line: 1, Hits: "five"},
		{Line: 1, Hits: "=> 5"},
		{Line: 1, Log: "n is {call f()}"},
		{Line: 1, Log: "n is {n"},
		{Line: 1, Log: "n is n}"},
		{Line: 1, Log: "{}"},
		{Line: 1, Log: strings.Repeat("x", proto.MaxDebugExpression+1)},
	} {
		if _, err := b.Set("p", "a.go", []proto.DebugBreakpoint{bp}); err == nil {
			t.Errorf("%+v was taken", bp)
		}
	}
	for _, bp := range []proto.DebugBreakpoint{{Line: 1, Hits: "% 3"}, {Line: 1, Hits: "7"}, {Line: 1, Log: "n is {n}, caller {caller}"}} {
		if _, err := b.Set("p", "ok.go", []proto.DebugBreakpoint{bp}); err != nil {
			t.Errorf("%+v was refused: %v", bp, err)
		}
	}
	b.Set("p", "ok.go", nil)
	again, _ := OpenBreakpoints(file)
	if got := again.Of("p"); !reflect.DeepEqual(got, Files{"cmd/main.go": kept}) || len(again.Of("q")) != 0 {
		t.Errorf("after reopening: %v", got)
	}
	many := make([]proto.DebugBreakpoint, 501)
	for i := range many {
		many[i].Line = i + 1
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
