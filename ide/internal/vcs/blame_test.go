package vcs

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

func TestBlameNamesTheCommitOfEachLine(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	first := git(t, work, "rev-parse", "HEAD")
	write(t, work, "a.txt", "one\ntwo\nthree\n")
	second := commitAll(t, work, "add two lines")
	write(t, work, "a.txt", "one\nTWO\nthree\nfour\n")

	b, err := Blame(ctx, work, "a.txt")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range b.Ranges {
		id := "none"
		if r.Commit >= 0 {
			id = b.Commits[r.Commit].ID
		}
		for range r.Count {
			got = append(got, id)
		}
	}
	want := []string{first, "none", second, "none"}
	if !slices.Equal(got, want) {
		t.Errorf("lines blamed on %q, want %q", got, want)
	}
	for _, c := range b.Commits {
		if c.ID == second && (c.Subject != "add two lines" || c.Author == "" || c.Date == "") {
			t.Errorf("commit %+v", c)
		}
	}
}

func TestBlameOfAnUntrackedFileHasNoCommits(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "new.txt", "fresh\n")
	b, err := Blame(ctx, work, "new.txt")
	if err != nil || len(b.Ranges) != 0 || len(b.Commits) != 0 {
		t.Errorf("blame of an untracked file: %v %+v", err, b)
	}
}

func TestBlameStopsAtItsTimeLimit(t *testing.T) {
	work, _ := repos(t)
	was := blameTimeout
	blameTimeout = time.Nanosecond
	t.Cleanup(func() { blameTimeout = was })
	_, err := Blame(ctx, work, "a.txt")
	code(t, err, proto.CodeTooLarge)
}

func TestBlameKeepsUnderItsRangeLimit(t *testing.T) {
	t.Parallel()
	var out string
	ids := []string{"1111111111111111111111111111111111111111", "2222222222222222222222222222222222222222"}
	for line := 1; line <= maxBlameRanges+5; line++ {
		id := ids[line%2]
		out += id + " 1 " + strconv.Itoa(line) + " 1\nauthor A\nsummary s\n\tx\n"
	}
	b := parseBlame(out)
	if !b.Truncated || len(b.Ranges) != maxBlameRanges || len(b.Commits) != 2 {
		t.Errorf("truncated %v, %d ranges, %d commits", b.Truncated, len(b.Ranges), len(b.Commits))
	}
}

// A watcher may ask for blame, so it must not run what the repository's own
// configuration names: a textconv driver, a clean filter, or an ignore-revs
// file read back into an error.
func TestBlameRunsNothingTheRepositoryNames(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	marker := filepath.ToSlash(filepath.Join(t.TempDir(), "ran"))
	write(t, work, ".gitattributes", "*.txt diff=x\n")
	write(t, work, "a.txt", "one\n")
	commitAll(t, work, "textconv")
	git(t, work, "config", "diff.x.textconv", "echo ran >> '"+marker+"'; cat")

	if _, err := Blame(ctx, work, "a.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("blame ran the repository's textconv driver")
	}

	// Another checkout, since the config check is remembered for a moment.
	work, _ = repos(t)
	write(t, work, ".gitattributes", "*.txt filter=x\n")
	commitAll(t, work, "filter")
	git(t, work, "config", "filter.x.clean", "echo ran >> '"+marker+"'; cat")
	_, err := Blame(ctx, work, "a.txt")
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Fatal("blame ran the repository's clean filter")
	}
	if err == nil {
		t.Error("blame answered for a repository whose config runs a clean filter")
	}
}

func TestBlameDoesNotQuoteTheIgnoreRevsFile(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	secret := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(secret, []byte("SECRET-TOKEN\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git(t, work, "config", "blame.ignoreRevsFile", secret)
	_, err := Blame(ctx, work, "a.txt")
	if err != nil && strings.Contains(err.Error(), "SECRET") {
		t.Errorf("blame's error quotes the ignore-revs file: %v", err)
	}
	if e := new(proto.Error); errors.As(err, &e) && strings.Contains(e.Detail, "SECRET") {
		t.Errorf("blame's error detail quotes the ignore-revs file: %s", e.Detail)
	}
}

func TestBlameRefusesAFileTooLargeToRead(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "big.txt", strings.Repeat("x\n", proto.MaxFileSize/2+1))
	commitAll(t, work, "big")
	_, err := Blame(ctx, work, "big.txt")
	code(t, err, proto.CodeTooLarge)
}

// A repository of SHA-256 objects names commits with 64 hex characters.
func TestBlameReadsSHA256Ids(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	git(t, work, "init", "--object-format=sha256", "--initial-branch=main")
	setup(t, work)
	write(t, work, "a.txt", "one\n")
	id := commitAll(t, work, "first")
	write(t, work, "a.txt", "one\ntwo\n")
	b, err := Blame(ctx, work, "a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Commits) != 1 || b.Commits[0].ID != id || len(b.Ranges) != 2 || b.Ranges[0].Line != 1 || b.Ranges[0].Commit != 0 || b.Ranges[1].Commit != -1 {
		t.Fatalf("%+v", b)
	}
}
