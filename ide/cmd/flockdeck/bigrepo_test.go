package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

// TestBigRepo times what a window asks of a large repository, first and
// again: its status, the tree's first level and quick open, the branches
// and the branches pane, the log's first page and the next, the worktrees
// with their forecast, and find in files. It is a measurement, not a check,
// so it runs only when BIGREPO names the repository. BIGREPO_ONLY, if set,
// times only the steps whose names hold it. BIGREPO_EDIT names a file of a
// worktree to change, for one list of the worktrees more, and put back.
func TestBigRepo(t *testing.T) {
	dir := os.Getenv("BIGREPO")
	if dir == "" {
		t.Skip("set BIGREPO to a large repository to time it")
	}
	freshState(t)
	h := serveHere(t)
	c := h.dial(t)
	c.keepStreams()
	start := time.Now()
	at := c.open(t, dir)
	t.Logf("%-28s %v", "projects.open", time.Since(start).Round(time.Millisecond))
	streamed := func(method string, params any) func() {
		return func() {
			var r proto.StreamResult
			c.call(t, method, params, &r)
			if n := len(c.stream(t, r.Stream)); n == 0 {
				t.Logf("%s sent nothing", method)
			}
		}
	}
	var log proto.LogResult
	steps := []struct {
		name string
		run  func()
	}{
		{"vcs.status", func() { c.call(t, "vcs.status", at, &proto.StatusResult{}) }},
		{"files.tree first level", func() { c.call(t, "files.tree", proto.PathParams{CheckoutParams: at}, &proto.TreeResult{}) }},
		{"files.find (quick open)", streamed("files.find", proto.FindParams{CheckoutParams: at, Query: "f050"})},
		{"files.names", func() { c.call(t, "files.names", at, &proto.NamesResult{}) }},
		{"vcs.branches", func() { c.call(t, "vcs.branches", proto.RepoParams{ProjectID: at.ProjectID}, &proto.BranchList{}) }},
		{"vcs.refs (branches pane)", func() { c.call(t, "vcs.refs", proto.RepoParams{ProjectID: at.ProjectID}, &proto.RefList{}) }},
		{"vcs.log first page", func() { c.call(t, "vcs.log", proto.LogParams{CheckoutParams: at}, &log) }},
		{"vcs.log Load more", func() {
			var more proto.LogResult
			c.call(t, "vcs.log", proto.LogParams{CheckoutParams: at, Cursor: log.Next}, &more)
		}},
		{"vcs.worktrees.list", func() {
			c.call(t, "vcs.worktrees.list", proto.RepoParams{ProjectID: at.ProjectID}, &proto.WorktreeList{})
		}},
		{"files.search", streamed("files.search", proto.SearchParams{CheckoutParams: at, Query: "return 49999"})},
	}
	only := os.Getenv("BIGREPO_ONLY")
	for _, s := range steps {
		if only != "" && !strings.Contains(s.name, only) {
			continue
		}
		var took [2]time.Duration
		for i := range took {
			start := time.Now()
			s.run()
			took[i] = time.Since(start)
		}
		t.Logf("%-28s first %-8v again %v", s.name, took[0].Round(time.Millisecond), took[1].Round(time.Millisecond))
	}
	// BIGREPO_EDIT names a file of one worktree, changed for one more list of
	// the worktrees and then put back: the list after one tree changed.
	if edit := os.Getenv("BIGREPO_EDIT"); edit != "" {
		was, err := os.ReadFile(edit)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.WriteFile(edit, was, 0o600) })
		if err := os.WriteFile(edit, append(was, "// edited\n"...), 0o600); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		c.call(t, "vcs.worktrees.list", proto.RepoParams{ProjectID: at.ProjectID}, &proto.WorktreeList{})
		t.Logf("%-28s %v", "worktrees, one tree edited", time.Since(start).Round(time.Millisecond))
	}
}
