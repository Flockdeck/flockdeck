package vcs

// The shelf: changes put aside as named patches, which the host keeps for each
// repository of a project, outside it, and applies back with a three-way merge.
// Unlike a stash, a shelf can hold single hunks, and nothing of it is in git.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/internal/id"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/diskfile"
	"github.com/jmwri/flockdeck/internal/gitx"
)

const (
	// maxShelfName is the longest shelf name.
	maxShelfName = 200
	// maxShelfPatch is the largest patch a shelf holds.
	maxShelfPatch = maxDiffRead
)

// Shelved is a shelf with its patch, as a ShelfStore keeps it.
type Shelved struct {
	proto.Shelf
	Patch string `json:"patch"`
	// Roots is the first commits of the repository it was made in, which
	// know it again once the repository is renamed.
	Roots []string `json:"roots,omitempty"`
}

// ShelfStore keeps the shelves of each repository of each project. A
// repository is named as CheckoutParams name it, by its project and its path
// in the project folder, so the shelves of its worktrees are one list.
type ShelfStore interface {
	List(project, repo string) ([]proto.Shelf, error)
	Get(project, repo, id string) (Shelved, error)
	Put(project, repo string, s Shelved) error
	Drop(project, repo, id string) error
	// Repos is the repositories of a project that have shelves.
	Repos(project string) ([]string, error)
	// Move gives the shelves of repository from to repository to.
	Move(project, from, to string) error
}

// Shelve puts the changes to paths, and the hunks named, on a new shelf of
// repository repo of project in store, then reverts them in the checkout at
// dir. A whole file is shelved as it differs from the last commit, untracked
// or not; a hunk as the unstaged diff shows it, as the hunk actions take it.
func Shelve(ctx context.Context, dir string, store ShelfStore, project, repo string, p proto.ShelveParams) (proto.Shelf, error) {
	var none proto.Shelf
	name := strings.TrimSpace(p.Name)
	switch {
	case name == "" || len(name) > maxShelfName || strings.ContainsFunc(name, func(r rune) bool { return r < ' ' }):
		return none, coded(proto.CodeInvalid, "a shelf's name is 1 to "+strconv.Itoa(maxShelfName)+" characters on one line")
	case len(p.Paths)+len(p.Hunks) == 0:
		return none, coded(proto.CodeInvalid, "no changes were chosen")
	case len(p.Paths)+len(p.Hunks) > maxPatchFiles:
		return none, coded(proto.CodeTooLarge, "a shelf holds at most "+strconv.Itoa(maxPatchFiles)+" files and hunks")
	}
	if _, err := startsOperation(ctx, dir); err != nil {
		return none, err
	}
	st, err := Status(ctx, "", dir)
	if err != nil {
		return none, err
	}
	// Each file as it is before its patch is read: one written after is
	// left as it is, not reverted.
	before := fileHashes(dir, p.Paths)
	whole, err := wholeFiles(ctx, dir, st, p.Paths)
	if err != nil {
		return none, err
	}
	hunks, err := shelfHunks(ctx, dir, st, p.Paths, p.Hunks)
	if err != nil {
		return none, err
	}
	patch := whole.patch + hunks.patch
	if strings.TrimSpace(patch) == "" {
		return none, coded(proto.CodeConflict, "there are no changes to shelve")
	}
	if len(patch) > maxShelfPatch {
		return none, coded(proto.CodeTooLarge, "the changes are too large to shelve")
	}
	direct, err := applyArgs(ctx, dir, "--reverse")
	if err != nil {
		return none, err
	}
	// The hunks must come out cleanly before anything is put aside.
	if hunks.patch != "" {
		if err := gitx.WriteIndex(dir, hunks.patch, append(direct, "--check", "-")...); err != nil {
			return none, coded(proto.CodeConflict, "the hunks changed since they were shown. Look at the diff again.")
		}
	}
	files := slices.Concat(whole.files, hunks.files)
	slices.Sort(files)
	// A shelf kept without its roots is never found again once the
	// repository's folder is renamed, so git not giving them stops the shelve.
	roots, err := rootCommits(ctx, dir)
	if err != nil {
		return none, err
	}
	s := Shelved{Shelf: proto.Shelf{ID: id.New(8), Name: name, Date: time.Now().UTC().Format(time.RFC3339), Files: files}, Patch: patch, Roots: roots}
	if err := store.Put(project, repo, s); err != nil {
		return none, err
	}
	// The shelf is kept whatever happens next, so nothing is lost. A file
	// written since its patch was read holds what the shelf does not, so it
	// stays as it is.
	now := fileHashes(dir, whole.files)
	var same, moved []string
	for _, f := range whole.files {
		if b, ok := before[f]; ok && b == now[f] {
			same = append(same, f)
		} else {
			moved = append(moved, f)
		}
	}
	if len(same) > 0 {
		if err := Revert(ctx, dir, same); err != nil {
			return s.Shelf, err
		}
	}
	if hunks.patch != "" {
		if err := gitx.WriteIndex(dir, hunks.patch, append(direct, "-")...); err != nil {
			return s.Shelf, coded(proto.CodeConflict, "the shelf is saved, but its hunks could not be taken out: "+gitx.ErrorOutput(err))
		}
	}
	res := s.Shelf
	res.Left = moved
	return res, nil
}

// fileHashes is a hash of each of files of the checkout at dir as it is now,
// or "" for one that is not there. One that cannot be read is left out, and
// so is never the same as before. A file is read through a root at dir, so
// that a folder swapped for a link does not lead outside.
func fileHashes(dir string, files []string) map[string]string {
	out := make(map[string]string, len(files))
	root, err := os.OpenRoot(dir)
	if err != nil {
		return out
	}
	defer root.Close()
	for _, f := range files {
		if h, err := fileHash(root, filepath.FromSlash(f)); errors.Is(err, fs.ErrNotExist) {
			out[f] = ""
		} else if err == nil {
			out[f] = h
		}
	}
	return out
}

// fileHash is a hash of the file name under root. A file's content is read a
// piece at a time, so that one of any size takes no more memory; a link is
// its target, and anything else (a pipe, say, which a read would wait on
// for ever) its kind alone.
func fileHash(root *os.Root, name string) (string, error) {
	fi, err := root.Lstat(name)
	if err != nil {
		return "", err
	}
	sum := sha256.New()
	switch mode := fi.Mode(); {
	case mode.IsRegular():
		file, err := root.Open(name)
		if err != nil {
			return "", err
		}
		defer file.Close()
		if _, err := io.Copy(sum, file); err != nil {
			return "", err
		}
	case mode&fs.ModeSymlink != 0:
		target, err := root.Readlink(name)
		if err != nil {
			return "", err
		}
		sum.Write([]byte("link " + target))
	default:
		sum.Write([]byte("kind " + mode.Type().String()))
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// shelfPart is a part of a shelf's patch, and the files it changes.
type shelfPart struct {
	patch string
	files []string
}

// wholeFiles is the patch of paths since the last commit: a tracked file's
// as git gives it, with binary changes, and an untracked file's as a new
// file.
func wholeFiles(ctx context.Context, dir string, st proto.StatusResult, paths []string) (shelfPart, error) {
	var part shelfPart
	if len(paths) == 0 {
		return part, nil
	}
	for _, p := range paths {
		if err := plainTarget(dir, p); err != nil {
			return part, err
		}
	}
	changes, err := pick(st.Changes, paths)
	if err != nil {
		return part, err
	}
	var specs []string
	var added strings.Builder
	for _, c := range changes {
		if c.Conflict {
			return part, coded(proto.CodeConflict, c.Path+" has an unresolved merge conflict; resolve it first")
		}
		part.files = append(part.files, c.Path)
		if c.Index == "?" {
			text, err := newFilePatch(dir, c.Path)
			if err != nil {
				return part, err
			}
			added.WriteString(text)
			continue
		}
		specs = append(specs, withSource(c)...)
	}
	if len(specs) > 0 {
		args := patchArgs(diffWorktree, lastCommit(ctx, dir, st), "--binary", "--full-index", "--")
		text, err := gitx.ReadOnlyCapped(ctx, dir, maxShelfPatch, append(args, specs...)...)
		if errors.Is(err, gitx.ErrTooLarge) {
			return part, coded(proto.CodeTooLarge, "the changes are too large to shelve")
		}
		if err != nil {
			return part, gitFailed(err)
		}
		part.patch = text
	}
	part.patch += added.String()
	return part, nil
}

// newFilePatch is the patch that makes the untracked text file at rel as it
// is now. It is read through a root at dir, so that a folder swapped for a
// link since rel was checked does not lead outside.
func newFilePatch(dir, rel string) (string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", gitFailed(err)
	}
	defer root.Close()
	file := filepath.FromSlash(rel)
	fi, err := root.Lstat(file)
	if err != nil || !diskfile.Regular(fi, filepath.Join(root.Name(), file)) {
		return "", coded(proto.CodeInvalid, rel+" is not a plain file, so it is not shelved")
	}
	if fi.Size() > maxShelfPatch {
		return "", coded(proto.CodeTooLarge, rel+" is too large to shelve")
	}
	data, err := root.ReadFile(file)
	if err != nil {
		return "", gitFailed(err)
	}
	if slices.Contains(data, 0) {
		return "", coded(proto.CodeInvalid, rel+" is new and not text: add it to git first, or shelve the other files")
	}
	name := patchPath(rel)
	var b strings.Builder
	b.WriteString("diff --git a/" + name + " b/" + name + "\nnew file mode 100644\n")
	if len(data) == 0 {
		return b.String(), nil
	}
	text := string(data)
	lines := strings.SplitAfter(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	b.WriteString("--- /dev/null\n+++ b/" + name + "\n@@ -0,0 +1," + strconv.Itoa(len(lines)) + " @@\n")
	for _, l := range lines {
		b.WriteString("+" + l)
	}
	if !strings.HasSuffix(text, "\n") {
		b.WriteString("\n\\ No newline at end of file\n")
	}
	return b.String(), nil
}

// patchPath is a path as a patch's headings write it: as it is, or quoted
// as git quotes one with a quote, a backslash, a control character or a byte
// past ASCII in it.
func patchPath(rel string) string {
	if !strings.ContainsFunc(rel, func(r rune) bool { return r < ' ' || r == '"' || r == '\\' || r >= 0x7f }) {
		return rel
	}
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(rel); i++ {
		switch c := rel[i]; {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c < ' ' || c >= 0x7f:
			b.WriteString("\\" + strconv.FormatInt(int64(c)+0o1000, 8)[1:])
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// shelfHunks is the patch of the hunks named of files not shelved whole: per
// file, its heading once and each hunk, from the unstaged diff the hunks
// were shown in.
func shelfHunks(ctx context.Context, dir string, st proto.StatusResult, whole []string, hunks []proto.ShelfHunk) (shelfPart, error) {
	var part shelfPart
	byPath := map[string][]proto.ShelfHunk{}
	for _, h := range hunks {
		if slices.Contains(whole, h.Path) {
			continue
		}
		if _, ok := byPath[h.Path]; !ok {
			part.files = append(part.files, h.Path)
		}
		byPath[h.Path] = append(byPath[h.Path], h)
	}
	var b strings.Builder
	for _, path := range part.files {
		if err := plainTarget(dir, path); err != nil {
			return part, err
		}
		c, ok := find(st.Changes, path)
		switch {
		case !ok:
			return part, coded(proto.CodeConflict, path+" has no changes any more")
		case c.Conflict:
			return part, coded(proto.CodeConflict, path+" has an unresolved merge conflict; resolve it first")
		case c.Index == "?":
			return part, coded(proto.CodeInvalid, path+" is not in git yet: shelve the whole file")
		}
		text, err := diffText(ctx, dir, path, Unstaged)
		if errors.Is(err, gitx.ErrTooLarge) {
			return part, coded(proto.CodeTooLarge, "the diff of "+path+" is too large to take apart")
		}
		if err != nil {
			return part, err
		}
		list := byPath[path]
		slices.SortFunc(list, func(a, b proto.ShelfHunk) int { return a.Hunk - b.Hunk })
		for i, h := range list {
			if h.Version != diffVersion(text) {
				return part, coded(proto.CodeConflict, path+" changed since its diff was shown. Look at the diff again.")
			}
			if i > 0 && list[i-1].Hunk == h.Hunk {
				continue
			}
			one, ok := hunkPatch(text, h.Hunk)
			if !ok {
				return part, coded(proto.CodeInvalid, "the diff of "+path+" has no such hunk")
			}
			// The file's heading comes once, before its first hunk.
			if i > 0 {
				one = one[strings.Index(one, "\n@@")+1:]
			}
			b.WriteString(one)
		}
	}
	part.patch = b.String()
	return part, nil
}

// applyArgs is git apply for the checkout at dir with extra, reading a
// patch whose paths are named from the checkout.
func applyArgs(ctx context.Context, dir string, extra ...string) ([]string, error) {
	prefix, err := repo(ctx, dir)
	if err != nil {
		return nil, err
	}
	args := append([]string{"apply", "--whitespace=nowarn"}, extra...)
	// git reads a patch's paths from the top of the repository.
	if prefix != "" {
		args = append(args, "--directory="+strings.TrimSuffix(prefix, "/"))
	}
	return args, nil
}

// Unshelve applies shelf id back to the checkout at dir. A patch that
// applies as it is goes in. Otherwise git merges it three ways with the files
// as they are, edits not staged included, and marks conflicts in them. The
// shelf is dropped once it is in whole, and kept when a file has conflicts,
// or git could not merge one at all, which leaves the whole patch out.
func Unshelve(ctx context.Context, dir string, store ShelfStore, project, repo, shelf string) (proto.UnshelveResult, error) {
	res := proto.UnshelveResult{Files: []string{}}
	if _, err := startsOperation(ctx, dir); err != nil {
		return res, err
	}
	s, err := store.Get(project, repo, shelf)
	if err != nil {
		return res, err
	}
	res.Files = s.Files
	if err := shelfTargets(ctx, dir, s.Patch); err != nil {
		return res, err
	}
	args, err := applyArgs(ctx, dir)
	if err != nil {
		return res, err
	}
	if gitx.WriteIndex(dir, s.Patch, append(args, "--check", "-")...) == nil {
		if err := gitx.WriteIndex(dir, s.Patch, append(args, "-")...); err != nil {
			return res, coded(proto.CodeConflict, "the shelf does not apply: "+gitx.ErrorOutput(err))
		}
		return res, store.Drop(project, repo, shelf)
	}
	before, err := unmerged(ctx, dir)
	if err != nil {
		return res, err
	}
	for _, f := range s.Files {
		if before[f] {
			return res, coded(proto.CodeConflict, f+" has an unresolved merge conflict; resolve it first")
		}
	}
	conflicts, refused, err := gitx.ApplyThreeWay(dir, s.Patch, s.Files, args...)
	if err != nil {
		return res, gitFailed(err)
	}
	res.Failed = conflicts
	if refused == nil {
		return res, store.Drop(project, repo, shelf)
	}
	if len(res.Failed) == 0 {
		// Nothing was applied: git names the files it could not take.
		res.Failed = failedIn(gitx.ErrorOutput(refused), s.Files)
	}
	return res, nil
}

// shelfTargets checks each file a shelf's patch changes, as git reads its
// paths from the checkout at dir, with plainTarget: the checkout may have
// changed since the shelf was made.
func shelfTargets(ctx context.Context, dir, patch string) error {
	out, err := gitx.ReadOnlyInput(ctx, dir, patch, maxStatus, "apply", "--numstat", "-z")
	if err != nil {
		return coded(proto.CodeInvalid, "the shelf is not a patch git can read: "+gitx.ErrorOutput(err))
	}
	for _, p := range numstatPaths(out) {
		if err := plainTarget(dir, p); err != nil {
			return err
		}
	}
	return nil
}

// unmerged is the files of the checkout git holds as conflicted, named from
// the checkout.
func unmerged(ctx context.Context, dir string) (map[string]bool, error) {
	out, err := gitx.ReadOnly(ctx, dir, "ls-files", "--unmerged", "-z")
	if err != nil {
		return nil, gitFailed(err)
	}
	set := map[string]bool{}
	for rec := range strings.SplitSeq(out, "\x00") {
		if _, p, ok := strings.Cut(rec, "\t"); ok {
			set[p] = true
		}
	}
	return set, nil
}

// failedIn is the files of a shelf that git apply's output names, or all of
// them when it names none.
func failedIn(output string, files []string) []string {
	var out []string
	for _, f := range files {
		if strings.Contains(output, f) {
			out = append(out, f)
		}
	}
	if len(out) == 0 {
		return slices.Clone(files)
	}
	return out
}

// Shelves lists the shelves of a repository, newest first.
func Shelves(store ShelfStore, project, repo string) (proto.ShelfList, error) {
	list, err := store.List(project, repo)
	if list == nil {
		list = []proto.Shelf{}
	}
	return proto.ShelfList{Shelves: list}, err
}

// ShelfDiff is a shelf's patch, as a diff is shown.
func ShelfDiff(store ShelfStore, project, repo, shelf string) (proto.DiffResult, error) {
	s, err := store.Get(project, repo, shelf)
	if err != nil {
		return proto.DiffResult{}, err
	}
	return diffResult(s.Patch), nil
}

// shelfRepo names the repository the checkout at dir belongs to, as a
// ShelfStore takes it: its main working tree's path in the project folder,
// so that a repository's worktrees share its shelves and each repository of
// a folder of them has its own.
func shelfRepo(resolve resolver, p proto.CheckoutParams, dir string) (string, error) {
	root, err := resolve(proto.CheckoutParams{ProjectID: p.ProjectID})
	if err != nil {
		return "", err
	}
	main := dir
	if common, err := gitx.CommonDir(dir); err == nil && filepath.Base(common) == ".git" {
		main = filepath.Dir(common)
	}
	// Spelled alike: git resolves the links in the paths it gives.
	for _, p := range []*string{&root, &main} {
		if real, err := filepath.EvalSymlinks(*p); err == nil {
			*p = real
		}
	}
	rel, err := filepath.Rel(root, main)
	if err != nil {
		return "", coded(proto.CodeInvalid, "the checkout's repository cannot be named")
	}
	if rel = filepath.ToSlash(rel); rel == "." {
		rel = ""
	}
	return rel, nil
}

// rootCommits is the commits with no parent that HEAD of the checkout at dir
// comes from, sorted: what a repository is known by when its folder is
// renamed. A branch with no commits has none. git that gave no answer (see
// gitx.Unanswered) is an error.
func rootCommits(ctx context.Context, dir string) ([]string, error) {
	out, err := gitx.ReadOnly(ctx, dir, "rev-list", "--max-parents=0", "HEAD", "--")
	if err != nil {
		return nil, unanswered(err)
	}
	roots := outputLines(out)
	slices.Sort(roots)
	return roots, nil
}

// adoptMoved gives repository repo of project, whose checkout is at dir, the
// shelves kept for a repository that is gone, when they were made in a
// repository with the same first commits: repo is that one, renamed or moved
// in the project folder. gone says whether a repository's path no longer
// holds one.
func adoptMoved(ctx context.Context, store ShelfStore, project, repo, dir string, gone func(repo string) bool) error {
	kept, err := store.Repos(project)
	if err != nil {
		return err
	}
	var orphans []string
	for _, k := range kept {
		if k != repo && gone(k) {
			orphans = append(orphans, k)
		}
	}
	if len(orphans) == 0 {
		return nil
	}
	// Not read is as good as none here: the shelves are looked for again at
	// the next open.
	roots, _ := rootCommits(ctx, dir)
	if len(roots) == 0 {
		return nil
	}
	for _, k := range orphans {
		list, err := store.List(project, k)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(list, func(sh proto.Shelf) bool {
			got, err := store.Get(project, k, sh.ID)
			return err == nil && slices.ContainsFunc(got.Roots, func(r string) bool { return slices.Contains(roots, r) })
		}) {
			if err := store.Move(project, k, repo); err != nil {
				return err
			}
		}
	}
	return nil
}

// RegisterShelf serves the shelf methods, with store keeping the shelves.
// Shelving and unshelving keep first the files they change.
func RegisterShelf(srv *api.Server, resolve resolver, h GitRuns, store ShelfStore) {
	// on runs f with the repository of the checkout p names.
	on := func(p proto.CheckoutParams, dir string, f func(repo string) error) error {
		repo, err := shelfRepo(resolve, p, dir)
		if err != nil {
			return err
		}
		root, err := resolve(proto.CheckoutParams{ProjectID: p.ProjectID})
		if err != nil {
			return err
		}
		// A repository renamed in the project folder keeps its shelves.
		gone := func(k string) bool { _, err := files.RepoDir(root, k); return err != nil }
		if err := adoptMoved(context.Background(), store, p.ProjectID, repo, dir, gone); err != nil {
			return err
		}
		return f(repo)
	}
	handle(srv, resolve, h, "vcs.shelves", nil, target[proto.CheckoutParams],
		func(_ context.Context, dir string, p proto.CheckoutParams) (res proto.ShelfList, err error) {
			err = on(p, dir, func(repo string) (e error) { res, e = Shelves(store, p.ProjectID, repo); return })
			return
		})
	handle(srv, resolve, h, "vcs.shelve",
		func(_ context.Context, _ string, p proto.ShelveParams) []string {
			paths := slices.Clone(p.Paths)
			for _, x := range p.Hunks {
				paths = append(paths, x.Path)
			}
			return paths
		},
		target[proto.ShelveParams],
		func(ctx context.Context, dir string, p proto.ShelveParams) (res proto.Shelf, err error) {
			err = on(p.CheckoutParams, dir, func(repo string) (e error) { res, e = Shelve(ctx, dir, store, p.ProjectID, repo, p); return })
			return
		})
	handle(srv, resolve, h, "vcs.unshelve",
		func(_ context.Context, dir string, p proto.ShelfIDParams) []string {
			var files []string
			_ = on(p.CheckoutParams, dir, func(repo string) error {
				s, err := store.Get(p.ProjectID, repo, p.ID)
				files = s.Files
				return err
			})
			return files
		},
		target[proto.ShelfIDParams],
		func(ctx context.Context, dir string, p proto.ShelfIDParams) (res proto.UnshelveResult, err error) {
			err = on(p.CheckoutParams, dir, func(repo string) (e error) { res, e = Unshelve(ctx, dir, store, p.ProjectID, repo, p.ID); return })
			return
		})
	handle(srv, resolve, h, "vcs.shelfDiff", nil, target[proto.ShelfIDParams],
		func(_ context.Context, dir string, p proto.ShelfIDParams) (res proto.DiffResult, err error) {
			err = on(p.CheckoutParams, dir, func(repo string) (e error) { res, e = ShelfDiff(store, p.ProjectID, repo, p.ID); return })
			return
		})
	handle(srv, resolve, h, "vcs.shelfDrop", noFiles[proto.ShelfIDParams], target[proto.ShelfIDParams],
		func(_ context.Context, dir string, p proto.ShelfIDParams) (proto.Empty, error) {
			return proto.Empty{}, on(p.CheckoutParams, dir, func(repo string) error { return store.Drop(p.ProjectID, repo, p.ID) })
		})
}
