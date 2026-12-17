package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/procstat"
	"github.com/jmwri/flockdeck/ide/proto"
)

// cycleSlack is how many handles a batch may leave: the system keeps a few
// for a while. A run with CYCLE_ROUNDS=8 finds one left each round.
const cycleSlack = 6

// Each thing the host starts and ends, done again and again, leaves the
// goroutines and open handles where the first round left them: a window that
// watches files and attaches to a shell, and a session on a provider that is
// added and removed around it. A soak also cycles a worktree made and removed
// and a session in a new worktree, which take seconds each for git.
func TestCyclesLeaveNothingBehind(t *testing.T) {
	if testing.Short() {
		t.Skip("starts sessions and worktrees in cycles")
	}
	buildOnPath(t, map[string]string{"./testdata/chattyclaude": "claude"})
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	freshState(t)
	h := serveHere(t)
	owner := h.dial(t)
	at := owner.open(t, idleRepo(t, git, filepath.Join(t.TempDir(), "repo"), 1, 1))
	repo := proto.RepoParams{ProjectID: at.ProjectID}
	// A provider server that answers, as a session start asks it to.
	elsewhere := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(elsewhere.Close)
	var shell proto.Terminal
	owner.call(t, "term.open", proto.TermOpenParams{CheckoutParams: at, Cols: 80, Rows: 24}, &shell)

	n := 0
	steps := []struct {
		name string
		slow bool
		do   func()
	}{
		{"a window that watches files and attaches to a shell", false, func() {
			c := h.dialUntilClosed(t)
			c.call(t, "files.watch", at, nil)
			c.call(t, "files.tree", proto.PathParams{CheckoutParams: at}, nil)
			c.call(t, "term.attach", proto.IDParams{ID: shell.ID}, nil)
			c.close()
		}},
		{"a worktree made and removed", true, func() {
			n++
			var w proto.Worktree
			owner.call(t, "vcs.worktrees.create", proto.WorktreeCreateParams{RepoParams: repo, Branch: fmt.Sprintf("cycle-%d", n)}, &w)
			owner.call(t, "vcs.worktrees.remove", proto.WorktreeRemoveParams{RepoParams: repo, Path: w.Path, DeleteBranch: true}, nil)
		}},
		{"a session in a new worktree", true, func() {
			n++
			var s proto.Session
			owner.call(t, "sessions.start", proto.SessionStartParams{CheckoutParams: at, NewBranch: fmt.Sprintf("session-%d", n), Cols: 80, Rows: 24, StartAnyway: true}, &s)
			owner.call(t, "term.attach", proto.IDParams{ID: s.TermID}, nil)
			owner.call(t, "sessions.end", proto.IDParams{ID: s.ID}, nil)
			var list proto.WorktreeList
			owner.call(t, "vcs.worktrees.list", repo, &list)
			for _, w := range list.Worktrees {
				if !w.Main {
					owner.call(t, "vcs.worktrees.remove", proto.WorktreeRemoveParams{RepoParams: repo, Path: w.Path, Discard: true}, nil)
				}
			}
		}},
		{"a session on a provider added and removed", false, func() {
			var list proto.ProviderList
			owner.call(t, "providers.set", proto.ProviderSetParams{Provider: proto.Provider{Name: "Elsewhere", Kind: proto.ProviderCustom, BaseURL: elsewhere.URL, Model: "elsewhere-1"}, Token: "secret"}, &list)
			id := ""
			for _, p := range list.Providers {
				if p.Name == "Elsewhere" {
					id = p.ID
				}
			}
			if id == "" {
				t.Fatalf("the provider was not added: %+v", list)
			}
			var s proto.Session
			owner.call(t, "sessions.start", proto.SessionStartParams{CheckoutParams: at, Provider: id, Cols: 80, Rows: 24, StartAnyway: true}, &s)
			owner.call(t, "sessions.end", proto.IDParams{ID: s.ID}, nil)
			owner.call(t, "providers.remove", proto.IDParams{ID: id}, nil)
		}},
	}
	for _, c := range steps {
		if c.slow && !procstat.Soaking() {
			continue
		}
		procstat.Cycle(t, c.name, cycleSlack, c.do)
	}
}
