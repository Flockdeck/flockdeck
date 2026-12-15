package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// This file is what the conflict radar (internal/radar) asks of git. It makes
// a commit holding everything a checkout has (committed, uncommitted and
// untracked) without touching the checkout's index, working tree or refs, and
// merges two such commits in memory.
//
// What is not verified, because nothing here was run against them: a clean
// filter or LFS (git add -A runs the filter, and LFS writes its own files under
// the real git directory, which this package does not prevent), a custom merge
// driver (merge-tree runs the drivers a .gitattributes names), a sparse checkout
// with a non-cone pattern list, and a partial clone (GIT_NO_LAZY_FETCH stops
// merge-tree fetching missing blobs from git 2.44; an older git may fetch).
// core.fsmonitor is switched off for every command (ownConfig), so no
// monitor is started or asked.

// MaxSnapshotFiles bounds how many changed paths a checkout may have and still
// be compared. It is changes.go's maxCounted for the same reason: a checkout
// with more than that changed (a build's output left untracked, a rename of a
// whole tree) is not the few files two agents are fighting over, and hashing
// and diffing it every refresh is the cost the radar must not add.
const MaxSnapshotFiles = maxCounted

// ErrTooManyFiles is what Snapshot returns for a checkout past MaxSnapshotFiles.
var ErrTooManyFiles = errors.New("too many changed files to compare")

// ErrMidOperation is what Snapshot returns for a checkout in the middle of a
// merge, cherry-pick, revert, am, rebase or bisect, or with unmerged files: its
// files then hold conflict markers and half-applied work, which is no state
// anybody has chosen to merge.
var ErrMidOperation = errors.New("in the middle of an operation")

// ErrShallow is what Snapshot returns when a shallow clone shows no history in
// common with the base: the commits that would be shared may be ones it does not
// have, so "nothing in common" is not something it can say.
var ErrShallow = errors.New("a shallow clone cannot say whether its history is shared with the base")

// scratchPrefix names the directories NewScratch makes, which SweepTemp
// looks for.
const scratchPrefix = "flockdeck-radar-"

// Snap is a snapshot of one checkout.
type Snap struct {
	// Commit is the snapshot as a commit, which is what merge-tree takes: it
	// had a bare tree refused, and the commit gives it a merge base too.
	Commit string
	// Tree identifies the content exactly, so equal trees need no second look.
	Tree string
	// Head is the commit the checkout is on. The merge base of two snapshots
	// comes from their heads, so two snapshots are the same merge only when
	// both their trees and their heads are.
	Head string
	// Dirs are the directories a file of Paths was moved out of, which a path
	// another checkout adds under one of them meets; see changedPaths.
	Dirs []string
	// Paths are the files the checkout changes against the merge base with the
	// base branch (committed work counts, not only what is uncommitted), both
	// names of a rename, and a submodule bumped to another commit.
	Paths []string
	// Empty says there is nothing to compare: no change against the base.
	// Commit, Tree and Paths are then unset.
	Empty bool
	// Unrelated says Empty is because the checkout has no history in common with
	// the base, so nothing has been checked.
	Unrelated bool
	// from is the commit Paths are against: the merge base with the base.
	from string
}

// Snapshot makes a commit of everything checkout dir has, under scratch.
//
// base is a commit the checkout's work is measured from ; empty
// measures from the checkout's own HEAD, so only uncommitted work counts.
// dirty says the checkout has uncommitted or untracked files. Without any, the
// snapshot is HEAD itself and nothing is hashed.
//
// The checkout's own index is never opened for writing and its lock never
// taken. The scratch index is seeded with a copy of the real one, so git add
// has a stat cache to skip unchanged files by, which matters on a large
// checkout. The copy is checked (see indexIsWhole), and when it cannot be
// read, because it was caught mid-write or is a split index whose shared part
// is elsewhere, the scratch index starts from HEAD instead. git's own messages
// are dropped: the CRLF warnings of a Windows checkout are not the radar's to
// show.
//
// An untracked file is in no index, so the stat cache does not help with it:
// every one is read and hashed again every time. That is why the radar skips a
// checkout with more than MaxSnapshotFiles of them before it gets here.
//
// A checkout in the middle of an operation, or with unmerged files, is not
// snapshotted: ErrMidOperation. One with too many changed files is ErrTooManyFiles.
func Snapshot(ctx context.Context, dir string, s *Scratch, base string, dirty bool) (Snap, error) {
	if !s.usable() {
		return Snap{}, errNoScratch
	}
	if dirty {
		// Copying the working tree adds every file to the scratch index, which runs
		// a clean filter on each.
		if err := UnsafeReadConfig(ctx, dir); err != nil {
			return Snap{}, err
		}
	}
	out, err := runEnvOut(ctx, dir, nil, "rev-parse", "--git-dir", "HEAD")
	if err != nil {
		return Snap{}, err
	}
	lines := strings.Split(out, "\n")
	if len(lines) != 2 {
		return Snap{}, fmt.Errorf("git rev-parse said %q", out)
	}
	gitDir, head := strings.TrimSpace(lines[0]), strings.TrimSpace(lines[1])
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(dir, gitDir)
	}
	if op := midOperation(gitDir); op != "" {
		return Snap{}, fmt.Errorf("%w: %s", ErrMidOperation, op)
	}
	from := head
	if base != "" {
		out, _, err := runCapture(ctx, commandTimeout, dir, "merge-base", head, base)
		if err != nil {
			// Exit status 1 is git saying there is no common history. Anything
			// else (a base it cannot find, a timeout) is no answer, and an
			// answer of "nothing to compare" given for it would be remembered.
			if exitCode(err) == 1 {
				// In a shallow clone the history that would be shared may be
				// the part that was not fetched: no answer, not an empty one.
				shallow, serr := runEnvOut(ctx, dir, nil, "rev-parse", "--is-shallow-repository")
				if serr != nil {
					return Snap{}, serr
				}
				if shallow == "true" {
					return Snap{}, ErrShallow
				}
				return Snap{Empty: true, Unrelated: true}, nil
			}
			return Snap{}, err
		}
		from = strings.TrimSpace(out)
	}
	if !dirty && from == head {
		return Snap{Empty: true}, nil
	}

	snap := Snap{Commit: head, Head: head}
	env := s.env
	if dirty {
		index := s.index(dir)
		env = s.envFor(index)
		seeded, unmerged := seedFromIndex(ctx, dir, env, index)
		if unmerged {
			return Snap{}, fmt.Errorf("%w: unmerged files", ErrMidOperation)
		}
		var staged map[string]bool // repositories only the checkout's own index holds
		if !seeded {
			_ = os.Remove(index)
			// An index built from HEAD has every file in it checked out. In a
			// sparse checkout most are not, and git add -A would stage all of
			// them as deleted. Better no answer this time than that one.
			if out, _, err := runCapture(ctx, commandTimeout, dir, "config", "--bool", "--get", "core.sparseCheckout"); err == nil && strings.TrimSpace(out) == "true" {
				return Snap{}, errors.New("the index of a sparse checkout could not be copied")
			}
			if _, err := runToEnv(ctx, commandTimeout, dir, env, nil, &bytes.Buffer{}, "read-tree", "HEAD"); err != nil {
				return Snap{}, err
			}
			// An index built from HEAD does not hold a repository somebody staged
			// and nobody committed, which would then look untracked and be left out.
			// The checkout's own index is read, and not written, for them.
			staged = realGitlinks(ctx, dir, env)
		}
		if scratchSubmodulesUnsafe(dir, env, staged) {
			return Snap{}, &UnsafeConfigError{Key: "a submodule's config"}
		}
		if err := addAll(ctx, dir, env, staged); err != nil {
			return Snap{}, err
		}
		tree, err := runEnvOut(ctx, dir, env, "write-tree")
		if err != nil {
			return Snap{}, err
		}
		snap.Commit, err = runEnvOut(ctx, dir, env, "commit-tree", tree, "-p", head, "-m", "snapshot")
		if err != nil {
			return Snap{}, err
		}
	}
	snap.Tree, err = revParse(ctx, dir, env, snap.Commit+"^{tree}")
	if err != nil {
		return Snap{}, err
	}
	snap.from = from
	snap.Paths, snap.Dirs, err = changedPaths(ctx, dir, env, from, snap.Commit)
	if err != nil {
		return Snap{}, err
	}
	if len(snap.Paths) == 0 {
		return Snap{Empty: true}, nil
	}
	return snap, nil
}

// Kept is a Snap without its lists of files: a few ids, which Again makes
// the Snap of again while the Scratch it was made in is open.
type Kept struct {
	commit, tree, head, from string
	empty, unrelated         bool
}

// Keep is what Again needs to give s back.
func (s Snap) Keep() Kept {
	return Kept{commit: s.Commit, tree: s.Tree, head: s.Head, from: s.from, empty: s.Empty, unrelated: s.Unrelated}
}

// Again is the Snap k was kept from, its files listed again from its commit:
// a comparison of two trees, which reads nothing of the checkout at dir. k
// must come from a Snap made in s.
func Again(ctx context.Context, dir string, s *Scratch, k Kept) (Snap, error) {
	if !s.usable() {
		return Snap{}, errNoScratch
	}
	if k.empty {
		return Snap{Empty: true, Unrelated: k.unrelated}, nil
	}
	snap := Snap{Commit: k.commit, Tree: k.tree, Head: k.head, from: k.from}
	var err error
	snap.Paths, snap.Dirs, err = changedPaths(ctx, dir, s.env, k.from, k.commit)
	return snap, err
}

// scratchSubmodulesUnsafe says whether git add -A into the scratch index would
// run a submodule's configuration: it looks inside the submodules that index
// holds, and the staged ones added to it.
//
// It reads the scratch index, which is a copy of the real one checked whole or
// one built from HEAD, and not the real one. git ls-files does not check an
// index's checksum: given one cut short, it either listed what was left, junk
// included, or refused, depending on the bytes at the cut. So the real index
// could hide a submodule, or refuse a snapshot that would have been safe.
func scratchSubmodulesUnsafe(dir string, env []string, staged map[string]bool) bool {
	if submodulesUnsafe(dir, env, nil, 0) {
		return true
	}
	for path := range staged {
		if submoduleUnsafe(dir, path, 0) {
			return true
		}
	}
	return false
}

// exitCode is the exit status of the git command err came from, or -1 when it
// did not come from one that ran and exited.
func exitCode(err error) int {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	return -1
}

// midOperation names what the checkout whose git directory is gitDir is in the
// middle of, or "" when it is in none, from the files git leaves there while it
// is.
func midOperation(gitDir string) string {
	for _, f := range []struct{ file, name string }{
		{"MERGE_HEAD", "a merge"},
		{"CHERRY_PICK_HEAD", "a cherry-pick"},
		{"REVERT_HEAD", "a revert"},
		{"rebase-merge", "a rebase"},
		{"rebase-apply", "a rebase or am"},
		{"BISECT_LOG", "a bisect"},
	} {
		if _, err := os.Stat(filepath.Join(gitDir, f.file)); err == nil {
			return f.name
		}
	}
	return ""
}

// runEnvOut runs git with env and returns its trimmed output.
func runEnvOut(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	var out bytes.Buffer
	if _, err := runToEnv(ctx, commandTimeout, dir, env, nil, &out, args...); err != nil {
		return "", err
	}
	return strings.TrimSpace(out.String()), nil
}

func revParse(ctx context.Context, dir string, env []string, rev string) (string, error) {
	return runEnvOut(ctx, dir, env, "rev-parse", "--verify", "--quiet", rev)
}

// changedPaths lists what the commit to changes against the commit from, and
// the directories a file was moved out of. A rename is named by both its
// paths, so that one agent renaming a file and another editing it still meet
// in the radar's first filter. A submodule (a gitlink, mode 160000) is a path
// like another, so that two panes bumping it differently meet and merge-tree
// decides.
//
// Only paths count toward MaxSnapshotFiles. The directories are a second set,
// bounded by the same number: a file moved to another directory may be one of a
// directory moved whole, and git carries a file another pane adds to the old
// directory across to the new, or stops on it. That pane's path is not in the
// first set, so the old directories are in the second, which a path under them
// meets.
func changedPaths(ctx context.Context, dir string, env []string, from, to string) (paths, dirs []string, err error) {
	// reads no working tree: from and to are both commits.
	out, err := runEnvOut(ctx, dir, env, "diff", "--raw", "-z", "--no-abbrev", "--find-renames", "--no-ext-diff", "--no-textconv", from, to)
	if err != nil {
		return nil, nil, err
	}
	fields := strings.Split(out, "\x00")
	seen, seenDir := map[string]bool{}, map[string]bool{}
	for i := 0; i < len(fields); i++ {
		meta := fields[i]
		if !strings.HasPrefix(meta, ":") {
			continue
		}
		// ":100644 100644 <old id> <new id> M", or R/C with a score.
		parts := strings.Fields(meta)
		if len(parts) < 5 {
			continue
		}
		names := 1
		if c := parts[4][0]; c == 'R' || c == 'C' {
			names = 2
		}
		var named []string
		for j := 0; j < names && i+1 < len(fields); j++ {
			i++
			named = append(named, fields[i])
		}
		for _, p := range named {
			if !seen[p] {
				seen[p] = true
				paths = append(paths, p)
			}
		}
		if len(named) == 2 && path.Dir(named[0]) != path.Dir(named[1]) {
			for d := path.Dir(named[0]); d != "." && d != "/"; d = path.Dir(d) {
				if !seenDir[d] {
					seenDir[d] = true
					dirs = append(dirs, d)
				}
			}
		}
		if len(paths) > MaxSnapshotFiles || len(dirs) > MaxSnapshotFiles {
			return nil, nil, ErrTooManyFiles
		}
	}
	return paths, dirs, nil
}

// MergeTree merges two snapshot commits in memory and returns what git said:
// the merged tree's id and then, when conflict is set, the conflicted paths,
// NUL separated. A conflict is the answer git gives with exit status 1 and a
// tree id first on stdout. Exit 1 with anything else is an error (git exits 1
// for a commit it cannot find too), and so is every other non-zero status.
//
// It runs under scratch, so the merged tree goes into the scratch object
// store, and in dir, any checkout of the repository. No ref, index or working
// tree is read or written. The merge is in memory; the snapshots it merges
// were written to the scratch directory.
func MergeTree(ctx context.Context, dir string, s *Scratch, a, b string) (out string, conflict bool, err error) {
	if !s.usable() {
		return "", false, errNoScratch
	}
	var buf bytes.Buffer
	_, err = runToEnv(ctx, commandTimeout, dir, s.env, nil, &buf,
		"merge-tree", "--write-tree", "--name-only", "--no-messages", "-z", a, b)
	if err == nil {
		return buf.String(), false, nil
	}
	if exitCode(err) == 1 {
		if !startsWithTreeID(buf.String()) {
			return "", false, fmt.Errorf("git merge-tree exited 1 without a merged tree: %w", err)
		}
		return buf.String(), true, nil
	}
	return "", false, err
}

// MergedCommit is a commit in the scratch store of a and b merged, with both
// as parents, for a later merge-tree against it: what the project would be
// once b landed on a. ok is false, with no commit, when they conflict.
func MergedCommit(ctx context.Context, dir string, s *Scratch, a, b string) (commit string, ok bool, err error) {
	out, conflict, err := MergeTree(ctx, dir, s, a, b)
	if err != nil || conflict {
		return "", false, err
	}
	tree, _, _ := strings.Cut(out, "\x00")
	if !startsWithTreeID(tree + "\x00") {
		return "", false, fmt.Errorf("git merge-tree gave no tree: %q", out)
	}
	commit, err = runEnvOut(ctx, dir, s.env, "commit-tree", tree, "-p", a, "-p", b, "-m", "merge forecast")
	if err != nil {
		return "", false, err
	}
	return commit, true, nil
}

// ScratchBlobs reads the files at paths in tree, a tree merge-tree wrote
// into the scratch store, each that is at most max bytes. It runs two git
// processes whatever the number of paths: cat-file --batch-check for their
// sizes, then cat-file --batch for those under max, so a file over it is
// not read at all. A path the tree lacks, one that is not a file, or one
// with a line break (which the batch input cannot hold) is left out.
func ScratchBlobs(ctx context.Context, dir string, s *Scratch, tree string, paths []string, max int) (map[string]string, error) {
	if !s.usable() {
		return nil, errNoScratch
	}
	var asked []string
	for _, p := range paths {
		if !strings.ContainsAny(p, "\r\n") {
			asked = append(asked, p)
		}
	}
	out := map[string]string{}
	if len(asked) == 0 {
		return out, nil
	}
	specs := func(ps []string) *strings.Reader {
		var b strings.Builder
		for _, p := range ps {
			b.WriteString(tree + ":" + p + "\n")
		}
		return strings.NewReader(b.String())
	}
	var sizes bytes.Buffer
	if _, err := runToEnv(ctx, commandTimeout, dir, s.env, specs(asked), &sizes, "cat-file", "--batch-check"); err != nil {
		return nil, err
	}
	// One line a spec, in order: "<id> <type> <size>", or "<spec> missing".
	var read []string
	for i, line := range strings.Split(strings.TrimSuffix(sizes.String(), "\n"), "\n") {
		f := strings.Fields(line)
		if i >= len(asked) || len(f) != 3 || f[1] != "blob" {
			continue
		}
		if n, err := strconv.Atoi(f[2]); err == nil && n <= max {
			read = append(read, asked[i])
		}
	}
	if len(read) == 0 {
		return out, nil
	}
	var blobs bytes.Buffer
	if _, err := runToEnv(ctx, commandTimeout, dir, s.env, specs(read), &blobs, "cat-file", "--batch"); err != nil {
		return nil, err
	}
	// Each is "<id> blob <size>\n", the bytes, then "\n".
	rest := blobs.Bytes()
	for _, p := range read {
		header, after, ok := bytes.Cut(rest, []byte("\n"))
		if !ok {
			break
		}
		f := strings.Fields(string(header))
		if len(f) != 3 || f[1] != "blob" {
			rest = after
			continue
		}
		n, err := strconv.Atoi(f[2])
		if err != nil || n > len(after) {
			break
		}
		out[p] = string(after[:n])
		rest = bytes.TrimPrefix(after[n:], []byte("\n"))
	}
	return out, nil
}

// startsWithTreeID says whether out begins with a 40 or 64 digit hex object
// id followed by a NUL, which is how merge-tree -z starts an answer.
func startsWithTreeID(out string) bool {
	id, _, found := strings.Cut(out, "\x00")
	if !found || (len(id) != 40 && len(id) != 64) {
		return false
	}
	for _, r := range id {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

// maxSnapshotBytes and maxSnapshotFileBytes bound what a snapshot copies into
// the scratch object store: the untracked and modified files of a checkout may
// total 100 MB, and none may be larger than 25 MB. A build's output, a database
// dump or a video left in a checkout is not the few files two agents are
// fighting over, and git add would hash and write all of it into the scratch
// store every poll. Past either the checkout is not read (ErrTooBig).
const (
	maxSnapshotBytes     int64 = 100 << 20
	maxSnapshotFileBytes int64 = 25 << 20
)
