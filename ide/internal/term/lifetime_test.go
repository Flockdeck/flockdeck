package term

import (
	"context"
	"runtime"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Windows that attach to a terminal and go leave no goroutine behind: the
// terminal outlives them, its readers do not.
func TestWindowsThatAttachAndGoLeaveNothingRunning(t *testing.T) {
	m := NewManager()
	defer m.CloseAll()
	dir := t.TempDir()
	srv := api.New(api.Options{})
	Register(srv, m, func(proto.CheckoutParams) (string, error) { return dir, nil })
	opener := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	var term proto.Terminal
	if e := opener.Call("term.open", proto.TermOpenParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p1"}, Cols: 80, Rows: 20}, &term); e != nil {
		t.Fatal(e)
	}
	window := func() {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		c := apitest.Connect(t, srv, ctx, proto.RoleOwner)
		var att proto.TermAttachResult
		if e := c.Call("term.attach", proto.IDParams{ID: term.ID}, &att); e != nil {
			t.Fatal(e)
		}
		if e := c.Call("term.resize", proto.TermResizeParams{ID: term.ID, Cols: 81, Rows: 20, By: "w"}, nil); e != nil {
			t.Fatal(e)
		}
	}
	window()
	// The shell's first output, so that its start is not counted.
	tm, err := m.Get(term.ID)
	if err != nil {
		t.Fatal(err)
	}
	r, _, err := tm.AttachBudget(func(int64) (func(), error) { return func() {}, nil }, false)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	for {
		p, err := r.Next(ctx)
		if err != nil {
			t.Fatal("no output from the shell:", err)
		}
		if len(p) > 0 {
			break
		}
	}
	cancel()
	r.Close()
	before := runtime.NumGoroutine()
	for range 30 {
		window()
	}
	deadline := time.Now().Add(30 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before {
		t.Errorf("%d goroutines after 30 windows attached and went, %d before", n, before)
	}
}
