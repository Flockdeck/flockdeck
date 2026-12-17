package vcs

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// Status reads the checkout's branch, its standing against the upstream and the
// paths that differ from the last commit. The letters of a Change are git's
// porcelain ones, with "." for unchanged and "??" for an untracked path.
// Callers asking for one folder at once share a run (see share).
func Status(ctx context.Context, projectID, dir string) (proto.StatusResult, error) {
	return statuses.get(ctx, projectID, dir, func(ctx context.Context) (proto.StatusResult, error) {
		start := time.Now()
		res, err := statusWith(ctx, "", dir, statusRuns)
		if err == nil {
			refresh.after(ctx, dir, time.Since(start), nil)
		}
		return res, err
	})
}

var statuses = newStatusShare()

// changeStatuses shares the reads of changesOf, which leave out what a full
// status has more, so they do not join Status's runs.
var changeStatuses = newStatusShare()

// changesOf is Status for a check that reads only the changes and the head,
// as diff, stage, commit and the others in this package do: the branch's
// standing against a remote is left out, and with it git remote and, for a
// branch with no upstream, the count. Ahead and NewBranch are then unset.
func changesOf(ctx context.Context, dir string) (proto.StatusResult, error) {
	return changeStatuses.get(ctx, "", dir, func(ctx context.Context) (proto.StatusResult, error) {
		start := time.Now()
		res, err := statusWith(ctx, "", dir, changeRuns)
		if err == nil {
			refresh.after(ctx, dir, time.Since(start), nil)
		}
		return res, err
	})
}

// statusGit is each run of git a status makes, so that a test can see which
// go together.
type statusGit struct {
	prefix func(ctx context.Context, dir string) (prefix string, answers []string, err error)
	config func(ctx context.Context, dir string) error
	status func(ctx context.Context, dir string) (string, error)
	// remotes is nil when the branch's standing against a remote is not wanted.
	remotes func(dir string) []string
}

var statusRuns = statusGit{
	// Where git keeps the marks of an operation under way is asked with the
	// prefix: one run of git rather than seven.
	prefix: func(ctx context.Context, dir string) (string, []string, error) {
		return repoAsking(ctx, dir, append(operationArgs(), lockArgs...)...)
	},
	config: gitx.UnsafeReadConfig,
	status: func(ctx context.Context, dir string) (string, error) {
		return gitx.ReadOnlyCapped(ctx, dir, maxStatus, "--no-optional-locks", "status", "--porcelain=v2", "--branch",
			"-z", "--untracked-files=all", "--ignore-submodules=dirty")
	},
	remotes: gitx.Remotes,
}

var changeRuns = statusGit{prefix: statusRuns.prefix, config: statusRuns.config, status: statusRuns.status}

func statusWith(ctx context.Context, projectID, dir string, g statusGit) (proto.StatusResult, error) {
	res := proto.StatusResult{
		Checkout: proto.Checkout{Path: filepath.Clean(dir), ProjectID: projectID},
		Changes:  []proto.Change{},
	}
	// Comparing the working tree runs whatever clean filter the repository's
	// own configuration names, so it is checked before status runs. Reading
	// it runs nothing, so it goes with the question below.
	var unsafe error
	configRead := meanwhile(func() { unsafe = g.config(ctx, dir) })
	prefix, answers, err := g.prefix(ctx, dir)
	configRead()
	if err != nil {
		return res, err
	}
	if unsafe != nil {
		return res, gitFailed(unsafe)
	}
	// A branch with no upstream is counted against the remote a push would
	// pick, which is only known after status; the remotes are read with it.
	var remotes []string
	remotesRead := func() {}
	if g.remotes != nil {
		remotesRead = meanwhile(func() { remotes = g.remotes(dir) })
	}
	defer remotesRead()
	out, err := g.status(ctx, dir)
	if errors.Is(err, gitx.ErrTooLarge) {
		return res, coded(proto.CodeTooLarge, tooManyChanges)
	}
	if err != nil {
		return res, gitFailed(err)
	}
	tracked := parseStatus(out, prefix, &res)
	if g.remotes != nil && !tracked && res.Checkout.Branch != "" && res.Head != "" {
		remotesRead()
		if res.Checkout.Ahead, res.Checkout.NewBranch, err = newBranchAhead(ctx, dir, res.Checkout.Branch, remotes); err != nil {
			return res, err
		}
	}
	// Everything that names a path, diff, stage, revert and commit included,
	// starts from this list.
	hidden := files.Shielded(dir)
	res.Changes = slices.DeleteFunc(res.Changes, func(c proto.Change) bool { return hidden(c.Path) })
	for i := range res.Changes {
		if from := res.Changes[i].From; from != "" && hidden(from) {
			res.Changes[i].From = ""
		}
	}
	if len(res.Changes) > maxChanges {
		return res, coded(proto.CodeTooLarge, tooManyChanges)
	}
	res.Checkout.Dirty = len(res.Changes) > 0
	res.Operation = operationFrom(ctx, dir, answers)
	res.Merging = res.Operation == proto.OperationMerge
	// A cherry-pick that stopped leaves its message where a merge does.
	if res.Operation == proto.OperationMerge || res.Operation == proto.OperationCherryPick || res.Operation == proto.OperationRevert {
		res.MergeMessage = mergeMessage(ctx, dir)
	}
	res.Progress = progress(ctx, dir, res.Operation)
	if lock := lockFrom(dir, answers); lock != "" {
		res.StaleLock = stale(lock)
	}
	return res, nil
}

// parseStatus reads `git status --porcelain=v2 --branch -z`, keeping the paths
// under prefix and naming them from there. It says whether the branch tracks
// one on a remote that git compared it with.
func parseStatus(out, prefix string, res *proto.StatusResult) (tracked bool) {
	records := strings.Split(out, "\x00")
	for i := 0; i < len(records); i++ {
		rec := records[i]
		if len(rec) < 2 {
			continue
		}
		var c proto.Change
		var from string
		switch rec[0] {
		case '#':
			f := strings.Fields(rec)
			switch {
			case len(f) == 3 && f[1] == "branch.oid" && f[2] != "(initial)":
				res.Head = f[2]
			case len(f) == 3 && f[1] == "branch.head" && f[2] != "(detached)":
				res.Checkout.Branch = f[2]
			case len(f) == 4 && f[1] == "branch.ab":
				tracked = true
				res.Checkout.Ahead, _ = strconv.Atoi(strings.TrimPrefix(f[2], "+"))
				res.Checkout.Behind, _ = strconv.Atoi(strings.TrimPrefix(f[3], "-"))
			}
			continue
		case '1': // 1 XY sub mH mI mW hH hI path
			f := strings.SplitN(rec, " ", 9)
			if len(f) != 9 || len(f[1]) != 2 {
				continue
			}
			c = proto.Change{Path: f[8], Index: f[1][:1], Worktree: f[1][1:]}
		case '2': // 2 XY sub mH mI mW hH hI score path, then the old path
			f := strings.SplitN(rec, " ", 10)
			if len(f) != 10 || len(f[1]) != 2 || i+1 >= len(records) {
				continue
			}
			i++
			c = proto.Change{Path: f[9], Index: f[1][:1], Worktree: f[1][1:]}
			from = records[i]
		case 'u': // u XY sub m1 m2 m3 mW h1 h2 h3 path
			f := strings.SplitN(rec, " ", 11)
			if len(f) != 11 || len(f[1]) != 2 {
				continue
			}
			c = proto.Change{Path: f[10], Index: f[1][:1], Worktree: f[1][1:], Conflict: true}
		case '?':
			c = proto.Change{Path: rec[2:], Index: "?", Worktree: "?"}
		default:
			continue
		}
		path, under := strings.CutPrefix(c.Path, prefix)
		if !under {
			continue
		}
		c.Path = path
		c.From, under = strings.CutPrefix(from, prefix)
		if !under {
			c.From = "" // moved in from outside the checkout
		}
		res.Changes = append(res.Changes, c)
	}
	return tracked
}

// find returns the change at path.
func find(changes []proto.Change, path string) (proto.Change, bool) {
	for _, c := range changes {
		if c.Path == path {
			return c, true
		}
	}
	return proto.Change{}, false
}
