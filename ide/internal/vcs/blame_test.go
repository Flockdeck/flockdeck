package vcs

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

func TestBlameNamesTheCommitOfEachLine(t *testing.T) {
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
