package vcs

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

const (
	// maxBlameRead is the most of git blame's output read.
	maxBlameRead = 16 << 20
	// maxBlameRanges keeps a blame inside one control frame, with a commit
	// for each range at worst.
	maxBlameRanges = 2500
)

// blameTimeout bounds one blame. It is a variable so a test can shorten it.
var blameTimeout = 10 * time.Second

// notCommitted is the id git blame gives lines that are not committed, in a
// repository of SHA-1 objects and in one of SHA-256 objects.
var notCommitted = []string{strings.Repeat("0", 40), strings.Repeat("0", 64)}

// Blame says which commit last changed each line of the file on disk. A file
// git does not track has no commits.
func Blame(ctx context.Context, dir, path string) (proto.BlameResult, error) {
	res := proto.BlameResult{Commits: []proto.CommitInfo{}, Ranges: []proto.BlameRange{}}
	if tracked, err := readsVersions(ctx, dir, path, "annotate"); err != nil || !tracked {
		return res, err
	}
	ctx, cancel := context.WithTimeout(ctx, blameTimeout)
	defer cancel()
	// No textconv driver runs, and no ignore-revs file is read: git quotes a
	// line of it that is not a commit in its error.
	out, err := gitx.ReadOnlyCapped(ctx, dir, maxBlameRead, "--no-optional-locks",
		"blame", "--porcelain", "--no-textconv", "--no-ignore-revs-file", "--", path) // blame reads a name, not a pathspec
	switch {
	case errors.Is(err, gitx.ErrTooLarge):
		return res, coded(proto.CodeTooLarge, "this file is too large to annotate")
	case ctx.Err() != nil:
		return res, coded(proto.CodeTooLarge, "annotating this file took longer than "+blameTimeout.String())
	case err != nil:
		return res, gitFailed(err)
	}
	return parseBlame(out), nil
}

// readsVersions runs the checks before git reads a file and each version of
// it, as blame and a line history do: the path is one the checkout shows, and
// is tracked (false and no error when not), the file is not too large to
// what, and the repository's own configuration names no program that reading
// it would run.
func readsVersions(ctx context.Context, dir, path, what string) (bool, error) {
	if err := visible(dir, path); err != nil {
		return false, err
	}
	if _, err := repo(ctx, dir); err != nil {
		return false, err
	}
	tracked, err := gitx.ReadOnly(ctx, dir, "ls-files", "-z", "--", literal(path))
	if err != nil {
		return false, gitFailed(err)
	}
	if tracked == "" {
		return false, nil
	}
	// The size also refuses a path that leaves the checkout through a link.
	if size, err := files.Size(dir, path); err != nil {
		return false, err
	} else if size >= proto.MaxFileSize {
		return false, coded(proto.CodeTooLarge, "this file is too large to "+what)
	}
	// Reading the file on disk runs the clean filter the repository's own
	// configuration names, as a status does.
	if err := gitx.UnsafeReadConfig(ctx, dir); err != nil {
		return false, gitFailed(err)
	}
	return true, nil
}

// parseBlame reads `git blame --porcelain`: for each line a header naming its
// commit and its line number in the file, the commit's details the first time
// it is named, and the line's text after a tab.
func parseBlame(out string) proto.BlameResult {
	res := proto.BlameResult{Commits: []proto.CommitInfo{}, Ranges: []proto.BlameRange{}}
	index := map[string]int{notCommitted[0]: -1, notCommitted[1]: -1}
	var cur *proto.CommitInfo
	var when, zone string
	line := 0
	add := func(id string) {
		i := index[id]
		if n := len(res.Ranges); n > 0 && res.Ranges[n-1].Commit == i && res.Ranges[n-1].Line+res.Ranges[n-1].Count == line {
			res.Ranges[n-1].Count++
			return
		}
		if len(res.Ranges) == maxBlameRanges {
			res.Truncated = true
			return
		}
		res.Ranges = append(res.Ranges, proto.BlameRange{Line: line, Count: 1, Commit: i})
	}
	var id string
	for text := range strings.SplitSeq(out, "\n") {
		if res.Truncated {
			break
		}
		if strings.HasPrefix(text, "\t") {
			if cur != nil {
				cur.Date = blameDate(when, zone)
				cur = nil
			}
			add(id)
			continue
		}
		key, value, _ := strings.Cut(text, " ")
		if (len(key) == 40 || len(key) == 64) && commitID.MatchString(key) {
			id = key
			f := strings.Fields(value)
			if len(f) >= 2 {
				line, _ = strconv.Atoi(f[1])
			}
			if _, seen := index[id]; !seen {
				index[id] = len(res.Commits)
				res.Commits = append(res.Commits, proto.CommitInfo{ID: id, Parents: []string{}})
				cur = &res.Commits[len(res.Commits)-1]
			}
			continue
		}
		if cur == nil {
			continue
		}
		switch key {
		case "author":
			cur.Author = value
		case "author-mail":
			cur.Email = strings.Trim(value, "<>")
		case "author-time":
			when = value
		case "author-tz":
			zone = value
		case "summary":
			cur.Subject = value
		}
	}
	return res
}

// blameDate is RFC 3339 for git's seconds and "+hhmm" zone.
func blameDate(seconds, zone string) string {
	s, err := strconv.ParseInt(seconds, 10, 64)
	if err != nil {
		return ""
	}
	at := time.Unix(s, 0).UTC()
	if t, err := time.Parse("-0700", zone); err == nil {
		at = at.In(t.Location())
	}
	return at.Format(time.RFC3339)
}
