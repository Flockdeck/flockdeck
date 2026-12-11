package vcs

import (
	"context"
	"errors"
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

// LineLog is the commits that changed lines p.Start to p.End of a file, as
// the last commit has them, newest first, each with its diff of just those
// lines. git follows the lines up through the file's history as they move.
func LineLog(ctx context.Context, dir string, p proto.LineLogParams) (proto.LineLogResult, error) {
	res := proto.LineLogResult{Commits: []proto.LineChange{}}
	if p.Start < 1 || p.End < p.Start {
		return res, coded(proto.CodeInvalid, "pick the lines from line 1 on")
	}
	if tracked, err := readsVersions(ctx, dir, p.Path, "follow"); err != nil || !tracked {
		return res, err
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
		"-L", strconv.Itoa(p.Start)+","+strconv.Itoa(p.End)+":"+p.Path, // -L reads a name, not a pathspec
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
