package vcs

// Merge conflicts. The three-way view works on the markers git left in the
// file, which the client saves with files.write. What the host adds is the list
// and marking a path resolved.

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/diskfile"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// gitlink is the mode of a submodule in the index.
const gitlink = "160000"

// fullID is a whole object id, SHA-1 or SHA-256, as update-index takes one.
var fullID = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// stages is the index stages of each unmerged path under spec: 2 is ours and 3
// theirs. A stage of a submodule is given as gitlink+":"+stage.
func stages(ctx context.Context, dir string, spec ...string) (map[string][]string, error) {
	if _, err := repo(ctx, dir); err != nil {
		return nil, err
	}
	out, err := gitx.ReadOnly(ctx, dir, append([]string{"ls-files", "-u", "-z", "--"}, spec...)...)
	if err != nil {
		return nil, gitFailed(err)
	}
	found := map[string][]string{}
	for _, entry := range strings.Split(out, "\x00") {
		meta, path, ok := strings.Cut(entry, "\t")
		f := strings.Fields(meta)
		if ok && len(f) == 3 {
			stage := f[2]
			if f[0] == gitlink {
				stage = gitlink + ":" + stage
			}
			found[path] = append(found[path], stage)
		}
	}
	return found, nil
}

// takeSubmodule stages one side's commit of a conflicted submodule. A
// checkout of the side would leave the submodule's folder where it was, and
// git add would then stage the commit checked out there, which after a merge
// is ours; with submodule.recurse set, the checkout would also run git inside
// the submodule, under its own config. So the side's commit is written to the
// index, and nothing is checked out or run in the submodule.
func takeSubmodule(ctx context.Context, dir, path, stage string) error {
	out, err := gitx.ReadOnly(ctx, dir, "ls-files", "-u", "-z", "--", literal(path))
	if err != nil {
		return gitFailed(err)
	}
	for entry := range strings.SplitSeq(out, "\x00") {
		meta, p, ok := strings.Cut(entry, "\t")
		f := strings.Fields(meta)
		if !ok || p != path || len(f) != 3 || f[0] != gitlink || f[2] != stage || !fullID.MatchString(f[1]) {
			continue
		}
		return gitFailed(gitx.WriteIndex(dir, "", "update-index", "--cacheinfo", gitlink+","+f[1]+","+path))
	}
	return coded(proto.CodeConflict, path+" has no merge conflict any more")
}

// hasStage says whether stage is among s, a submodule's too.
func hasStage(s []string, stage string) bool {
	return slices.Contains(s, stage) || slices.Contains(s, gitlink+":"+stage)
}

// Conflicts lists the files with an unresolved merge.
func Conflicts(ctx context.Context, dir string) (proto.ConflictList, error) {
	list := proto.ConflictList{Files: []proto.ConflictFile{}}
	found, err := stages(ctx, dir)
	if err != nil {
		return list, err
	}
	hidden := files.Shielded(dir)
	for path, s := range found {
		if hidden(path) {
			continue
		}
		list.Files = append(list.Files, proto.ConflictFile{
			Path:      path,
			Ours:      hasStage(s, "2"),
			Theirs:    hasStage(s, "3"),
			Submodule: slices.ContainsFunc(s, func(x string) bool { return strings.HasPrefix(x, gitlink+":") }),
		})
	}
	slices.SortFunc(list.Files, func(a, b proto.ConflictFile) int { return strings.Compare(a.Path, b.Path) })
	return list, nil
}

// marked reports whether a file still holds a conflict marker.
func marked(dir, path string) (bool, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return false, err
	}
	defer root.Close()
	name := filepath.FromSlash(path)
	fi, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return false, coded(proto.CodeConflict, path+" no longer exists; choose Delete")
	}
	if err != nil || !diskfile.Regular(fi, filepath.Join(root.Name(), name)) {
		return false, err
	}
	f, err := root.Open(name)
	if err != nil {
		return false, err
	}
	defer f.Close()
	r := bufio.NewReader(f)
	start := true // at the start of a line
	for {
		line, err := r.ReadSlice('\n')
		if start {
			for _, m := range []string{"<<<<<<<", "|||||||", ">>>>>>>"} {
				if rest, ok := bytes.CutPrefix(line, []byte(m)); ok && (len(rest) == 0 || rest[0] == ' ' || rest[0] == '\r' || rest[0] == '\n') {
					return true, nil
				}
			}
		}
		start = !errors.Is(err, bufio.ErrBufferFull)
		switch {
		case err == io.EOF:
			return false, nil
		case err != nil && !errors.Is(err, bufio.ErrBufferFull):
			return false, err
		}
	}
}

// Resolve marks an unmerged path resolved and stages it. take is empty to stage
// the file as it is, which must hold no markers; "ours" or "theirs" to take one
// side whole, as for a file that is not text; or "delete".
func Resolve(ctx context.Context, dir, path, take string) error {
	if err := checkPath(path); err != nil {
		return err
	}
	if files.Shielded(dir)(path) {
		return coded(proto.CodeForbidden, "Flockdeck's own state folder cannot be opened here")
	}
	found, err := stages(ctx, dir, literal(path))
	if err != nil {
		return err
	}
	sides, ok := found[path]
	if !ok {
		return coded(proto.CodeConflict, path+" has no merge conflict any more")
	}
	args := []string{"add", "--"}
	switch take {
	case "":
		left, err := marked(dir, path)
		if err != nil {
			return err
		}
		if left {
			return coded(proto.CodeConflict, path+" still has conflict markers")
		}
	case "ours", "theirs":
		stage := map[string]string{"ours": "2", "theirs": "3"}[take]
		if !hasStage(sides, stage) {
			return coded(proto.CodeConflict, "that side deleted "+path)
		}
		if slices.Contains(sides, gitlink+":"+stage) {
			return takeSubmodule(ctx, dir, path, stage)
		}
		if _, err := writesFiles(ctx, dir); err != nil {
			return err
		}
		if err := plainTarget(dir, path); err != nil {
			return err
		}
		if err := gitx.WriteIndex(dir, "", "checkout", "--"+take, "--", literal(path)); err != nil {
			return gitFailed(err)
		}
	case "delete":
		args = []string{"rm", "--force", "--quiet", "--"}
	default:
		return coded(proto.CodeInvalid, "unknown conflict resolution")
	}
	return gitFailed(gitx.WriteIndex(dir, "", append(args, literal(path))...))
}
