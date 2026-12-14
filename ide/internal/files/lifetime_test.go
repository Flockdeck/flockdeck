package files

import (
	"context"
	"runtime"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/proto"
)

// A window that watches a checkout and lists a folder, then goes, leaves no
// goroutine behind it, and no holder of the checkout: a host that has seen
// many windows come and go is the same as one that has seen none.
func TestAWindowThatGoesLeavesNothingRunning(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	put(t, root, "src/a.txt", "a")
	projects, err := OpenProjects(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project, err := projects.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	srv := api.New(api.Options{})
	watcher := Register(srv, projects, nil)
	at := proto.CheckoutParams{ProjectID: project.ID}
	window := func() {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		c := apitest.Connect(t, srv, ctx, proto.RoleOwner)
		if e := c.Call("files.watch", at, nil); e != nil {
			t.Fatal(e)
		}
		if e := c.Call("files.tree", proto.PathParams{CheckoutParams: at, Path: "src"}, nil); e != nil {
			t.Fatal(e)
		}
	}
	window()
	settle()
	before := runtime.NumGoroutine()
	for range 30 {
		window()
	}
	deadline := time.Now().Add(5 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		settle()
	}
	if n := runtime.NumGoroutine(); n > before {
		t.Errorf("%d goroutines after 30 windows came and went, %d before", n, before)
	}
	watcher.mu.Lock()
	holders := watcher.trees[at].holders
	watcher.mu.Unlock()
	if holders != 0 {
		t.Errorf("the checkout is still held by %d windows", holders)
	}
}

func settle() {
	runtime.GC()
	time.Sleep(20 * time.Millisecond)
}
