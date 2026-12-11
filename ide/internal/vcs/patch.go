package vcs

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// maxPatchFiles is the most files one patch may change.
const maxPatchFiles = 1000

// Patch is the diff of paths since the last commit, as git apply takes it.
// Untracked files are not in it.
func Patch(ctx context.Context, dir string, paths []string) (proto.DiffResult, error) {
	var none proto.DiffResult
	if len(paths) == 0 || len(paths) > maxPatchFiles {
		return none, coded(proto.CodeInvalid, "a patch is of 1 to "+strconv.Itoa(maxPatchFiles)+" files")
	}
	st, err := Status(ctx, "", dir)
	if err != nil {
		return none, err
	}
	args := append([]string(nil), diffArgs...)
	if st.Head == "" {
		args = append(args, emptyTree)
	} else {
		args = append(args, "HEAD")
	}
	args = append(args, "--")
	for _, p := range paths {
		if err := visible(dir, p); err != nil {
			return none, err
		}
		args = append(args, literal(p))
		// A rename is shown as one only with both names.
		if c, ok := find(st.Changes, p); ok && c.From != "" {
			args = append(args, literal(c.From))
		}
	}
	return readDiff(ctx, dir, args)
}

// A mode line of a git patch that makes or changes a link or a submodule.
var (
	linkOrModule = regexp.MustCompile(`(?m)^(?:(?:new file |deleted file |old |new )mode|index [0-9a-f]+\.\.[0-9a-f]+) (?:120000|160000)\s*$`)
	moduleCommit = regexp.MustCompile(`(?m)^[-+ ]?Subproject commit `)
)

// patchFiles is the files under the checkout that patch would change, old
// and new names both, checked as every file a patch may touch is: inside the
// checkout and outside git's folder and the hidden ones, not a link or
// submodule in the patch, and not reached through a link on disk.
func patchFiles(ctx context.Context, dir, patch string) ([]string, error) {
	if len(patch) > proto.MaxPatch {
		return nil, coded(proto.CodeTooLarge, "a patch is at most "+strconv.Itoa(proto.MaxPatch>>10)+" KB")
	}
	if strings.TrimSpace(patch) == "" {
		return nil, coded(proto.CodeInvalid, "the patch is empty")
	}
	if linkOrModule.MatchString(patch) || moduleCommit.MatchString(patch) {
		return nil, coded(proto.CodeInvalid, "the patch makes or changes a link or a submodule, which is not applied")
	}
	prefix, err := repo(ctx, dir)
	if err != nil {
		return nil, err
	}
	// git reads the patch from stdin; --numstat only lists, writing nothing.
	out, err := gitx.ReadOnlyInput(ctx, dir, patch, maxStatus, "apply", "--numstat", "-z")
	if err != nil {
		return nil, coded(proto.CodeInvalid, "not a patch git can read: "+gitx.ErrorOutput(err))
	}
	var paths []string
	for _, p := range numstatPaths(out) {
		// git names them from the top of the repository.
		rel, ok := strings.CutPrefix(p, prefix)
		if !ok {
			return nil, coded(proto.CodeInvalid, "the patch changes "+p+", outside the checkout")
		}
		if err := visible(dir, rel); err != nil {
			return nil, err
		}
		if err := noLinkOnTheWay(dir, rel); err != nil {
			return nil, err
		}
		paths = append(paths, rel)
	}
	if len(paths) == 0 {
		return nil, coded(proto.CodeInvalid, "the patch changes no files")
	}
	if len(paths) > maxPatchFiles {
		return nil, coded(proto.CodeTooLarge, "a patch changes at most "+strconv.Itoa(maxPatchFiles)+" files")
	}
	return paths, nil
}

// numstatPaths reads `git apply --numstat -z`: added, deleted and a path, or
// for a rename an empty path then the old and new names, each ended by NUL.
func numstatPaths(out string) []string {
	var paths []string
	f := strings.Split(out, "\x00")
	for i := 0; i < len(f); i++ {
		parts := strings.SplitN(f[i], "\t", 3)
		if len(parts) != 3 {
			continue
		}
		if parts[2] != "" {
			paths = append(paths, parts[2])
			continue
		}
		if i+2 < len(f) {
			paths = append(paths, f[i+1], f[i+2])
			i += 2
		}
	}
	return paths
}

// noLinkOnTheWay refuses rel when it, or a folder on the way to it, is a link
// or anything else that is not a plain file or folder.
func noLinkOnTheWay(dir, rel string) error {
	at := dir
	for part := range strings.SplitSeq(rel, "/") {
		at = filepath.Join(at, part)
		fi, err := os.Lstat(at)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return gitFailed(err)
		}
		if !fi.Mode().IsRegular() && !fi.IsDir() {
			return coded(proto.CodeInvalid, "the patch changes "+rel+", which is reached through a link or is not a plain file")
		}
	}
	return nil
}

// ApplyPatch applies patch to the working tree, all of it or none, and says
// which files it changes. With check nothing is written. No path outside the
// checkout is taken, and the patch's paths are never moved under another
// folder.
func ApplyPatch(ctx context.Context, dir, patch string, check bool) (proto.ApplyPatchResult, error) {
	res := proto.ApplyPatchResult{Files: []string{}}
	if err := startsOperation(ctx, dir); err != nil {
		return res, err
	}
	paths, err := patchFiles(ctx, dir, patch)
	if err != nil {
		return res, err
	}
	args := []string{"apply", "--whitespace=nowarn"}
	if check {
		args = append(args, "--check")
	}
	if err := gitx.WriteIndex(dir, patch, args...); err != nil {
		return res, coded(proto.CodeConflict, "the patch does not apply: "+gitx.ErrorOutput(err))
	}
	res.Files = paths
	return res, nil
}
