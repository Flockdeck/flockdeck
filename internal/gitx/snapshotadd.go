package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jmwri/flockdeck/internal/diskfile"
)

// beforeAdd is called between listing the untracked repositories and staging, so
// that a test can change the tree in that gap.
var beforeAdd = func() {}

// realGitlinks lists the gitlinks (mode 160000) the checkout's own index holds,
// reading it and not writing it; any failure is an empty answer, which only means
// they are not kept.
func realGitlinks(ctx context.Context, dir string, env []string) map[string]bool {
	real, err := runEnvOut(ctx, dir, nil, "rev-parse", "--git-path", "index")
	if err != nil {
		return nil
	}
	if !filepath.IsAbs(real) {
		real = filepath.Join(dir, real)
	}
	var out bytes.Buffer
	realEnv := append(append([]string{}, env...), "GIT_INDEX_FILE="+real)
	if _, err := runToEnv(ctx, commandTimeout, dir, realEnv, nil, &out, "ls-files", "-s", "-z"); err != nil {
		return nil
	}
	links := map[string]bool{}
	for _, p := range gitlinks(out.String()) {
		links[p] = true
	}
	return links
}

// listWork lists what differs from the scratch index in the working tree: the
// files that are modified (or gone) and those that are untracked, and an
// untracked nested repository as one entry ending in a slash.
//
// It asks git status, not ls-files --modified, which on Windows looks at each
// file in turn: 22 s for a checkout of 100,000 files, where status, which
// looks at them in parallel, took 0.4 s. A submodule counts as modified only
// when its commit moved, as ls-files judged it.
func listWork(ctx context.Context, dir string, env []string) ([]string, error) {
	var listed bytes.Buffer
	if _, err := runToEnv(ctx, commandTimeout, dir, env, nil, &listed, "--no-optional-locks", "status", "--porcelain=v2", "-z", "--untracked-files=all", "--ignore-submodules=dirty", "--no-renames"); err != nil {
		return nil, err
	}
	return workPaths(listed.String()), nil
}

// workPaths is the paths of git status --porcelain=v2 -z whose working tree
// differs from the index: changed, gone, unmerged or untracked. What differs
// only between the index and HEAD is not the working tree's.
func workPaths(status string) []string {
	var paths []string
	for _, rec := range strings.Split(status, "\x00") {
		kind, rest, _ := strings.Cut(rec, " ")
		switch kind {
		case "?":
			paths = append(paths, rest)
		case "1", "u":
			// XY sub mH mI mW hH hI path; "u" has a mode and a hash more.
			n := 8
			if kind == "u" {
				n = 10
			}
			fields := strings.SplitN(rest, " ", n)
			if len(fields) == n && (kind == "u" || fields[0][1] != '.') {
				paths = append(paths, fields[n-1])
			}
		}
	}
	return paths
}

// ErrTooBig is what Snapshot returns for a checkout whose untracked and modified
// files are too large to copy every refresh.
var ErrTooBig = errors.New("the changed files are too large to compare")

// checkSize adds up the sizes of the listed files, with a stat each and nothing
// read, and fails with ErrTooBig past the limits. A path that cannot be examined
// (gone since the listing), a folder and a link do not count: git add stores a
// link as its target's name.
func checkSize(dir string, listed []string, perFile, all int64) error {
	var total int64
	for _, p := range listed {
		if p == "" || strings.HasSuffix(p, "/") {
			continue
		}
		full := filepath.Join(dir, filepath.FromSlash(p))
		info, err := os.Lstat(full)
		if err != nil || !diskfile.Regular(info, full) || diskfile.OnlineOnly(info) {
			continue
		}
		if info.Size() > perFile {
			return fmt.Errorf("%w: %s is %d MB", ErrTooBig, p, info.Size()>>20)
		}
		if total += info.Size(); total > all {
			return fmt.Errorf("%w: more than %d MB in all", ErrTooBig, all>>20)
		}
	}
	return nil
}

// reposIn picks the folders holding a repository of their own that nobody
// registered out of what listWork says: git lists an untracked nested repository
// as one entry ending in a slash. Those in keep are the checkout's own, and are
// not in the list.
func reposIn(listed []string, keep map[string]bool) []string {
	var nested []string
	for _, p := range listed {
		if strings.HasSuffix(p, "/") && !keep[strings.TrimSuffix(p, "/")] {
			nested = append(nested, strings.TrimSuffix(p, "/"))
		}
	}
	return nested
}

// addAll stages everything in the scratch index, and fails on any error git makes.
//
// A folder holding a repository of its own that nobody registered cannot be
// staged: with commits git adds it as a gitlink, which is no change of this
// checkout's to share, and with none git refuses the whole add and stages nothing,
// exit 128. Such folders are found first (see reposIn) and left out of what
// is staged by pathspec, except the ones in keep, which the checkout's own index
// holds. What is staged is then staged with no allowance for errors: a file git
// cannot read, or a path it cannot add, makes the snapshot fail, and the radar
// treats the checkout as not read this time.
//
// Nothing here reads what git says, which is in the user's language and changes
// between versions, and long before the part that matters when the user's
// configuration has git warn about every file (core.autocrlf does). A repository
// that appears between the listing and the add is met by what the tree says:
//
//   - If git refuses the add, the folders are listed again. If there are more than
//     the first time the add is made once more with them left out; if not, the
//     failure stands, with what git said, warnings left out.
//   - If git adds it as a gitlink, the gitlinks the add made are looked for (see
//     dropLateRepos) and the ones the checkout does not itself hold are taken out.
//
// dir is the checkout's top level.
func addAll(ctx context.Context, dir string, env []string, keep map[string]bool) error {
	listed, err := listWork(ctx, dir, env)
	if err != nil {
		return err
	}
	if err := checkSize(dir, listed, maxSnapshotFileBytes, maxSnapshotBytes); err != nil {
		return err
	}
	nested := reposIn(listed, keep)
	// A file whose contents are online only would be downloaded to be added.
	away := onlineOnly(dir, listed)
	for attempt := 0; ; attempt++ {
		beforeAdd()
		var err error
		if excluded := append(slices.Clip(nested), away...); len(excluded) == 0 {
			_, err = runToEnv(ctx, commandTimeout, dir, env, nil, &bytes.Buffer{}, "add", "-A")
		} else {
			// The pathspecs go on stdin, so that any number of them fit.
			var specs bytes.Buffer
			specs.WriteString(".\x00")
			for _, p := range excluded {
				specs.WriteString(":(exclude,literal)" + p + "\x00")
			}
			_, err = runToEnv(ctx, commandTimeout, dir, env, strings.NewReader(specs.String()), &bytes.Buffer{},
				"add", "-A", "--pathspec-from-file=-", "--pathspec-file-nul")
		}
		if err == nil {
			break
		}
		if attempt == 0 && ctx.Err() == nil {
			if again, lerr := listWork(ctx, dir, env); lerr == nil && grew(reposIn(again, keep), nested) {
				nested = reposIn(again, keep)
				continue
			}
		}
		return withoutWarnings(err)
	}
	return dropLateRepos(ctx, dir, env, keep)
}

// withoutWarnings is a failed git command's error with what git said in full, minus
// its warnings. A command that warned of every file before it failed (core.autocrlf
// does) had its own reason cut off by the five lines an error keeps.
func withoutWarnings(err error) error {
	var ce *commandError
	if !errors.As(err, &ce) || ce.full == "" {
		return err
	}
	var keep []string
	for _, l := range strings.Split(ce.full, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "warning:") {
			keep = append(keep, l)
		}
	}
	if len(keep) == 0 {
		return err
	}
	return &commandError{msg: "git add: " + firstLines(withoutHints(strings.Join(keep, "\n")), 5), err: ce.err, full: ce.full}
}

// grew says whether now has a folder that before does not.
func grew(now, before []string) bool {
	had := make(map[string]bool, len(before))
	for _, p := range before {
		had[p] = true
	}
	for _, p := range now {
		if !had[p] {
			return true
		}
	}
	return false
}

// dropLateRepos takes out of the scratch index the gitlinks that git add made of
// repositories that appeared after they were listed. They are the gitlinks new
// against HEAD that the checkout's own index does not hold (which are a repository
// staged on purpose, and kept) and that are not in keep. With none new, which is
// nearly always, it is one git process that prints nothing. Its cost grows with the
// number of new files. Listing the whole index instead was measured, on one machine
// with 20,000 new files, at about two thirds of this (this is about 1.5 times the cost
// of ls-files -s), but that needs HEAD's tree to tell the new ones, so it is not used.
func dropLateRepos(ctx context.Context, dir string, env []string, keep map[string]bool) error {
	var added bytes.Buffer
	if _, err := runToEnv(ctx, commandTimeout, dir, env, nil, &added, "diff-index", "--cached", "--raw", "-z", "--no-renames", "--diff-filter=A", "HEAD"); err != nil {
		return err
	}
	var links []string
	toks := strings.Split(added.String(), "\x00")
	for i := 0; i+1 < len(toks); i++ {
		if !strings.HasPrefix(toks[i], ":") {
			continue
		}
		f := strings.Fields(toks[i]) // :oldmode newmode oldsha newsha status
		if len(f) >= 2 && f[1] == "160000" && !keep[toks[i+1]] {
			links = append(links, toks[i+1])
		}
		i++
	}
	if len(links) == 0 {
		return nil
	}
	// Those the checkout holds itself are its own. If its index cannot be read the
	// answer is not known, and the snapshot is not made.
	own := map[string]bool{}
	real, err := runEnvOut(ctx, dir, nil, "rev-parse", "--git-path", "index")
	if err != nil {
		return err
	}
	if !filepath.IsAbs(real) {
		real = filepath.Join(dir, real)
	}
	args := []string{"ls-files", "-s", "-z", "--"}
	for _, p := range links {
		args = append(args, ":(literal)"+p)
	}
	var out bytes.Buffer
	realEnv := append(append([]string{}, env...), "GIT_INDEX_FILE="+real)
	if _, err := runToEnv(ctx, commandTimeout, dir, realEnv, nil, &out, args...); err != nil {
		return err
	}
	for _, rec := range strings.Split(out.String(), "\x00") {
		if mode, rest, ok := strings.Cut(rec, " "); ok && mode == "160000" {
			if _, p, ok := strings.Cut(rest, "\t"); ok {
				own[p] = true
			}
		}
	}
	var gone bytes.Buffer
	for _, p := range links {
		if !own[p] {
			gone.WriteString(p + "\x00")
		}
	}
	if gone.Len() == 0 {
		return nil
	}
	_, err = runToEnv(ctx, commandTimeout, dir, env, strings.NewReader(gone.String()), &bytes.Buffer{},
		"update-index", "--force-remove", "-z", "--stdin")
	return err
}

// onlineOnly is the listed files whose contents a cloud provider keeps online
// only, which reading them, as git add does, would download.
func onlineOnly(dir string, listed []string) []string {
	var away []string
	for _, p := range listed {
		if p == "" || strings.HasSuffix(p, "/") {
			continue
		}
		if fi, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(p))); err == nil && diskfile.OnlineOnly(fi) {
			away = append(away, p)
		}
	}
	return away
}
