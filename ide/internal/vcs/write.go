package vcs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// selected checks paths and returns the checkout's status with the change of
// each path.
func selected(ctx context.Context, dir string, paths []string) (proto.StatusResult, []proto.Change, error) {
	var none proto.StatusResult
	if len(paths) == 0 {
		return none, nil, coded(proto.CodeInvalid, "no files were chosen")
	}
	for _, p := range paths {
		if err := checkPath(p); err != nil {
			return none, nil, err
		}
	}
	st, err := Status(ctx, "", dir)
	if err != nil {
		return st, nil, err
	}
	changes := make([]proto.Change, 0, len(paths))
	for _, p := range paths {
		c, ok := find(st.Changes, p)
		if !ok {
			return st, nil, coded(proto.CodeConflict, p+" has no changes any more")
		}
		changes = append(changes, c)
	}
	return st, changes, nil
}

// specs is the paths of the changes, a rename's old name included, as git reads
// them from stdin. keep leaves one out when it reports false.
func specs(changes []proto.Change, keep func(proto.Change, string) bool) string {
	var b strings.Builder
	for _, c := range changes {
		for _, p := range []string{c.Path, c.From} {
			if p != "" && keep(c, p) {
				b.WriteString(literal(p))
				b.WriteByte(0)
			}
		}
	}
	return b.String()
}

func onStdin(args ...string) []string {
	return append(args, "--pathspec-from-file=-", "--pathspec-file-nul")
}

// addable reports whether git add takes the path: it refuses one that is
// neither in the working tree nor in the index, as a staged deletion or the old
// name of a staged rename is.
func addable(c proto.Change, path string) bool {
	if path == c.From {
		return c.Index != "R"
	}
	return !(c.Index == "D" && c.Worktree == ".")
}

func stage(dir string, changes []proto.Change) error {
	if spec := specs(changes, addable); spec != "" {
		return gitFailed(gitx.WriteIndex(dir, spec, onStdin("add", "--all")...))
	}
	return nil
}

// Stage adds the paths, as they are in the working tree, to the index.
func Stage(ctx context.Context, dir string, paths []string) error {
	_, changes, err := selected(ctx, dir, paths)
	if err != nil {
		return err
	}
	return stage(dir, changes)
}

// Commit records the paths as they are in the working tree, and nothing else
// that may be staged. It fails with a conflict when expectedHead is set and the
// branch has moved from it. The repository's hooks run.
func Commit(ctx context.Context, dir string, paths []string, message, expectedHead string) (proto.CommitResult, error) {
	var res proto.CommitResult
	if strings.TrimSpace(message) == "" {
		return res, coded(proto.CodeInvalid, "the commit message is empty")
	}
	st, changes, err := selected(ctx, dir, paths)
	if err != nil {
		return res, err
	}
	if expectedHead != "" && expectedHead != st.Head {
		return res, coded(proto.CodeConflict, "the branch has a new commit since the changes were listed")
	}
	for _, c := range changes {
		if c.Conflict {
			return res, coded(proto.CodeGit, c.Path+" has an unresolved merge conflict")
		}
	}
	if err := stage(dir, changes); err != nil {
		return res, err
	}
	// The message goes in a file: stdin carries the paths, and a command line
	// has room for neither.
	file, err := messageFile(message)
	if err != nil {
		return res, err
	}
	defer os.Remove(file)
	all := func(proto.Change, string) bool { return true }
	err = gitx.WriteIndex(dir, specs(changes, all), onStdin("commit", "--only", "-F", file)...)
	if err != nil {
		return res, gitFailed(err)
	}
	head, err := gitx.ReadOnly(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		return res, gitFailed(err)
	}
	res.Commit = strings.TrimSpace(head)
	return res, nil
}

func messageFile(message string) (string, error) {
	f, err := os.CreateTemp("", "flockdeck-commit-*")
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(message)
	if err = errors.Join(err, f.Close()); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// Revert returns the paths to the last commit. A file that is not in it is
// deleted.
func Revert(ctx context.Context, dir string, paths []string) error {
	st, changes, err := selected(ctx, dir, paths)
	if err != nil {
		return err
	}
	var tracked, added strings.Builder
	var untracked []string
	for _, c := range changes {
		switch {
		case c.Index == "?":
			untracked = append(untracked, c.Path)
		case st.Head == "" || c.Index == "A" || c.Index == "C" || c.Index == "R":
			added.WriteString(literal(c.Path) + "\x00")
			if c.Index == "R" && c.From != "" {
				tracked.WriteString(literal(c.From) + "\x00")
			}
		default:
			tracked.WriteString(literal(c.Path) + "\x00")
		}
	}
	if added.Len() > 0 {
		if err := gitx.WriteIndex(dir, added.String(), onStdin("rm", "--force", "--quiet")...); err != nil {
			return gitFailed(err)
		}
	}
	if tracked.Len() > 0 {
		if err := gitx.WriteIndex(dir, tracked.String(), onStdin("restore", "--source=HEAD", "--staged", "--worktree")...); err != nil {
			return gitFailed(err)
		}
	}
	if len(untracked) > 0 {
		// A root, so that a folder swapped for a link cannot lead outside.
		root, err := os.OpenRoot(dir)
		if err != nil {
			return gitFailed(err)
		}
		defer root.Close()
		for _, p := range untracked {
			if err := root.Remove(filepath.FromSlash(strings.TrimSuffix(p, "/"))); err != nil {
				return coded(proto.CodeInvalid, "could not delete "+p)
			}
		}
	}
	return nil
}
