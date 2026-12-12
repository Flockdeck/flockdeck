package vcs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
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

// diffFlags are the options of every diff the host reads: no colour, and no
// program the repository's config names. Renames are found whatever
// diff.renames says.
var diffFlags = []string{"--no-color", "--no-ext-diff", "--no-textconv", "--find-renames"}

// viewFlags are diffFlags for the checkout's own views: paths from the
// checkout's folder, and a submodule's own uncommitted work left out.
var viewFlags = slices.Concat(diffFlags, []string{"--ignore-submodules=dirty", "--src-prefix=a/", "--dst-prefix=b/", "--relative"})

// The git commands a diff is read with. git diff rewrites the index when it
// reads the working tree and finds a file's stat data stale, taking
// index.lock under whoever else works in the checkout, an agent's git
// commands among them, and --no-optional-locks does not stop it. The plumbing
// commands never write the index, and leave out a file whose stat data is
// stale but whose content is the same.
const (
	diffCommits  = "diff"       // reads no working tree: between commits, or with --cached the index
	diffFiles    = "diff-files" // the index to the working tree
	diffWorktree = "diff-index" // a commit to the working tree
)

// patchArgs are a patch read with command, one of those, and viewFlags.
func patchArgs(command string, args ...string) []string {
	return slices.Concat([]string{"--no-optional-locks", command, "--patch"}, viewFlags, args)
}

// emptyTree is what a diff is against before the first commit: the id of a
// tree with nothing in it, which depends on the repository's object format.
func emptyTree(ctx context.Context, dir string) string {
	if out, err := gitx.ReadOnly(ctx, dir, "rev-parse", "--show-object-format"); err == nil && strings.TrimSpace(out) == "sha256" {
		return "6ef19b41225c5369f1c104d45d8d85efa9b057b53b14b4b9b939dd74decc5321"
	}
	return "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
}

// lastCommit is what a diff since the last commit starts from: HEAD, or the
// empty tree on a branch with no commits yet.
func lastCommit(ctx context.Context, dir string, st proto.StatusResult) string {
	if st.Head == "" {
		return emptyTree(ctx, dir)
	}
	return "HEAD"
}

// withSource is the pathspecs of a change: its path and, for a rename, the
// name it had, since git shows a rename as one only with both names.
func withSource(c proto.Change) []string {
	if c.From == "" {
		return []string{literal(c.Path)}
	}
	return []string{literal(c.Path), literal(c.From)}
}

// Side is which two states of a path a diff compares.
type Side int

const (
	// SinceCommit is the last commit to the working tree: what Commit records.
	SinceCommit Side = iota
	// Staged is the last commit to the index.
	Staged
	// Unstaged is the index to the working tree: what staging would add.
	Unstaged
)

// Diff is the unified diff of one path on one side. An untracked file is shown
// as added, and has nothing staged.
func Diff(ctx context.Context, dir, path string, side Side) (proto.DiffResult, error) {
	text, err := diffText(ctx, dir, path, side)
	if errors.Is(err, gitx.ErrTooLarge) {
		return proto.DiffResult{Truncated: true}, nil
	}
	if err != nil {
		return proto.DiffResult{}, err
	}
	return diffResult(text), nil
}

// diffText is the whole of a path's diff on one side, at most maxDiffRead of
// it, and "" for a path with no changes. It is gitx.ErrTooLarge past that.
func diffText(ctx context.Context, dir, path string, side Side) (string, error) {
	if err := checkPath(path); err != nil {
		return "", err
	}
	st, err := Status(ctx, "", dir)
	if err != nil {
		return "", err
	}
	c, changed := find(st.Changes, path)
	if !changed {
		return "", nil
	}
	if side != Staged {
		if err := notStateFile(dir, path); err != nil {
			return "", err
		}
	}
	if c.Index == "?" {
		if side == Staged {
			return "", nil
		}
		text, err := gitx.Diff(dir, path)
		return text, gitFailed(err)
	}
	var args []string
	switch side {
	case Staged:
		args = patchArgs(diffCommits, "--cached") // reads no working tree: --cached
	case Unstaged:
		args = patchArgs(diffFiles)
	default:
		args = patchArgs(diffWorktree, lastCommit(ctx, dir, st))
	}
	args = append(args, "--")
	// The index holds a rename under its new name only.
	if side == Unstaged {
		args = append(args, literal(path))
	} else {
		args = append(args, withSource(c)...)
	}
	text, err := gitx.ReadOnlyCapped(ctx, dir, maxDiffRead, args...)
	if errors.Is(err, gitx.ErrTooLarge) {
		return "", err
	}
	return text, gitFailed(err)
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
	if text != "" {
		res.Version = diffVersion(text)
	}
	return res
}

// diffVersion names a diff's whole text.
func diffVersion(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:16])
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
