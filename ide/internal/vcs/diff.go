package vcs

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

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

// Diff is the unified diff of one path: of the index against the last commit
// when staged, and otherwise of the working tree against the index. An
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
	var text string
	if c.Index == "?" {
		if staged {
			return res, nil
		}
		if text, err = gitx.Diff(dir, path); err != nil {
			return res, gitFailed(err)
		}
	} else {
		args := append([]string(nil), diffArgs...)
		if staged {
			args = append(args, "--cached")
		}
		args = append(args, "--", literal(path))
		if c.From != "" {
			args = append(args, literal(c.From))
		}
		text, err = gitx.ReadOnlyCapped(ctx, dir, maxDiffRead, args...)
		if errors.Is(err, gitx.ErrTooLarge) {
			res.Truncated = true
			return res, nil
		}
		if err != nil {
			return res, gitFailed(err)
		}
	}
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(line, "@@") {
			break
		}
		if strings.HasPrefix(line, "Binary files ") {
			res.Binary = true
		}
	}
	res.Diff, res.Truncated = cut(text)
	return res, nil
}

// cut keeps the whole lines of a diff that fit.
func cut(text string) (string, bool) {
	if len(text) <= maxDiff {
		return text, false
	}
	text = text[:maxDiff]
	if i := strings.LastIndexByte(text, '\n'); i >= 0 {
		return text[:i+1], true
	}
	for len(text) > 0 && !utf8.ValidString(text[len(text)-1:]) {
		text = text[:len(text)-1]
	}
	return text, true
}
