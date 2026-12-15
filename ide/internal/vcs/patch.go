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
	"github.com/jmwri/flockdeck/internal/diskfile"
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
	args := patchArgs(diffWorktree, lastCommit(ctx, dir, st), "--")
	for _, p := range paths {
		if err := visible(dir, p); err != nil {
			return none, err
		}
		c, ok := find(st.Changes, p)
		if !ok {
			c = proto.Change{Path: p}
		}
		args = append(args, withSource(c)...)
	}
	return readDiff(ctx, dir, args)
}

// summaryMode is a line of `git apply --summary` that names a file's mode:
// " create mode 120000 l", " delete mode ...", " mode change 100644 => 120000 a".
// git spells the modes itself, however the patch wrote them.
var summaryMode = regexp.MustCompile(`^\s*(?:(?:create|delete) mode (\d+)|mode change (\d+) => (\d+)) `)

// linkOrModuleIn says whether a summary names a link or a submodule mode.
// Only the modes are looked at, not the file's name.
func linkOrModuleIn(summary string) bool {
	for line := range strings.SplitSeq(summary, "\n") {
		m := summaryMode.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		for _, mode := range m[1:] {
			if mode == "120000" || mode == "160000" {
				return true
			}
		}
	}
	return false
}

// An index line keeps the mode of a link or submodule that is not changed.
var indexLinkOrModule = regexp.MustCompile(`(?m)^index [0-9a-f]+\.\.[0-9a-f]+\s+0*(?:120000|160000)\s*$`)

// noLinkOrModule refuses a patch that makes, changes or removes a link or a
// submodule, by its index line or by the modes git's own summary of it names.
func noLinkOrModule(ctx context.Context, dir, patch string) error {
	linkOrModule := coded(proto.CodeInvalid, "the patch makes or changes a link or a submodule, which is not applied")
	if indexLinkOrModule.MatchString(patch) {
		return linkOrModule
	}
	summary, err := gitx.ReadOnlyInput(ctx, dir, patch, maxStatus, "apply", "--summary")
	if err != nil {
		return coded(proto.CodeInvalid, "not a patch git can read: "+gitx.ErrorOutput(err))
	}
	if linkOrModuleIn(summary) {
		return linkOrModule
	}
	return nil
}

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
	if err := noLinkOrModule(ctx, dir, patch); err != nil {
		return nil, err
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
		if err := plainTarget(dir, rel); err != nil {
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

// plainTarget checks rel as every path git is to change in the checkout at
// dir is checked: inside the checkout and outside git's folder and the
// hidden ones, and not reached through a link on disk. git for Windows
// follows a junction as if it were a folder, in status, diff and apply.
func plainTarget(dir, rel string) error {
	if err := visible(dir, rel); err != nil {
		return err
	}
	return noLinkOnTheWay(dir, rel)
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
		if !diskfile.Regular(fi, at) && !fi.IsDir() {
			return coded(proto.CodeInvalid, rel+" is reached through a link, or is not a plain file, so git does not change it")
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
	if _, err := startsOperation(ctx, dir); err != nil {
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
