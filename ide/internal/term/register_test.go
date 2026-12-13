package term

import (
	"bytes"
	"context"
	"encoding/json"
	"runtime"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/proto"
)

func TestMethodsOverAConnection(t *testing.T) {
	m := NewManager()
	defer m.CloseAll()
	dir := t.TempDir()
	srv := api.New(api.Options{})
	Register(srv, m, func(proto.CheckoutParams) (string, error) { return dir, nil })
	var stream uint32
	var output bytes.Buffer
	closed := false
	var resized []proto.TermResized
	c := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	c.OnFrame = func(f proto.Frame) {
		var n proto.Notification
		var r proto.TermResized
		if f.Type == proto.FrameControl && json.Unmarshal(f.Payload, &n) == nil && n.Event == "term.resized" && json.Unmarshal(n.Data, &r) == nil {
			resized = append(resized, r)
		}
		if f.Type == proto.FrameData && f.Stream == stream {
			output.Write(f.Payload)
		}
		if f.Type == proto.FrameClose && f.Stream == stream {
			closed = true // may arrive before term.close is answered
		}
	}
	call := func(method string, params, result any) {
		t.Helper()
		if e := c.Call(method, params, result); e != nil {
			t.Fatalf("%s: %v", method, e)
		}
	}
	var term proto.Terminal
	// A terminal nobody opened as a shell, as a session's is, is not listed,
	// and is closed only by what started it.
	other, err := m.Start(Spec{Dir: dir, Owned: true})
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if e := c.Call("term.close", proto.IDParams{ID: other.ID()}, nil); e == nil {
		t.Fatal("a session's terminal was closed by a client")
	}
	project := proto.ProjectParams{ProjectID: "p1"}
	call("term.open", proto.TermOpenParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p1"}, Cols: 90, Rows: 20}, &term)
	var list proto.TermList
	call("term.list", project, &list)
	if len(list.Terminals) != 1 || list.Terminals[0].ID != term.ID {
		t.Fatalf("term.list = %+v, want only %s", list.Terminals, term.ID)
	}
	var att proto.TermAttachResult
	call("term.attach", proto.IDParams{ID: term.ID}, &att)
	stream = att.Stream
	call("term.resize", proto.TermResizeParams{ID: term.ID, Cols: 100, Rows: 30, By: "phone"}, nil)
	// Told once: the same size from the same window is no news.
	call("term.resize", proto.TermResizeParams{ID: term.ID, Cols: 100, Rows: 30, By: "phone"}, nil)
	if want := []proto.TermResized{{ID: term.ID, Cols: 100, Rows: 30, By: "phone"}}; len(resized) != 1 || resized[0] != want[0] {
		t.Fatalf("term.resized events %+v, want %+v", resized, want)
	}
	call("term.attach", proto.IDParams{ID: term.ID}, &att)
	if att.Terminal.SizedBy != "phone" {
		t.Errorf("an attach says the terminal was sized by %q, want phone", att.Terminal.SizedBy)
	}
	stream = att.Stream
	line := "echo got-$((6*7))\r"
	if runtime.GOOS == "windows" {
		line = "echo got-$(6*7)\r" // PowerShell
		if tm, _ := m.Get(term.ID); tm.title == "cmd" {
			line = "set /a 6*7*1000\r"
		}
	}
	call("term.input", proto.TermInputParams{ID: term.ID, Data: line}, nil)
	for !bytes.Contains(output.Bytes(), []byte("got-42")) && !bytes.Contains(output.Bytes(), []byte("42000")) {
		c.Next()
	}
	call("term.close", proto.IDParams{ID: term.ID}, nil)
	for !closed {
		c.Next()
	}
	list = proto.TermList{}
	call("term.list", project, &list)
	if len(list.Terminals) != 0 {
		t.Fatalf("term.list after close = %+v", list.Terminals)
	}
}

func TestReplayLenCountsWhatAReaderStartsWith(t *testing.T) {
	r := newRing(8)
	for _, p := range []string{"abc", "defg", "hij", "klmnopqrst"} {
		r.write([]byte(p))
		if r.len() != len(r.bytes()) {
			t.Fatalf("after %q: len %d, bytes %d", p, r.len(), len(r.bytes()))
		}
	}
}

// The sign-in terminal has no project and prints the login URL.
func TestShellWithNoProjectIsOwnersOnly(t *testing.T) {
	m := NewManager()
	defer m.CloseAll()
	srv := api.New(api.Options{})
	Register(srv, m, func(proto.CheckoutParams) (string, error) { return t.TempDir(), nil })
	shell, err := m.Start(Spec{Dir: t.TempDir(), Project: noProject})
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range []proto.Role{proto.RoleWatch, proto.RoleOwner} {
		c := apitest.Connect(t, srv, context.Background(), role)
		owner := role == proto.RoleOwner
		// "~" is how the host marks them, and no way round.
		for _, project := range []string{"", noProject} {
			var list proto.TermList
			if e := c.Call("term.list", proto.ProjectParams{ProjectID: project}, &list); e != nil {
				t.Fatalf("%s: term.list: %v", role, e)
			}
			if got := len(list.Terminals) == 1; got != owner {
				t.Errorf("%s: term.list %q = %+v", role, project, list.Terminals)
			}
		}
		e := c.Call("term.attach", proto.IDParams{ID: shell.Info().ID}, nil)
		if owner && e != nil || !owner && (e == nil || e.Code != proto.CodeForbidden) {
			t.Errorf("%s: term.attach error = %v", role, e)
		}
	}
}

// A shell renamed keeps the name in the list, and every window is told; a
// name that is empty, long or more than a line is refused.
func TestRenameAShell(t *testing.T) {
	m := NewManager()
	defer m.CloseAll()
	dir := t.TempDir()
	srv := api.New(api.Options{})
	Register(srv, m, func(proto.CheckoutParams) (string, error) { return dir, nil })
	var renamed []proto.Terminal
	c := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	c.OnFrame = func(f proto.Frame) {
		var n proto.Notification
		var r proto.Terminal
		if f.Type == proto.FrameControl && json.Unmarshal(f.Payload, &n) == nil && n.Event == "term.renamed" && json.Unmarshal(n.Data, &r) == nil {
			renamed = append(renamed, r)
		}
	}
	var term proto.Terminal
	if e := c.Call("term.open", proto.TermOpenParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p1"}, Cols: 80, Rows: 20}, &term); e != nil {
		t.Fatal(e)
	}
	var got proto.Terminal
	if e := c.Call("term.rename", proto.TermRenameParams{ID: term.ID, Title: "  server  "}, &got); e != nil || got.Title != "server" {
		t.Fatalf("term.rename = %+v, %v", got, e)
	}
	var list proto.TermList
	if e := c.Call("term.list", proto.ProjectParams{ProjectID: "p1"}, &list); e != nil || len(list.Terminals) != 1 || list.Terminals[0].Title != "server" {
		t.Fatalf("term.list = %+v, %v", list, e)
	}
	if len(renamed) != 1 || renamed[0].ID != term.ID || renamed[0].Title != "server" {
		t.Fatalf("term.renamed events %+v", renamed)
	}
	// A name is what a screen shows of it: nothing hidden, such as a bidi
	// override, could make one shell's name pass for another's.
	for _, bad := range []string{" ", "a\nb", string(bytes.Repeat([]byte("x"), maxTitle+1)), "server\u202etset", "ser\u200bver", "a\u2028b"} {
		if e := c.Call("term.rename", proto.TermRenameParams{ID: term.ID, Title: bad}, nil); e == nil || e.Code != proto.CodeInvalid {
			t.Errorf("term.rename %q = %v, want invalid", bad, e)
		}
	}
}
