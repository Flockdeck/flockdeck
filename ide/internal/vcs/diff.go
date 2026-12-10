package vcs

import (
	"context"
	"errors"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

const (
	// maxDiff is the most diff sent: a response has to fit a control frame
	// once it is escaped as JSON.
	maxDiff = 256 << 10
	// maxDiffRead is the most diff read at all.
	maxDiffRead = 16 << 20
)

var diffArgs = []string{"--no-optional-locks", "diff", "--no-color", "--no-ext-diff", "--no-textconv",
	"--ignore-submodules=dirty", "--find-renames", "--src-prefix=a/", "--dst-prefix=b/", "--relative"}

// emptyTree is what a diff is against before the first commit.
const emptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

// Diff is the unified diff of one path from the last commit: to the index when
// staged, and otherwise to the working tree, which is what Commit records. An
// untracked file is shown as added.
func Diff(ctx context.Context, dir, path string, staged bool) (proto.DiffResult, error) {
	var res proto.DiffResult
	if err := checkPath(path); err != nil {
		return res, err
	}
	st, err := Status(ctx, "", dir)
	if err != nil {
		return res, err
	}
	c, changed := find(st.Changes, path)
	if !changed {
		return res, nil
	}
	if c.Index == "?" {
		if staged {
			return res, nil
		}
		text, err := gitx.Diff(dir, path)
		if err != nil {
			return res, gitFailed(err)
		}
		return diffResult(text), nil
	}
	args := append([]string(nil), diffArgs...)
	switch {
	case staged:
		args = append(args, "--cached")
	case st.Head == "":
		args = append(args, emptyTree)
	default:
		args = append(args, "HEAD")
	}
	args = append(args, "--", literal(path))
	if c.From != "" {
		args = append(args, literal(c.From))
	}
	return readDiff(ctx, dir, args)
}

// readDiff runs a git diff, keeping at most maxDiffRead of it.
func readDiff(ctx context.Context, dir string, args []string) (proto.DiffResult, error) {
	text, err := gitx.ReadOnlyCapped(ctx, dir, maxDiffRead, args...)
	if errors.Is(err, gitx.ErrTooLarge) {
		return proto.DiffResult{Truncated: true}, nil
	}
	if err != nil {
		return proto.DiffResult{}, gitFailed(err)
	}
	return diffResult(text), nil
}

// diffResult is the part of a diff that is sent, and whether it is binary.
func diffResult(text string) proto.DiffResult {
	var res proto.DiffResult
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(line, "@@") {
			break
		}
		if strings.HasPrefix(line, "Binary files ") {
			res.Binary = true
		}
	}
	res.Diff, res.Truncated = cut(text)
	return res
}

// cut keeps the whole lines of a diff that fit.
func cut(text string) (string, bool) {
	if len(text) <= maxDiff {
		return text, false
	}
	if i := strings.LastIndexByte(text[:maxDiff], '\n'); i >= 0 {
		return text[:i+1], true
	}
	return api.Clip(text, maxDiff), true
}
