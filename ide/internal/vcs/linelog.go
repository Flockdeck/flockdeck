package vcs

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// maxLineLogRead is the most of git log -L's output read.
const maxLineLogRead = 4 << 20

// lineLogTimeout bounds one line history. A variable so a test can shorten it.
var lineLogTimeout = 10 * time.Second

// LineLog is the commits that changed lines p.Start to p.End of the file on
// disk, newest first, each with its diff of just those lines. The lines are
// placed in the last commit through the uncommitted changes, and git follows
// them from there through the file's history as they move.
func LineLog(ctx context.Context, dir string, p proto.LineLogParams) (proto.LineLogResult, error) {
	res := proto.LineLogResult{Commits: []proto.LineChange{}}
	// A file read is under proto.MaxFileSize bytes, so it has fewer lines than
	// that. Past it, an end a device sent ran the placing of the lines, line
	// by line, as good as for ever, before git said the file was shorter.
	if p.Start < 1 || p.End < p.Start || p.End > proto.MaxFileSize {
		return res, coded(proto.CodeInvalid, "pick the lines from line 1 on")
	}
	if tracked, err := readsVersions(ctx, dir, p.Path, "follow"); err != nil || !tracked {
		return res, err
	}
	changes, err := diffText(ctx, dir, p.Path, SinceCommit)
	if errors.Is(err, gitx.ErrTooLarge) {
		return res, coded(proto.CodeTooLarge, "the uncommitted changes to this file are too large to place these lines")
	}
	if err != nil {
		return res, err
	}
	res.Start, res.End, res.Uncommitted = committedLines(changes, p.Start, p.End)
	// The last commit has a file renamed since under its old name.
	if st, err := changesOf(ctx, dir); err == nil {
		if c, ok := find(st.Changes, p.Path); ok {
			res.RenamedFrom = c.From
		}
	}
	at := p.Path
	if res.RenamedFrom != "" {
		at = res.RenamedFrom
	}
	if res.Start == 0 {
		return res, nil // every line asked for is uncommitted
	}
	head, err := resolveCommit(ctx, dir, "HEAD")
	if err != nil {
		return res, nil // nothing committed yet
	}
	ctx, cancel := context.WithTimeout(ctx, lineLogTimeout)
	defer cancel()
	layout := newCommitLayout()
	args := append(append([]string(nil), logArgs...), layout.format(false), "--no-ext-diff", "--no-textconv",
		"-n", strconv.Itoa(proto.MaxLineLogCommits+1),
		"-L", strconv.Itoa(res.Start)+","+strconv.Itoa(res.End)+":"+at, // -L reads a name, not a pathspec
		head, "--")
	out, err := gitx.ReadOnlyCapped(ctx, dir, maxLineLogRead, args...)
	switch {
	case errors.Is(err, gitx.ErrTooLarge):
		return res, coded(proto.CodeTooLarge, "the history of these lines is too large; pick fewer lines")
	case ctx.Err() != nil:
		return res, coded(proto.CodeTooLarge, "following these lines took longer than "+lineLogTimeout.String())
	case err != nil:
		return res, gitFailed(err)
	}
	commits, _ := layout.parse(out, false)
	if len(commits) > proto.MaxLineLogCommits {
		commits, res.Truncated = commits[:proto.MaxLineLogCommits], true
	}
	for _, c := range commits {
		// The diff follows the format, after the subject's line.
		subject, diff, _ := strings.Cut(c.Subject, "\n")
		c.Subject = strings.TrimRight(subject, "\r")
		res.Commits = append(res.Commits, proto.LineChange{CommitInfo: c, Diff: strings.TrimLeft(diff, "\n")})
	}
	return res, nil
}

// hunkHeading is a "@@" heading: each side's first line, and its count.
var hunkHeading = regexp.MustCompile(`^@@ -(\d+)(,\d+)? \+(\d+)(,\d+)? @@`)

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// committedLines places lines start to end of a file on disk in the file as
// last committed, through the diff from the last commit to the disk: the
// first and last of them that are committed, and how many are not. A line
// the diff adds is not committed. With none committed, from and to are 0.
func committedLines(diff string, start, end int) (from, to, uncommitted int) {
	// delta is a committed line's number less its number on disk, as it
	// stands after the hunks read so far.
	delta, old, now := 0, 0, 0
	inHunk := false
	place := func(line, at int, committed bool) {
		if line < start || line > end {
			return
		}
		if !committed {
			uncommitted++
			return
		}
		if from == 0 {
			from = at
		}
		to = at
	}
	// next is the first line on disk not yet placed.
	next := start
	flush := func(before int) {
		for ; next < before && next <= end; next++ {
			place(next, next+delta, true)
		}
	}
	for text := range strings.SplitSeq(diff, "\n") {
		if strings.HasPrefix(text, "@@") {
			m := hunkHeading.FindStringSubmatch(text)
			if m == nil {
				continue
			}
			// A side of no lines is numbered by the line before it.
			old, now = atoi(m[1]), atoi(m[3])
			if m[2] == ",0" {
				old++
			}
			if m[4] == ",0" {
				now++
			}
			flush(now)
			inHunk = true
			continue
		}
		if !inHunk || text == "" {
			continue
		}
		switch text[0] {
		case ' ':
			if now >= next {
				place(now, old, true)
				next = now + 1
			}
			old++
			now++
		case '-':
			old++
		case '+':
			if now >= next {
				place(now, 0, false)
				next = now + 1
			}
			now++
		default:
			continue
		}
		delta = old - now
	}
	flush(end + 1)
	return from, to, uncommitted
}
