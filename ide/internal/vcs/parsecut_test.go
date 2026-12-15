package vcs

import (
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// Each parser of git's output reads any part of it, from none to all, without
// a panic: under load git's output may be cut short or be empty, and a
// parser that indexed past it took the request with it, or in a goroutine
// of its own the host. The outputs are git's own, of a repository with a
// commit, a change, a rename, and a new file, so every kind of
// record each parser reads is in them.
func TestEveryCutOfGitsOutputParsesWithoutAPanic(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "a.txt", "one\ntwo\n")
	write(t, work, "b.txt", "bee\n")
	commitAll(t, work, "two files")
	git(t, work, "mv", "b.txt", "c.txt")
	write(t, work, "a.txt", "one\nTWO\n")
	write(t, work, "new.txt", "new\n")
	layout := newCommitLayout()

	outputs := map[string]string{
		"status":      git(t, work, "--no-optional-locks", "status", "--porcelain=v2", "--branch", "-z", "--untracked-files=all"),
		"log":         git(t, work, append(append([]string(nil), logArgs...), layout.format(true), "-n", "5")...),
		"numstat":     git(t, work, "diff", "--cached", "--numstat", "-z", "--find-renames"),
		"name-status": git(t, work, "diff", "--cached", "--name-status", "-z", "--find-renames"),
		"blame":       git(t, work, "blame", "--porcelain", "--", "a.txt"),
	}
	parsers := map[string]func(string){
		"status":      func(s string) { var res proto.StatusResult; parseStatus(s, "", &res) },
		"log":         func(s string) { layout.parse(s, true); layout.parse(s, false) },
		"numstat":     func(s string) { parseNumstat(s, true); parseNumstat(s, false) },
		"name-status": func(s string) { parseNameStatus(s) },
		"blame":       func(s string) { parseBlame(s) },
	}
	for name, out := range outputs {
		if out == "" {
			t.Fatalf("git gave no %s to cut", name)
		}
		for n := 0; n <= len(out); n++ {
			func() {
				defer func() {
					if p := recover(); p != nil {
						t.Fatalf("%s cut to %d bytes, %q: %v", name, n, out[:n], p)
					}
				}()
				parsers[name](out[:n])
			}()
		}
	}
}
