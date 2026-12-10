package history

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/ide/proto"
)

func TestCommitWriter(t *testing.T) {
	t0 := time.Date(2026, 12, 10, 9, 0, 0, 500_000_000, time.UTC) // half a second in
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second).Truncate(time.Second) }
	figs := proto.HistoryAuthor{Kind: proto.AuthorSession, Name: "Figs"}
	plums := proto.HistoryAuthor{Kind: proto.AuthorSession, Name: "Plums"}
	run := func(session string, by proto.HistoryAuthor, start, end int) shellRun {
		return shellRun{session: session, by: by, start: t0.Add(time.Duration(start) * time.Second), end: t0.Add(time.Duration(end) * time.Second)}
	}
	one := []shellRun{run("a", figs, 0, 10)}
	for _, c := range []struct {
		name             string
		runs             []shellRun
		committed, moved time.Time
		want             proto.HistoryAuthor
	}{
		{"made and moved during the command", one, at(3), at(3), figs},
		{"in the command's first second, which git rounds down", one, at(0), at(0), figs},
		{"an older commit moved to, as by a checkout", one, at(-600), at(3), proto.HistoryAuthor{}},
		{"made during the command, moved to after it", one, at(3), at(60), proto.HistoryAuthor{}},
		{"no command", nil, at(3), at(3), proto.HistoryAuthor{}},
		{"two sessions' commands", []shellRun{run("a", figs, 0, 10), run("b", plums, 2, 8)}, at(5), at(5), proto.HistoryAuthor{}},
		{"made in one session's command, moved in another's", []shellRun{run("a", figs, 0, 4), run("b", plums, 8, 20)}, at(2), at(12), proto.HistoryAuthor{}},
		// New sessions are all called Claude until renamed: the name alone
		// would credit one session with another's commit.
		{"made and moved by two sessions of the same name", []shellRun{run("a", figs, 0, 4), run("b", figs, 8, 20)}, at(2), at(12), proto.HistoryAuthor{}},
	} {
		if got := commitWriter(c.runs, RefMove{Commit: "c", Committed: c.committed, Moved: c.moved}); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// What a sweep finds in the reflog while a session's command ran is kept
// across a restart, is bounded, and goes with history's retention.
func TestCommitSessionsAreKeptBoundedAndPruned(t *testing.T) {
	f := newFixture(t)
	file := CommitsFile(filepath.Join(t.TempDir(), "commits.json"))
	f.Book = f.reopenWith(t, file)
	figs := proto.HistoryAuthor{Kind: proto.AuthorSession, Name: "Figs"}
	f.ShellStarted(dir, "s1", "call-1", figs)
	made := f.now.Add(time.Second)
	f.src.Reflog[dir] = []RefMove{
		{Commit: "new", Committed: made, Moved: made},
		{Commit: "old", Committed: f.now.Add(-time.Hour), Moved: made}, // checked out, not made
	}
	f.now = f.now.Add(5 * time.Second)
	f.ShellEnded(dir, "s1", "call-1")
	f.Sweep(dir)
	if f.CommitSession("new") != "Figs" || f.CommitSession("old") != "" {
		t.Fatalf("new %q, old %q", f.CommitSession("new"), f.CommitSession("old"))
	}
	if again := f.reopenWith(t, file); again.CommitSession("new") != "Figs" {
		t.Error("lost across a restart")
	}

	var many []string
	for i := range maxCommits + 1 {
		many = append(many, fmt.Sprint("c", i))
	}
	f.now = f.now.Add(time.Minute)
	f.MadeBy(many, "Plums")
	if f.CommitSession("new") != "" || f.CommitSession("c0") != "Plums" {
		t.Errorf("the oldest was not dropped first: new %q", f.CommitSession("new"))
	}
	if len(f.made) != maxCommits {
		t.Errorf("%d kept", len(f.made))
	}

	f.now = f.now.Add(f.lim.Age + time.Hour)
	if err := f.Prune(); err != nil {
		t.Fatal(err)
	}
	if f.CommitSession("c0") != "" || len(f.reopenWith(t, file).made) != 0 {
		t.Error("kept past history's age")
	}
}

// The reflog on disk: a commit made in the checkout, and HEAD moved to an
// older one, each with when HEAD moved and when the commit was made.
func TestCheckoutsReadTheReflog(t *testing.T) {
	repo := t.TempDir()
	gittest.Run(t, repo, "init", "-q")
	gittest.Run(t, repo, "commit", "-q", "--allow-empty", "-m", "one")
	first := gittest.Run(t, repo, "rev-parse", "HEAD")
	gittest.Run(t, repo, "commit", "-q", "--allow-empty", "-m", "two")
	second := gittest.Run(t, repo, "rev-parse", "HEAD")
	gittest.Run(t, repo, "checkout", "-q", first)
	moves, err := Checkouts{}.Moves(repo, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(moves) != 3 || moves[0].Commit != first || moves[1].Commit != second || moves[2].Commit != first {
		t.Fatalf("moves %+v", moves)
	}
	if d := time.Since(moves[1].Moved); d < 0 || d > time.Minute || moves[1].Committed.IsZero() {
		t.Errorf("times %+v", moves[1])
	}
	if later, _ := (Checkouts{}).Moves(repo, time.Now().Add(time.Hour)); len(later) != 0 {
		t.Errorf("moves after since: %+v", later)
	}
}

// Reading the reflog checks no signatures: with log.showSignature set, git
// would run the gpg.program the repository names on each signed commit.
func TestTheReflogRunsNoSignatureProgram(t *testing.T) {
	repo := t.TempDir()
	marker := filepath.ToSlash(filepath.Join(t.TempDir(), "ran"))
	program := filepath.Join(t.TempDir(), "gpg.sh")
	if err := os.WriteFile(program, []byte("#!/bin/sh\necho ran >> '"+marker+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	gittest.Run(t, repo, "init", "-q")
	gittest.Run(t, repo, "commit", "-q", "--allow-empty", "-m", "one")
	tree := gittest.Run(t, repo, "rev-parse", "HEAD^{tree}")
	signed := "tree " + tree + "\n" +
		"author A <a@example.com> 1700000000 +0000\n" +
		"committer A <a@example.com> 1700000000 +0000\n" +
		"gpgsig -----BEGIN PGP SIGNATURE-----\n \n abc\n -----END PGP SIGNATURE-----\n\nsigned\n"
	object := filepath.Join(t.TempDir(), "commit")
	if err := os.WriteFile(object, []byte(signed), 0o644); err != nil {
		t.Fatal(err)
	}
	id := gittest.Run(t, repo, "hash-object", "-t", "commit", "-w", object)
	gittest.Run(t, repo, "update-ref", "-m", "move", "HEAD", id)
	gittest.Run(t, repo, "config", "log.showSignature", "true")
	gittest.Run(t, repo, "config", "gpg.program", filepath.ToSlash(program))
	moves, err := Checkouts{}.Moves(repo, time.Now().Add(-time.Hour))
	if err != nil || len(moves) == 0 || moves[0].Commit != id {
		t.Fatalf("moves %+v, %v", moves, err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("reading the reflog ran the repository's gpg.program")
	}
}

// commits.json only says which session made a commit, so a damaged one is
// started over rather than keeping the host from starting.
func TestADamagedCommitsFileIsStartedOver(t *testing.T) {
	f := newFixture(t)
	path := filepath.Join(t.TempDir(), "commits.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if b := f.reopenWith(t, CommitsFile(path)); b.CommitSession("c0") != "" {
		t.Error("a damaged file credited a commit")
	}
}
