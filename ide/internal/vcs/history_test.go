package vcs

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/proto"
)

// gitHistory notes what a file held when the history was told git was about
// to run, and whether git had finished when it was told so.
type gitHistory struct {
	dir    string
	before map[string]string
	ended  bool
	made   map[string]string // commit id to the session that made it
}

func (h *gitHistory) CommitSession(id string) string { return h.made[id] }

func (h *gitHistory) Git(dir string, rels []string) func() {
	for _, r := range rels {
		b, _ := os.ReadFile(filepath.Join(dir, r))
		h.before[r] = string(b)
	}
	return func() {
		b, _ := os.ReadFile(filepath.Join(dir, "a.txt"))
		h.ended = string(b) == "one\n"
	}
}

// A revert tells the history first, while the file still holds the change it
// throws away, and again once git has put the file back.
func TestARevertIsKeptInTheHistory(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "a.txt", "mine\n")
	srv := api.New(api.Options{})
	h := &gitHistory{before: map[string]string{}}
	Register(srv, func(proto.CheckoutParams) (string, error) { return work, nil }, h, nil, nil)
	c := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	if e := c.Call("vcs.revert", proto.PathsParams{Paths: []string{"a.txt"}}, nil); e != nil {
		t.Fatal(e)
	}
	if h.before["a.txt"] != "mine\n" || !h.ended {
		t.Errorf("history had %q before and ended %v", h.before, h.ended)
	}
	if !slices.Equal(named(proto.ResolveParams{Path: "b.txt"}), []string{"b.txt"}) {
		t.Error("a resolve does not name its file")
	}
}

// A reverted hunk throws away lines of a file just as a revert of the file
// does, so the file is kept first. Staging a hunk changes no file.
func TestARevertedHunkIsKeptInTheHistory(t *testing.T) {
	t.Parallel()
	if !slices.Equal(named(proto.HunkParams{PathParams: proto.PathParams{Path: "a.txt"}, Action: proto.HunkRevert}), []string{"a.txt"}) {
		t.Error("a hunk revert does not name its file")
	}
	if named(proto.HunkParams{PathParams: proto.PathParams{Path: "a.txt"}, Action: proto.HunkStage}) != nil {
		t.Error("staging a hunk names its file")
	}
}

// vcs.log and vcs.show name the session that made a commit when the history
// knows it, and leave it out when not.
func TestCommitsNameTheSessionThatMadeThem(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "b.txt", "b\n")
	mine := commitAll(t, work, "by a session")
	srv := api.New(api.Options{})
	Register(srv, func(proto.CheckoutParams) (string, error) { return work, nil }, &gitHistory{made: map[string]string{mine: "Figs"}}, nil, nil)
	c := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	var log proto.LogResult
	if e := c.Call("vcs.log", proto.LogParams{}, &log); e != nil {
		t.Fatal(e)
	}
	if len(log.Commits) != 2 || log.Commits[0].Session != "Figs" || log.Commits[1].Session != "" {
		t.Fatalf("log %+v", log.Commits)
	}
	var shown proto.CommitDetail
	if e := c.Call("vcs.show", proto.ShowParams{Commit: mine}, &shown); e != nil {
		t.Fatal(e)
	}
	if shown.Session != "Figs" {
		t.Errorf("show %+v", shown.CommitInfo)
	}
}
