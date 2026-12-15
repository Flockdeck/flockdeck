package vcs

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/ide/proto"
)

// What moved is only told to windows, so with none open the watcher does not
// look: a host left running with no window open looked every two seconds.
// Once a window opens it looks again.
func TestTheRefWatcherWaitsForAWindow(t *testing.T) {
	w := NewRefWatcher(func(proto.CheckoutParams) {}, func(string) {})
	var looks atomic.Int32
	w.live = func(string) bool { looks.Add(1); return true }
	w.projects["p"] = &refProject{root: t.TempDir(), trees: map[string]*refTree{}}
	window := make(chan struct{})
	w.connected = func() <-chan struct{} { return window }
	ctx, cancel := context.WithCancel(context.Background())
	ran := make(chan struct{})
	go func() { w.Run(ctx); close(ran) }()
	defer func() { cancel(); <-ran }()

	time.Sleep(refPollEvery + refPollEvery/4)
	if n := looks.Load(); n != 0 {
		t.Fatalf("with no window open the watcher looked %d times", n)
	}
	close(window)
	for end := time.Now().Add(2 * refPollEvery); looks.Load() == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("with a window open the watcher never looked")
		}
	}
}

// A phone is a connection like any window, watching only or over the relay:
// alone, it is told when a branch moves outside the IDE.
func TestAPhoneAloneIsToldWhenABranchMoves(t *testing.T) {
	root := gittest.MultiRepo(t)
	srv := api.New(api.Options{})
	resolve := func(p proto.CheckoutParams) (string, error) { return files.RepoDir(root, p.Repo) }
	refs := RegisterWorktrees(srv, resolve, nil, &Removals{}, nil)
	phone := apitest.Connect(t, srv, ctx, proto.RoleWatch)
	if e := phone.Call("vcs.repos", proto.ProjectParams{ProjectID: "p"}, nil); e != nil {
		t.Fatal(e)
	}
	run, stop := context.WithCancel(ctx)
	ran := make(chan struct{})
	go func() { refs.Run(run); close(ran) }()
	defer func() { stop(); <-ran }()

	git(t, filepath.Join(root, "web"), "switch", "-q", "-c", "moved")
	for {
		f := phone.Next()
		var n proto.Notification
		var p proto.CheckoutParams
		if f.Type == proto.FrameControl && json.Unmarshal(f.Payload, &n) == nil && n.Event == "vcs.changed" && json.Unmarshal(n.Data, &p) == nil && p.Repo == "web" {
			return
		}
	}
}
