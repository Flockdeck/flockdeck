package vcs

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// FileAt is a file as a branch or commit has it, to compare with the working
// copy. A file the commit has under another name, renamed since in the index,
// is followed. A file the commit does not have is Missing, with no data. git
// gives the bytes as they are stored: no textconv driver or filter runs.
func FileAt(ctx context.Context, dir, path, ref string) (proto.FileAtResult, []byte, error) {
	return fileAt(ctx, dir, path, ref, false)
}

// FileAtTop is FileAt of a path from the top of the repository, which may be
// outside the checkout at dir, as a review names such a file. The shield is
// asked from the top, and no rename is followed.
func FileAtTop(ctx context.Context, dir, path, ref string) (proto.FileAtResult, []byte, error) {
	return fileAt(ctx, dir, path, ref, true)
}

func fileAt(ctx context.Context, dir, path, ref string, top bool) (proto.FileAtResult, []byte, error) {
	res := proto.FileAtResult{Path: path}
	if err := checkRev(ref); err != nil {
		return res, nil, err
	}
	prefix, err := repo(ctx, dir)
	if err != nil {
		return res, nil, err
	}
	root := dir
	if top {
		root = topOf(dir, prefix)
	}
	if err := visible(root, path); err != nil {
		return res, nil, err
	}
	id, err := resolveCommit(ctx, dir, ref)
	if err != nil {
		return res, nil, err
	}
	res.Commit = id
	blob, size, err := blobAt(ctx, dir, id, path, top)
	if err == nil && blob == "" && !top {
		if from, err := renamedFrom(ctx, dir, id, path); err != nil {
			return res, nil, err
		} else if from != "" {
			res.Path = from
			blob, size, err = blobAt(ctx, dir, id, from, false)
		}
	}
	switch {
	case err != nil:
		return res, nil, err
	case blob == "":
		res.Path, res.Missing = path, true
		return res, nil, nil
	case size > proto.MaxFileSize:
		return res, nil, coded(proto.CodeTooLarge, "this file is too large to compare")
	}
	data, err := gitx.ReadOnlyCapped(ctx, dir, proto.MaxFileSize, "cat-file", "blob", blob)
	if errors.Is(err, gitx.ErrTooLarge) {
		return res, nil, coded(proto.CodeTooLarge, "this file is too large to compare")
	}
	if err != nil {
		return res, nil, gitFailed(err)
	}
	return res, []byte(data), nil
}

// blobAt is the object and size of the file at path in commit id, or "" when
// the commit has none there; path is from dir, or with top from the top of the
// repository. A folder or a submodule there is not a file.
func blobAt(ctx context.Context, dir, id, path string, top bool) (string, int64, error) {
	args := []string{"ls-tree", "-z", "-l"}
	if top {
		args = append(args, "--full-tree")
	}
	out, err := gitx.ReadOnly(ctx, dir, append(args, "--end-of-options", id, "--", literal(path))...)
	if err != nil {
		return "", 0, gitFailed(err)
	}
	for entry := range strings.SplitSeq(out, "\x00") {
		// <mode> SP <type> SP <object> SP <size> TAB <name>
		// Only the entry of exactly that name counts, whatever else ls-tree matched.
		meta, name, ok := strings.Cut(entry, "\t")
		f := strings.Fields(meta)
		if !ok || name != path || len(f) != 4 {
			continue
		}
		if f[1] != "blob" {
			return "", 0, coded(proto.CodeInvalid, "not a file at that commit: "+path)
		}
		size, err := strconv.ParseInt(f[3], 10, 64)
		if err != nil || !commitID.MatchString(f[2]) {
			return "", 0, coded(proto.CodeGit, "git listed "+path+" in a form it does not use")
		}
		return f[2], size, nil
	}
	return "", 0, nil
}

// renamedFrom is the name path had in commit id, when the index holds it as a
// rename of a file there. The index is compared, not the files on disk, so no
// filter runs.
func renamedFrom(ctx context.Context, dir, id, path string) (string, error) {
	// reads no working tree: --cached.
	out, err := gitx.ReadOnlyCapped(ctx, dir, maxLogRead, "--no-optional-locks", "diff", "--cached", "--no-color", "--no-ext-diff",
		"--no-textconv", "--find-renames", "--relative", "--name-status", "-z", "--diff-filter=R", id, "--")
	if err != nil && !errors.Is(err, gitx.ErrTooLarge) {
		return "", gitFailed(err)
	}
	for _, f := range parseNameStatus(out) {
		if f.Path == path && f.From != "" && !files.Shielded(dir)(f.From) {
			return f.From, nil
		}
	}
	return "", nil
}
