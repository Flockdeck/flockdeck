package gitx

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Status summarises a working tree: what is checked out, whether it has
// uncommitted work, and how it stands against its upstream.
type Status struct {
	Branch string
	Head   string // short commit id
	// Commit is the full id of the commit HEAD is on, empty before the first
	// commit. Head is its short form, which is all two different commits can
	// share a start of.
	Commit   string
	Detached bool
	Upstream string
	Ahead    int
	Behind   int
	// Unborn marks a branch with no commits on it yet, where Head is empty
	// because there is nothing to point at.
	Unborn bool
	// Operation names what a detached checkout is in the middle of ("rebasing"
	// or "bisecting") when Branch was read from that operation's state rather
	// than from HEAD, which names no branch while it runs. A rebase started
	// from a detached HEAD has no branch to read, and is "rebasing" with
	// Branch empty.
	Operation string
	// Dirty counts tracked files with changes; Untracked counts new files.
	Dirty     int
	Untracked int
	// Unreadable marks a checkout that was not read: its configuration names a
	// program that comparing the working tree would run (see UnsafeReadConfig),
	// or git failed or did not answer in time. Everything else is empty, so it
	// is not a checkout with nothing changed.
	Unreadable bool
	// Key changes whenever what a snapshot of the checkout would hold may
	// have: see StatusKeyed. Only StatusKeyed sets it, and "" is no key.
	Key string
}

// HasChanges reports whether anything is uncommitted.
func (s Status) HasChanges() bool { return s.Dirty > 0 || s.Untracked > 0 }

// StatusOf reads a working tree's state in a single git call.
//
// `--porcelain=v2 --branch` reports the branch, upstream and ahead/behind
// counts alongside the file entries, which avoids the several invocations the
// same information would otherwise take.
func StatusOf(dir string) Status {
	st, err := status(dir, commandTimeout, false)
	st.Unreadable = err != nil
	return st
}

// StatusKeyed is StatusOf with Key set, for dir at the top of its checkout.
// The key is a hash of what git status said, which holds the commit HEAD is
// on and each changed file's index entry, with the size and time of change
// of each file it names, and of the index file. So an edit, an edit again
// to a file already changed, staging, a checkout, a commit and a git command
// run anywhere else each change it. A checkout with more than
// MaxSnapshotFiles changes, or a name the key cannot follow, has none.
func StatusKeyed(dir string) Status {
	st, err := status(dir, commandTimeout, true)
	st.Unreadable = err != nil
	return st
}

// status reads dir's state, giving up after timeout, with its Key if keyed.
func status(dir string, timeout time.Duration, keyed bool) (Status, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var st Status
	if err := UnsafeReadConfig(ctx, dir); err != nil {
		return st, err
	}
	// --untracked-files=all counts every file in a new directory, where "normal"
	// collapses the directory into one entry.
	// Not inside submodules: finding work left uncommitted in one means a git
	// status of its own inside every submodule, every refresh, which reads that
	// submodule's own configuration (.git/modules/<name>/config, written by whoever
	// works in the checkout) and runs its clean filters, and the check of this
	// repository's configuration does not see it. That work cannot be committed from
	// here anyway. A submodule moved to another commit is this repository's change,
	// and is still counted.
	args := []string{"status", "--porcelain=v2", "--branch", "--untracked-files=all", "--ignore-submodules=dirty"}
	var read *statusLines
	err := retryIndex(func() (e error) {
		read = &statusLines{keep: keyed}
		_, e = runToEnv(ctx, timeout, dir, nil, nil, read, args...)
		read.end()
		return e
	})
	if err != nil {
		return st, err
	}
	st = read.st
	// An upstream git names but cannot count against is one that is gone:
	// deleted on the remote and pruned here. Read as 0 and 0 it was shown as
	// "level with" a branch that no longer exists, over commits that were
	// never pushed. It is no upstream, as UpstreamOf already said, and Push
	// sets up another.
	if !read.counted {
		st.Upstream = ""
	}
	if st.Detached && st.Branch == "" {
		st.Branch, st.Operation = operationBranch(ctx, dir)
	}
	if read.keep {
		st.Key = statusKey(dir, read.kept.String())
	}
	return st, nil
}

// statusLines reads git status --porcelain=v2 as git writes it, a line at a
// time. Held whole, the output of a checkout with a folder of 100,000 new
// files that nothing ignores, such as a node_modules, was megabytes for
// every worktree listed, eight at once, to count its lines. What a key is
// made from is kept only while there are few enough changes to have one.
type statusLines struct {
	st      Status
	counted bool // git said how far ahead and behind the upstream is
	partial []byte
	wrote   int64 // bytes git wrote
	// keep says the output is kept for a key, in kept: until it names more
	// than MaxSnapshotFiles files.
	keep bool
	kept strings.Builder
}

// String is what is kept of the output, for an error message; it is "" only
// when git wrote nothing, as the start of git is tried again only then.
func (r *statusLines) String() string {
	s := r.kept.String() + string(r.partial)
	if s == "" && r.wrote > 0 {
		return fmt.Sprintf("(%d bytes of status)", r.wrote)
	}
	return s
}

func (r *statusLines) Write(p []byte) (int, error) {
	n := len(p)
	r.wrote += int64(n)
	for {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			r.partial = append(r.partial, p...)
			return n, nil
		}
		r.partial = append(r.partial, p[:i+1]...)
		r.line(string(r.partial))
		r.partial, p = r.partial[:0], p[i+1:]
	}
}

// end reads a last line that has no newline.
func (r *statusLines) end() {
	if len(r.partial) > 0 {
		r.line(string(r.partial))
		r.partial = nil
	}
}

// line takes one line as git wrote it, its newline included.
func (r *statusLines) line(raw string) {
	r.parse(strings.TrimRight(raw, "\r\n"))
	if !r.keep {
		return
	}
	if r.st.Dirty+r.st.Untracked > MaxSnapshotFiles {
		r.keep, r.kept = false, strings.Builder{}
		return
	}
	r.kept.WriteString(raw)
}

func (r *statusLines) parse(line string) {
	st := &r.st
	switch {
	case strings.HasPrefix(line, "# branch.oid "):
		// A repository with no commits yet reports "(initial)" here, which
		// must not be shortened into a commit-id-looking "(initia".
		oid := strings.TrimPrefix(line, "# branch.oid ")
		if oid == "(initial)" {
			st.Unborn = true
			break
		}
		st.Commit = oid
		if len(oid) > 7 {
			oid = oid[:7]
		}
		st.Head = oid
	case strings.HasPrefix(line, "# branch.head "):
		head := strings.TrimPrefix(line, "# branch.head ")
		if head == "(detached)" {
			st.Detached = true
		} else {
			st.Branch = head
		}
	case strings.HasPrefix(line, "# branch.upstream "):
		st.Upstream = strings.TrimPrefix(line, "# branch.upstream ")
	case strings.HasPrefix(line, "# branch.ab "):
		// Format: "# branch.ab +2 -3"
		fields := strings.Fields(strings.TrimPrefix(line, "# branch.ab "))
		if len(fields) == 2 {
			st.Ahead, _ = strconv.Atoi(strings.TrimPrefix(fields[0], "+"))
			st.Behind, _ = strconv.Atoi(strings.TrimPrefix(fields[1], "-"))
			r.counted = true
		}
	case strings.HasPrefix(line, "? "):
		st.Untracked++
	case strings.HasPrefix(line, "1 AD "), strings.HasPrefix(line, "2 CD "):
		// Added (or copied) and then deleted, which leaves nothing to
		// commit; the file list leaves it out, and the count agrees with
		// it.
	case strings.HasPrefix(line, "1 "), strings.HasPrefix(line, "2 "), strings.HasPrefix(line, "u "):
		st.Dirty++
	}
}

// statusKey is Status.Key for dir, from what git status --porcelain=v2 said.
func statusKey(dir, out string) string {
	h := sha256.New()
	h.Write([]byte(out))
	stamp := func(path string) {
		fi, err := os.Lstat(path)
		if err != nil {
			fmt.Fprintf(h, "\x00%s gone", path)
			return
		}
		fmt.Fprintf(h, "\x00%s %d %d", path, fi.Size(), fi.ModTime().UnixNano())
	}
	gitDir, linked := GitDirFile(dir)
	if !linked {
		gitDir = filepath.Join(dir, ".git")
	}
	stamp(filepath.Join(gitDir, "index"))
	for _, line := range strings.Split(out, "\n") {
		names, ok := statusNames(strings.TrimRight(line, "\r"))
		if !ok {
			return ""
		}
		for _, name := range names {
			stamp(filepath.Join(dir, filepath.FromSlash(name)))
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// statusNames is the file names a line of git status --porcelain=v2 gives,
// and false for a name it cannot read.
func statusNames(line string) ([]string, bool) {
	fields := map[string]int{"1": 9, "2": 10, "u": 11, "?": 2}
	kind, _, _ := strings.Cut(line, " ")
	n, ok := fields[kind]
	if !ok {
		return nil, true // a header, or nothing
	}
	parts := strings.SplitN(line, " ", n)
	if len(parts) != n {
		return nil, false
	}
	var names []string
	for _, name := range strings.Split(parts[n-1], "\t") {
		// A name git quoted, for a character it would not print as it is.
		if strings.HasPrefix(name, `"`) {
			unquoted, err := strconv.Unquote(name)
			if err != nil {
				return nil, false
			}
			name = unquoted
		}
		names = append(names, name)
	}
	return names, true
}

// operationBranch names the branch a rebase or a bisect in progress will return
// to, and which of the two it is.
//
// Both are done on a detached HEAD, so a checkout in the middle of one reports
// no branch at all: an agent that stopped on a conflict, or that is halving
// its way to a bad commit, shows in its pane header and in the review panel as
// "detached". That is true of HEAD and useless to the person looking at it,
// who has not stopped thinking of it as their branch. git keeps the name it
// will go back to in the state directory, and reads it back for its own
// "rebasing topic" and "bisecting".
//
// This costs an extra call, so it is only made for a checkout that has already
// said it is detached, which is rare and stays that way for as long as the
// operation does.
func operationBranch(ctx context.Context, dir string) (branch, operation string) {
	out, err := runUntil(ctx, dir, "rev-parse", "--git-dir")
	if err != nil {
		return "", ""
	}
	base := strings.TrimSpace(out)
	if base == "" {
		return "", ""
	}
	// rev-parse answers relative to the directory it was asked from.
	if !filepath.IsAbs(base) {
		base = filepath.Join(dir, base)
	}
	// rebase-merge belongs to the default backend; rebase-apply to `--apply`
	// and to git old enough to have had no other.
	for _, state := range []string{"rebase-merge", "rebase-apply"} {
		data, err := os.ReadFile(filepath.Join(base, state, "head-name"))
		if err != nil {
			continue
		}
		// Only a branch's own ref: a rebase started from a detached HEAD
		// writes the words "detached HEAD" here, which were shown as the
		// branch's name and offered as the base for a new worktree. git then
		// refused that base as no reference at all. That rebase is still a
		// rebase, with no branch to go back to.
		if ref := strings.TrimSpace(string(data)); strings.HasPrefix(ref, "refs/heads/") {
			return strings.TrimPrefix(ref, "refs/heads/"), "rebasing"
		}
		return "", "rebasing"
	}
	// A bisect writes down where it started: a branch's name, or a commit
	// id when it was started from a detached HEAD, which is no branch.
	if data, err := os.ReadFile(filepath.Join(base, "BISECT_START")); err == nil {
		if start := strings.TrimSpace(string(data)); start != "" && !isCommitID(start) {
			return strings.TrimPrefix(start, "refs/heads/"), "bisecting"
		}
	}
	return "", ""
}

// isCommitID reports whether s is a full commit id rather than a name.
func isCommitID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	return strings.Trim(s, "0123456789abcdef") == ""
}

// submoduleWork names the submodules (among paths, or all of them when none
// are given) with work inside them that is not committed there: files changed
// or new in the submodule's own working tree, while it still points at the
// commit this repository records. That work belongs to the submodule's
// repository, and nothing done in this one can commit it.
//
// porcelain v2 says so in an entry's third field, which for a submodule is
// "S" and three flags: its commit changed, it has changes, it has new files.
//
// -z, so a name comes back as it is: without it git quotes and escapes any
// name that is not plain ASCII, and a commit refused for work inside the
// submodule "süb" said the work was inside "s\303\274b".
func submoduleWork(dir string, paths ...string) []string {
	// It does look inside the submodules, and that runs their configuration (see
	// statusWithin), so it is not done while this repository's names a program.
	if UnsafeReadConfig(context.Background(), dir) != nil || submoduleConfigUnsafe(dir, paths) {
		return nil
	}
	args := []string{"status", "--porcelain=v2", "--ignore-submodules=none", "-z"}
	if len(paths) > 0 {
		args = append(args, "--")
		for _, p := range paths {
			args = append(args, pathspec(p))
		}
	}
	out, err := run(dir, args...)
	if err != nil {
		return nil
	}
	var names []string
	records := strings.Split(out, "\x00")
	for i := 0; i < len(records); i++ {
		f := strings.SplitN(records[i], " ", 9)
		if len(f) > 0 && f[0] == "2" {
			i++ // a rename's old name follows as a record of its own
			continue
		}
		if len(f) < 9 || f[0] != "1" || len(f[2]) != 4 {
			continue
		}
		if sub := f[2]; sub[0] == 'S' && sub[1] == '.' && (sub[2] == 'M' || sub[3] == 'U') {
			names = append(names, f[8])
		}
	}
	return names
}

// submoduleConfigUnsafe says whether a submodule among paths (or any, when none are
// given) has its own configuration naming a program that comparing its working tree
// would run, or whether the submodules cannot be listed. The superproject's check does
// not see a submodule's own configuration, .git/modules/<name>/config, and a status
// that looks inside submodules goes on into theirs, so each initialised submodule is
// searched in turn, to a depth of maxSubmoduleDepth; deeper is refused.
func submoduleConfigUnsafe(dir string, paths []string) bool {
	return submodulesUnsafe(dir, nil, paths, 0)
}

const maxSubmoduleDepth = 4

// submodulesUnsafe is submoduleConfigUnsafe for the index env names (nil for
// the checkout's own), at depth levels down. A submodule's own submodules are
// listed from its own index.
func submodulesUnsafe(dir string, env, paths []string, depth int) bool {
	args := []string{"ls-files", "--stage", "-z"}
	if len(paths) > 0 {
		args = append(args, "--")
		for _, p := range paths {
			args = append(args, pathspec(p))
		}
	}
	var out bytes.Buffer
	if _, err := runToEnv(context.Background(), commandTimeout, dir, env, nil, &out, args...); err != nil {
		return true
	}
	for _, path := range gitlinks(out.String()) {
		if submoduleUnsafe(dir, path, depth) {
			return true
		}
	}
	return false
}

// submoduleUnsafe says whether the submodule at path in dir, depth levels down,
// is initialised and has configuration, its own or a submodule's, that would
// run a program.
func submoduleUnsafe(dir, path string, depth int) bool {
	sub := filepath.Join(dir, filepath.FromSlash(path))
	if _, err := os.Stat(filepath.Join(sub, ".git")); err != nil {
		return false // not initialised: nothing to run
	}
	return depth >= maxSubmoduleDepth || UnsafeReadConfig(context.Background(), sub) != nil || submodulesUnsafe(sub, nil, nil, depth+1)
}

// gitlinks are the paths of the submodule entries (mode 160000) in the output
// of git ls-files --stage -z.
func gitlinks(lsFiles string) []string {
	var paths []string
	for _, rec := range strings.Split(lsFiles, "\x00") {
		if mode, rest, ok := strings.Cut(rec, " "); ok && mode == "160000" {
			if _, p, ok := strings.Cut(rest, "\t"); ok {
				paths = append(paths, p)
			}
		}
	}
	return paths
}

// Branch is a local branch and where it is checked out.
type Branch struct {
	Name      string
	Current   bool
	CheckedIn string // path of the worktree that has it checked out, if any
}

// Branches lists local branches, most recently used first, so the worktree
// picker can offer them without the user typing a name.
//
// The name is the ref with "refs/heads/" taken off, not refname:short, which
// shortens to the least that is unambiguous: a branch sharing its name with a
// tag came back as "heads/v1.2", and the panel's button for it made a new
// branch of that name instead of checking the real one out.
func Branches(dir string) ([]Branch, error) {
	out, err := run(dir, "for-each-ref",
		"--sort=-committerdate",
		"--format=%(refname:lstrip=2)%09%(HEAD)%09%(worktreepath)",
		"refs/heads/")
	if err != nil {
		return nil, err
	}
	var branches []Branch
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 3 {
			continue
		}
		// worktreepath comes back with forward slashes, like every other path
		// git prints; clean it so it can be compared with a Worktree.Path.
		checkedIn := parts[2]
		if checkedIn != "" {
			// And spelled as the repository was asked about, as List spells
			// every worktree, where a link lies on the way.
			checkedIn = respeller(dir)(filepath.Clean(checkedIn))
		}
		branches = append(branches, Branch{
			Name:      parts[0],
			Current:   parts[1] == "*",
			CheckedIn: checkedIn,
		})
	}
	return branches, nil
}

// manyUpstreams is how many branches with an upstream are asked about by
// name; with more, every branch is, which keeps the command line short.
var manyUpstreams = 200

// Upstreams is the upstream of each local branch that has one, by name, as
// refname:short names it. git works out each branch's upstream on its own,
// about 0.6 ms each on Windows, even for one with none: 3 s for 5,000
// branches. So only the branches configured with one are asked about.
func Upstreams(dir string) (map[string]string, error) {
	ups := map[string]string{}
	// git config exits 1 when nothing matches: no branch has an upstream.
	conf, _ := run(dir, "config", "--get-regexp", `^branch\..*\.merge$`)
	var named []string
	for _, line := range strings.Split(conf, "\n") {
		key, _, _ := strings.Cut(strings.TrimRight(line, "\r"), " ")
		if name, ok := strings.CutPrefix(key, "branch."); ok {
			if name, ok = strings.CutSuffix(name, ".merge"); ok && name != "" {
				named = append(named, name)
			}
		}
	}
	if len(named) == 0 {
		return ups, nil
	}
	args := []string{"for-each-ref", "--format=%(refname:lstrip=2)%09%(upstream:short)"}
	if len(named) > manyUpstreams {
		args = append(args, "refs/heads/")
	} else {
		for _, name := range named {
			args = append(args, "refs/heads/"+name)
		}
	}
	out, err := run(dir, args...)
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(out, "\n") {
		if name, up, ok := strings.Cut(strings.TrimRight(line, "\r"), "\t"); ok && up != "" {
			ups[name] = up
		}
	}
	return ups, nil
}
