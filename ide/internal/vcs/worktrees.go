package vcs

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/expiry"
	"github.com/jmwri/flockdeck/internal/gitx"
	"github.com/jmwri/flockdeck/internal/radar"
)

// maxCompared bounds the working trees compared for overlap: pairs grow with
// the square of them.
const maxCompared = 8

// snapshotsAtOnce is how many trees the forecast copies at the same time.
const snapshotsAtOnce = 4

// worktreeLists shares the reads of a repository's trees and their forecast:
// each window reads them again within seconds of a file changing, and one
// read runs git a few times for each tree and once for each pair that
// overlaps.
var worktreeLists share[proto.WorktreeList]

// InUse says whether something is running in a folder.
type InUse = func(path string) bool

// Worktrees lists the working trees of the repository at root.
func Worktrees(ctx context.Context, root string, used InUse) ([]proto.Worktree, error) {
	trees, _, err := worktreesKeyed(ctx, root, used, "")
	return trees, err
}

// worktree is the tree at path as Worktrees lists it, with only its own
// state read: a removal looks at one tree, and each tree read is a git
// status. ok is false when root has no tree there.
func worktree(ctx context.Context, root, path string, used InUse) (t proto.Worktree, ok bool, err error) {
	trees, _, err := worktreesKeyed(ctx, root, used, filepath.Clean(path))
	if err != nil || len(trees) == 0 {
		return proto.Worktree{}, false, err
	}
	return trees[0], true, nil
}

// treeRead is what the list read of one tree: its gitx.Status.Key, and the
// commit it had checked out.
type treeRead struct {
	key, head string
}

// worktreesKeyed is Worktrees with what the list read of each tree, by its
// path. Given only, a clean path, it lists and reads that tree alone.
func worktreesKeyed(ctx context.Context, root string, used InUse, only string) ([]proto.Worktree, map[string]treeRead, error) {
	wanted := func(path string) bool { return only == "" || filepath.Clean(path) == only }
	// Both only read; the list is let go if root is no repository.
	var all []gitx.Worktree
	var listErr error
	listed := meanwhile(func() {
		read := wanted
		if only == "" {
			read = nil
		}
		all, listErr = gitx.ListDetailedOf(root, read)
	})
	_, err := repo(ctx, root)
	listed()
	if err != nil {
		return nil, nil, err
	}
	if listErr != nil {
		return nil, nil, gitFailed(listErr)
	}
	read := map[string]treeRead{}
	var base string
	for _, w := range all {
		if w.Main {
			base = w.Head
		}
	}
	out := []proto.Worktree{}
	for _, w := range all {
		if w.Bare || !wanted(w.Path) {
			continue
		}
		t := proto.Worktree{Path: filepath.Clean(w.Path), Branch: w.Label(), Main: w.Main, Prunable: w.Prunable,
			Dirty: w.Status.Dirty + w.Status.Untracked, Made: !w.Main && !w.Prunable && madeByFlockdeck(w.Path)}
		read[t.Path] = treeRead{key: w.Status.Key, head: w.Head}
		if !w.Main && !w.Prunable && base != "" && w.Head != "" {
			// Merged is nothing ahead. A count git cannot give keeps the tree.
			behind, ahead, ok := apart(ctx, root, base, w.Head)
			t.Behind, t.Ahead, t.Merged = behind, ahead, ok && ahead == 0
		}
		switch {
		case w.Main:
			t.Kept = "the project folder"
		case w.Prunable:
			t.Kept = "the folder is gone; prune it"
		case w.Locked:
			t.Kept = "locked"
		case w.Status.Unreadable:
			t.Kept = "its state cannot be read"
		case t.Dirty > 0:
			t.Kept = "uncommitted work"
		case !t.Merged:
			t.Kept = "not merged"
		case used != nil && used(t.Path):
			t.Kept = "a session is running in it"
		}
		out = append(out, t)
	}
	return out, read, nil
}

// apart counts the commits of base that head lacks, and of head that base
// lacks, with one git process. ok is false when git cannot say.
func apart(ctx context.Context, root, base, head string) (behind, ahead int, ok bool) {
	if !commitID.MatchString(base) || !commitID.MatchString(head) {
		return 0, 0, false
	}
	out, err := gitx.ReadOnly(ctx, root, "rev-list", "--left-right", "--count", base+"..."+head, "--")
	if err != nil {
		return 0, 0, false
	}
	f := strings.Fields(out)
	if len(f) != 2 {
		return 0, 0, false
	}
	behind, err1 := strconv.Atoi(f[0])
	ahead, err2 := strconv.Atoi(f[1])
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return behind, ahead, true
}

// Forecast compares the working trees that differ from the project folder's
// commit: which files two of them both change, and which of those git could not
// merge, and the merge order of the unmerged branches (see mergeOrder). A tree
// git refuses to read, as one with no commit, is left out. A git that gave no
// answer (see gitx.Unanswered) is an error: leaving out what it did not read
// would say "no conflicts" where nobody looked.
func Forecast(ctx context.Context, root string, trees []proto.Worktree) ([]proto.Overlap, []proto.MergeOrder, error) {
	if len(trees) < 2 {
		return []proto.Overlap{}, []proto.MergeOrder{}, nil
	}
	common, err := gitx.CommonDir(root)
	if err != nil {
		return []proto.Overlap{}, []proto.MergeOrder{}, gitFailed(err)
	}
	scratch, err := gitx.NewScratch(common)
	if err != nil {
		return []proto.Overlap{}, []proto.MergeOrder{}, gitFailed(err)
	}
	defer scratch.Close()
	snap := func(ctx context.Context, t proto.Worktree, base string) (gitx.Snap, error) {
		return snapshotTree(ctx, t.Path, scratch, base, t.Dirty > 0)
	}
	land := func(ctx context.Context, base, head string) (string, bool, error) {
		return gitx.MergedCommit(ctx, root, scratch, base, head)
	}
	return forecastIn(ctx, root, trees, nil, scratch, snap, land)
}

// lander is gitx.MergedCommit of head onto base, in the forecast's scratch
// store.
type lander = func(ctx context.Context, base, head string) (commit string, ok bool, err error)

// snapshotTree is gitx.Snapshot, which a test counts.
var snapshotTree = gitx.Snapshot

// forecastIn is Forecast in scratch, with each tree's snapshot from snap.
// base is the project folder's commit; snap is called for a few trees at
// once. read is what the list read of each tree, when the trees came from
// one in the same request. land makes the merge order's landings.
func forecastIn(ctx context.Context, root string, trees []proto.Worktree, read map[string]treeRead, scratch *gitx.Scratch, snap func(ctx context.Context, t proto.Worktree, base string) (gitx.Snap, error), land lander) ([]proto.Overlap, []proto.MergeOrder, error) {
	out := []proto.Overlap{}
	order := []proto.MergeOrder{}
	if len(trees) < 2 {
		return out, order, nil
	}
	base, err := headOf(ctx, read, root)
	if err != nil {
		return out, order, unanswered(err)
	}
	type pathSnap struct {
		path string
		gitx.Snap
	}
	var wanted []proto.Worktree
	for _, t := range trees {
		if !t.Prunable && (t.Main || !t.Merged || t.Dirty > 0) {
			wanted = append(wanted, t)
		}
	}
	// A few trees at a time, in order, until maxCompared differ: one after
	// another, five checkouts of 100,000 files took 15 s, each git reading
	// its own tree whole.
	var snaps []pathSnap
	for len(wanted) > 0 && len(snaps) < maxCompared {
		batch := wanted[:min(snapshotsAtOnce, len(wanted))]
		wanted = wanted[len(batch):]
		got := make([]gitx.Snap, len(batch))
		errs := make([]error, len(batch))
		waits := make([]func(), len(batch))
		for i, t := range batch {
			waits[i] = meanwhile(func() { got[i], errs[i] = snap(ctx, t, base) })
		}
		for _, wait := range waits {
			wait()
		}
		for i, t := range batch {
			if err := unanswered(errs[i]); err != nil {
				return out, order, err
			}
			if errs[i] == nil && !got[i].Empty && len(snaps) < maxCompared {
				snaps = append(snaps, pathSnap{t.Path, got[i]})
			}
		}
	}
	for i, a := range snaps {
		for _, b := range snaps[i+1:] {
			var both []string
			for _, p := range a.Paths {
				if slices.Contains(b.Paths, p) {
					both = append(both, p)
				}
			}
			if len(both) == 0 {
				continue
			}
			o := proto.Overlap{A: a.path, B: b.path, Files: both}
			conflicts, clean, err := radar.Predict(ctx, root, scratch, a.Commit, b.Commit)
			if err := unanswered(err); err != nil {
				return out, order, err
			}
			if err == nil && !clean {
				o.Conflicts = conflicts
			}
			out = append(out, o)
		}
	}
	out, heads, err := mainConflicts(ctx, root, scratch, trees, read, out)
	if err != nil {
		return out, order, err
	}
	order, err = mergeOrder(ctx, root, scratch, land, heads, out)
	return out, order, err
}

// headOf is the commit checked out at path: the one the list read earlier in
// the same request, or git's answer when the list read none (a tree with no
// commit yet, or trees that came from no list).
func headOf(ctx context.Context, read map[string]treeRead, path string) (string, error) {
	if h := read[path].head; commitID.MatchString(h) && strings.Trim(h, "0") != "" {
		return h, nil
	}
	out, err := gitx.ReadOnly(ctx, path, "rev-parse", "HEAD")
	return strings.TrimSpace(out), err
}

// unanswered is err as the forecast's error when git gave no answer (see
// gitx.Unanswered), and nil for any other: an answer, which a refusal is.
func unanswered(err error) error {
	if gitx.Unanswered(err) {
		return gitFailed(err)
	}
	return nil
}

// branchHead is an unmerged branch compared with the project folder's commit,
// for the merge order.
type branchHead struct {
	path, head, base string
	clean            bool
}

// mainConflicts adds, for each branch not yet merged, the files it cannot be
// merged into the project folder's commit over. The comparison above sees only
// what differs from that commit. It gives the branches it compared.
func mainConflicts(ctx context.Context, root string, scratch *gitx.Scratch, trees []proto.Worktree, read map[string]treeRead, out []proto.Overlap) ([]proto.Overlap, []branchHead, error) {
	var heads []branchHead
	at := slices.IndexFunc(trees, func(t proto.Worktree) bool { return t.Main })
	if at < 0 {
		return out, heads, nil
	}
	main := trees[at].Path
	base, err := headOf(ctx, read, main)
	if err != nil {
		return out, heads, unanswered(err)
	}
	compared := 0
	for _, t := range trees {
		if t.Main || t.Prunable || t.Merged || compared == maxCompared {
			continue
		}
		head, err := headOf(ctx, read, t.Path)
		if err != nil {
			if err := unanswered(err); err != nil {
				return out, heads, err
			}
			continue
		}
		compared++
		files, clean, err := radar.Predict(ctx, root, scratch, base, head)
		if err != nil {
			if err := unanswered(err); err != nil {
				return out, heads, err
			}
			continue
		}
		heads = append(heads, branchHead{path: t.Path, head: head, base: base, clean: clean})
		if clean || len(files) == 0 {
			continue
		}
		i := slices.IndexFunc(out, func(o proto.Overlap) bool {
			return o.A == t.Path && o.B == main || o.A == main && o.B == t.Path
		})
		if i < 0 {
			out = append(out, proto.Overlap{A: t.Path, B: main, Files: files, Conflicts: files})
			continue
		}
		for _, f := range files {
			if !slices.Contains(out[i].Conflicts, f) {
				out[i].Conflicts = append(out[i].Conflicts, f)
			}
			if !slices.Contains(out[i].Files, f) {
				out[i].Files = append(out[i].Files, f)
			}
		}
	}
	return out, heads, nil
}

// mergeOrder says, for each branch compared, whether it merges into the
// project folder's commit cleanly now, and which of the others that merge
// cleanly now would conflict once it has landed. That is asked by merging it
// into the project's commit in the scratch store and predicting the other
// against the result, and only for two branches whose work overlaps: two
// that touch no file in common cannot conflict. So the pairs are at most
// those of the trees compared above.
func mergeOrder(ctx context.Context, root string, scratch *gitx.Scratch, land lander, heads []branchHead, overlaps []proto.Overlap) ([]proto.MergeOrder, error) {
	order := make([]proto.MergeOrder, 0, len(heads))
	touch := func(a, b string) bool {
		return slices.ContainsFunc(overlaps, func(o proto.Overlap) bool { return o.A == a && o.B == b || o.A == b && o.B == a })
	}
	for _, a := range heads {
		o := proto.MergeOrder{Path: a.path, Clean: a.clean}
		after := func(b branchHead) bool { return b.path != a.path && b.clean && touch(a.path, b.path) }
		// Landing a costs a merge and a commit, so it is done only for a
		// branch that would merge after it.
		if a.clean && slices.ContainsFunc(heads, after) {
			landed, ok, err := land(ctx, a.base, a.head)
			if err := unanswered(err); err != nil {
				return order, err
			}
			for _, b := range heads {
				if err != nil || !ok || !after(b) {
					continue
				}
				files, clean, err := radar.Predict(ctx, root, scratch, landed, b.head)
				if err := unanswered(err); err != nil {
					return order, err
				}
				if err == nil && !clean && len(files) > 0 {
					o.Breaks = append(o.Breaks, proto.MergeHurt{Path: b.path, Files: files})
				}
			}
		}
		order = append(order, o)
	}
	return order, nil
}

// RemoveWorktree deletes the folder of a working tree that is clean, merged and
// unused, as it is now and not as a client last saw it. Its branch stays,
// unless deleteBranch is set: then the tree must be on a branch, asked before
// the folder goes, and the branch is deleted only as merged (git branch -d).
// It gives the branch named for deletion once the folder has gone, and where
// the branch was: an error with a branch is a folder removed whose branch git
// kept, so only no error means the branch went.
func RemoveWorktree(ctx context.Context, root, path string, used InUse, deleteBranch bool) (string, proto.BranchDeleted, error) {
	making.Lock()
	defer making.Unlock()
	var gone proto.BranchDeleted
	t, ok, err := worktree(ctx, root, path, used)
	if err != nil {
		return "", gone, err
	}
	if !ok {
		return "", gone, coded(proto.CodeNotFound, worktreeGone)
	}
	if t.Kept != "" {
		return "", gone, coded(proto.CodeConflict, "this working tree is kept: "+t.Kept)
	}
	branch := ""
	if deleteBranch {
		branch = gitx.CurrentBranch(t.Path)
		if branch == "" || localBranch(ctx, root, branch) != nil {
			return "", gone, coded(proto.CodeInvalid, "this working tree is not on a branch, so there is none to delete")
		}
	}
	if err := gitx.Remove(root, t.Path, false); err != nil {
		return "", gone, gitFailed(err)
	}
	if branch == "" {
		return "", gone, nil
	}
	gone, err = DeleteBranch(ctx, root, branch, false)
	if err != nil {
		return branch, gone, coded(proto.CodeConflict, "the working tree was removed, but its branch "+branch+" was kept: "+protoMessage(err))
	}
	return branch, gone, nil
}

// worktreeGone refuses a working tree that is not there: a client names one
// it listed, so it went since, removed or discarded from another device or
// in the terminal.
const worktreeGone = "that working tree is not there any more: it was removed or discarded already"

// protoMessage is err's message as a client is told it: a proto.Error's own,
// without its code.
func protoMessage(err error) string {
	if pe, ok := errors.AsType[*proto.Error](err); ok {
		return pe.Message
	}
	return err.Error()
}

// DiscardWorktree removes the working tree at path though its work is not
// merged or not committed, and deletes its branch with it, unmerged or not.
// Only a tree Flockdeck made is discarded: one made by hand may be on a
// branch that lives on. A tree a session runs in is kept, as is one kept for
// any reason but its work. It gives the branch deleted, if the tree was on
// one, and where it was, or for a tree on no branch its commit, which only
// the audit log then remembers.
func DiscardWorktree(ctx context.Context, root, path string, used InUse) (Discarded, error) {
	making.Lock()
	defer making.Unlock()
	var gone Discarded
	t, ok, err := worktree(ctx, root, path, used)
	if err != nil {
		return gone, err
	}
	if !ok {
		return gone, coded(proto.CodeNotFound, worktreeGone)
	}
	switch {
	// One made by hand may be on a branch that lives on, such as a release's.
	case !t.Made:
		return gone, coded(proto.CodeConflict, "this working tree was not made by Flockdeck, so its work is not discarded; remove it with git")
	case t.Kept != "" && t.Kept != "uncommitted work" && t.Kept != "not merged":
		return gone, coded(proto.CodeConflict, "this working tree is kept: "+t.Kept)
	// Listed as kept for its work, a tree in use says nothing of the session.
	case used != nil && used(t.Path):
		return gone, coded(proto.CodeConflict, "this working tree is kept: a session is running in it")
	}
	// What is not committed is kept as a commit first, whatever the list
	// said a moment ago: a file may have been written since. Without it,
	// nothing is removed.
	if gone.Work, err = gitx.KeepWork(ctx, t.Path, "Work not committed in "+t.Path+", kept when it was discarded"); err != nil {
		return gone, coded(proto.CodeConflict, "nothing was discarded: its uncommitted work could not be kept first: "+protoMessage(gitFailed(err)))
	}
	branch := gitx.CurrentBranch(t.Path)
	if branch != "" && localBranch(ctx, root, branch) != nil {
		branch = ""
	}
	// A tree on no branch leaves only its commit, said in its place.
	head, _ := gitx.ReadOnly(ctx, t.Path, "rev-parse", "--verify", "-q", "HEAD")
	// A ref holds what is thrown away, the work or else the last commit, so
	// that git does not prune it.
	if kept := cmp.Or(gone.Work, strings.TrimSpace(head)); kept != "" {
		ref := discardedRef(t.Path, time.Now())
		if err := gitx.WriteIndex(root, "", "update-ref", "--no-deref", ref, kept, ""); err != nil {
			return Discarded{}, coded(proto.CodeConflict, "nothing was discarded: what it holds could not be kept first: "+protoMessage(gitFailed(err)))
		}
		gone.Ref = ref
	}
	if err := gitx.Remove(root, t.Path, true); err != nil {
		return gone, gitFailed(err)
	}
	if branch == "" {
		gone.Commit = strings.TrimSpace(head)
		return gone, nil
	}
	gone.Branch = branch
	deleted, err := DeleteBranch(ctx, root, branch, true)
	gone.Commit = deleted.Commit
	if err != nil {
		return gone, coded(proto.CodeConflict, "the working tree was removed, but its branch "+branch+" was kept: "+protoMessage(err))
	}
	return gone, nil
}

// Discarded is what DiscardWorktree threw away, as the audit log names it
// so that it can be found again.
type Discarded struct {
	// Branch is the branch deleted with the tree, or "" for a tree on none.
	Branch string
	// Commit is the last commit of the branch, or of the tree on none.
	Commit string
	// Work is a commit of what was not committed, on Commit, or "" when
	// there was nothing.
	Work string
	// Ref is the ref that keeps Work, or Commit when there is no Work, from
	// being pruned: under DiscardedRefs, which are never pushed.
	Ref string
}

// DiscardedRefs is where the work of discarded trees is kept, out of
// refs/heads so that it is not shown as a branch.
const DiscardedRefs = "refs/flockdeck/discarded/"

// DiscardedKeep is how long a discarded tree's ref is kept.
const DiscardedKeep = 30 * 24 * time.Hour

// discardedRef names the ref of the tree at path discarded at now: the time
// first, which PruneDiscarded reads, then the folder's name as a ref may
// spell it.
func discardedRef(path string, now time.Time) string {
	name := strings.Map(func(r rune) rune {
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_') {
			return r
		}
		return '-'
	}, filepath.Base(path))
	return DiscardedRefs + strconv.FormatInt(now.Unix(), 10) + "-" + cmp.Or(strings.Trim(name, "-"), "tree")
}

// PruneDiscarded deletes the refs of trees discarded more than DiscardedKeep
// before now, in the repository of the checkout at dir. git prunes what they
// kept later, as it does any commit nothing holds. A ref holds the only copy
// of a discarded tree's work, so a clock set forward must not take it: one
// goes only once an earlier prune, expiry.Confirm before, found it as old
// (see package expiry), and what each prune found is kept in the
// repository's git folder.
func PruneDiscarded(ctx context.Context, dir string, now time.Time) error {
	out, err := gitx.ReadOnly(ctx, dir, "for-each-ref", "--format=%(refname)", DiscardedRefs)
	if err != nil {
		return gitFailed(err)
	}
	common, err := gitx.CommonDir(dir)
	if err != nil {
		return gitFailed(err)
	}
	seenFile := filepath.Join(common, pruneSeen)
	seen := expiry.At(expiry.Load(seenFile), now)
	var deleted []string
	var errs []error
	for _, ref := range outputLines(out) {
		stamp, _, _ := strings.Cut(strings.TrimPrefix(ref, DiscardedRefs), "-")
		at, err := strconv.ParseInt(stamp, 10, 64)
		if err != nil || now.Sub(time.Unix(at, 0)) <= DiscardedKeep || !seen.Due(ref) {
			continue
		}
		if err := gitx.WriteIndex(dir, "", "update-ref", "-d", ref); err != nil {
			errs = append(errs, gitFailed(err))
			continue
		}
		deleted = append(deleted, ref)
	}
	return errors.Join(append(errs, expiry.Save(seenFile, seen.Found(deleted...)))...)
}

// pruneSeen is the file, in a repository's common git folder, of the
// discarded trees' refs that PruneDiscarded found past DiscardedKeep.
const pruneSeen = "flockdeck-prune-seen"

// maxIgnoredWalk is proto.MaxIgnoredWalk, a variable so a test can lower it.
var maxIgnoredWalk = proto.MaxIgnoredWalk

// IgnoredIn is what removing the working tree at path would delete that git
// does not keep: its ignored files, counted and sized up to maxIgnoredWalk,
// with the first few of git's names for them. Links are counted, not followed.
func IgnoredIn(ctx context.Context, root, path string) (proto.IgnoredFiles, error) {
	res := proto.IgnoredFiles{Paths: []string{}}
	trees, err := Worktrees(ctx, root, nil)
	if err != nil {
		return res, err
	}
	i := slices.IndexFunc(trees, func(t proto.Worktree) bool { return t.Path == filepath.Clean(path) })
	switch {
	case i < 0:
		return res, coded(proto.CodeNotFound, "that is not a working tree of the project")
	case trees[i].Main:
		return res, coded(proto.CodeInvalid, "the project folder is not removed")
	}
	dir := trees[i].Path
	// A wholly ignored folder is one name, so git does not list node_modules.
	out, err := gitx.ReadOnly(ctx, dir, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory")
	if err != nil {
		return res, gitFailed(err)
	}
	stop := errors.New("enough")
	for _, name := range strings.Split(out, "\x00") {
		if name == "" {
			continue
		}
		if len(res.Paths) < proto.MaxIgnoredPaths {
			res.Paths = append(res.Paths, name)
		}
		err := filepath.WalkDir(filepath.Join(dir, filepath.FromSlash(name)), func(_ string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if res.Count == maxIgnoredWalk {
				res.More = true
				return stop
			}
			res.Count++
			if info, err := d.Info(); err == nil && d.Type().IsRegular() {
				res.Bytes += info.Size()
			}
			return nil
		})
		if errors.Is(err, stop) {
			break
		}
	}
	return res, nil
}

// Removals tells those that keep something for a working tree, once the IDE
// has removed the tree, so they can forget it. The zero value is ready.
type Removals struct {
	mu        sync.Mutex
	listeners []func(dir string)
}

// OnRemoved calls f with the folder of each working tree removed from now on.
func (r *Removals) OnRemoved(f func(dir string)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.listeners = append(r.listeners, f)
}

func (r *Removals) removed(dir string) {
	r.mu.Lock()
	listeners := slices.Clone(r.listeners)
	r.mu.Unlock()
	for _, f := range listeners {
		f(dir)
	}
}

// RegisterWorktrees serves the vcs.worktrees methods. used says whether a
// session is running in a folder, removals hears of each tree removed, and
// record writes a branch deleted with its tree to the audit log, as
// vcs.branchDelete does; it may be nil.
// The returned watcher reports, once its Run is called, branches moved
// outside the IDE in a project whose list was read.
func RegisterWorktrees(srv *api.Server, resolve resolver, used InUse, removals *Removals, record Audit) *RefWatcher {
	if record == nil {
		record = func(context.Context, string, string) {}
	}
	root := func(p proto.RepoParams) (string, error) { return resolve(p.Checkout()) }
	// named is p with its repository named as on disk, for what is echoed.
	named := func(p proto.RepoParams) proto.RepoParams {
		p.Repo = canonical(resolve, p.Checkout()).Repo
		return p
	}
	changed := func(p proto.RepoParams) { srv.Broadcast("vcs.changed", p.Checkout()) }
	refs := NewRefWatcher(func(c proto.CheckoutParams) { srv.Broadcast("vcs.changed", c) }, func(projectID string) { srv.Broadcast("vcs.repos", proto.ProjectParams{ProjectID: projectID}) })
	// A closed project stops being polled and reported.
	refs.live = func(projectID string) bool {
		_, err := root(proto.RepoParams{ProjectID: projectID})
		return err == nil
	}
	refs.connected = srv.Connected
	srv.Handle("vcs.repos", api.Func(func(_ context.Context, _ *api.Conn, p proto.ProjectParams) (proto.RepoList, error) {
		dir, err := root(proto.RepoParams{ProjectID: p.ProjectID})
		if err != nil {
			return proto.RepoList{}, err
		}
		repos := refs.Track(p.ProjectID, dir)
		return proto.RepoList{Repos: repos}, nil
	}))
	srv.Handle("vcs.worktrees.list", api.Func(func(ctx context.Context, _ *api.Conn, p proto.RepoParams) (proto.WorktreeList, error) {
		var none proto.WorktreeList
		dir, err := root(p)
		if err != nil {
			return none, err
		}
		if top, err := root(proto.RepoParams{ProjectID: p.ProjectID}); err == nil {
			refs.Track(p.ProjectID, top)
		}
		repo := named(p).Repo
		return worktreeLists.get(ctx, filepath.Clean(dir)+"\x00"+repo, func(ctx context.Context) (proto.WorktreeList, error) {
			trees, read, err := worktreesKeyed(ctx, dir, used, "")
			if err != nil {
				return none, err
			}
			for i := range trees {
				trees[i].Repo = repo
			}
			overlaps, order, err := keptForecasts.forecast(ctx, dir, trees, read)
			if err != nil {
				return none, err
			}
			return proto.WorktreeList{Worktrees: trees, Overlaps: overlaps, Order: order}, nil
		})
	}))
	srv.Handle("vcs.worktrees.create", api.Func(func(ctx context.Context, _ *api.Conn, p proto.WorktreeCreateParams) (proto.Worktree, error) {
		var none proto.Worktree
		dir, err := root(p.RepoParams)
		if err != nil {
			return none, err
		}
		path, err := NewWorktree(context.WithoutCancel(ctx), dir, p.Branch)
		if err != nil {
			return none, err
		}
		repo := named(p.RepoParams)
		changed(repo)
		if _, err := os.Stat(path); err != nil {
			return none, gitFailed(err)
		}
		return proto.Worktree{Path: filepath.Clean(path), Branch: p.Branch, Repo: repo.Repo}, nil
	}))
	srv.Handle("vcs.worktrees.remove", api.Func(func(ctx context.Context, _ *api.Conn, p proto.WorktreeRemoveParams) (proto.Empty, error) {
		dir, err := root(p.RepoParams)
		if err != nil {
			return proto.Empty{}, err
		}
		defer changed(named(p.RepoParams))
		// A set's folder goes with the last of its worktrees.
		set := ""
		if top, err := root(proto.RepoParams{ProjectID: p.ProjectID}); err == nil {
			set = SetHolding(top, p.Path)
		}
		var gone Discarded
		if p.Discard {
			gone, err = DiscardWorktree(context.WithoutCancel(ctx), dir, p.Path, used)
		} else {
			var deleted proto.BranchDeleted
			gone.Branch, deleted, err = RemoveWorktree(context.WithoutCancel(ctx), dir, p.Path, used, p.DeleteBranch)
			gone.Commit = deleted.Commit
		}
		branch := gone.Branch
		if set != "" && (err == nil || branch != "") {
			removeEmpty(set, filepath.Clean(p.Path))
		}
		// The work not committed, kept as a commit, is found by the id written
		// here, and by the ref that keeps it.
		kept := ""
		if gone.Ref != "" {
			kept = ", kept as " + gone.Ref
		}
		if gone.Work != "" {
			record(ctx, "discard uncommitted work", filepath.Clean(p.Path)+" at "+gone.Work+" in "+dir+kept)
			kept = ""
		}
		switch {
		case err == nil && branch != "" && p.Discard:
			record(ctx, "discard branch", branch+" at "+gone.Commit+" in "+dir+kept)
		case err == nil && branch != "":
			record(ctx, "delete branch", branch+" at "+gone.Commit+" in "+dir)
		// A discarded tree on no branch: its commit is all there is to find its work by.
		case err == nil && p.Discard && gone.Commit != "":
			record(ctx, "discard detached tree", filepath.Clean(p.Path)+" at "+gone.Commit+" in "+dir+kept)
		}
		// The folder went even when its branch stayed.
		if err == nil || branch != "" {
			removals.removed(filepath.Clean(p.Path))
		}
		return proto.Empty{}, err
	}))
	srv.Handle("vcs.worktrees.ignored", api.Func(func(ctx context.Context, _ *api.Conn, p proto.WorktreeRemoveParams) (proto.IgnoredFiles, error) {
		dir, err := root(p.RepoParams)
		if err != nil {
			return proto.IgnoredFiles{}, err
		}
		return IgnoredIn(ctx, dir, p.Path)
	}))
	srv.Handle("vcs.worktrees.prune", api.Func(func(_ context.Context, _ *api.Conn, p proto.RepoParams) (proto.PruneResult, error) {
		dir, err := root(p)
		if err != nil {
			return proto.PruneResult{}, err
		}
		n, err := gitx.Prune(dir)
		if err != nil {
			return proto.PruneResult{}, gitFailed(err)
		}
		changed(named(p))
		return proto.PruneResult{Pruned: n}, nil
	}))
	return refs
}
