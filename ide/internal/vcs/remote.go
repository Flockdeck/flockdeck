package vcs

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// Fetch, Pull and Push run git to completion even when ctx ends: a push half
// reported is worse than one finished unheard. gitx gives them ten minutes.

func network(ctx context.Context, dir string, run func(string) (string, error)) (proto.GitOutput, error) {
	if _, err := repo(ctx, dir); err != nil {
		return proto.GitOutput{}, err
	}
	out, err := run(dir)
	if err != nil {
		return proto.GitOutput{}, gitFailed(err)
	}
	return proto.GitOutput{Output: out}, nil
}

// Fetch updates the remote-tracking branches.
func Fetch(ctx context.Context, dir string) (proto.GitOutput, error) {
	return network(ctx, dir, gitx.Fetch)
}

// Pull fast-forwards the branch from its upstream.
func Pull(ctx context.Context, dir string, mode proto.PullMode) (proto.PullResult, error) {
	var res proto.PullResult
	// Every pull writes files git may run a filter on; a merge or rebase also
	// starts an operation, so none may be under way.
	check := writesFiles
	if mode != "" {
		check = startsOperation
	}
	if _, err := check(ctx, dir); err != nil {
		return res, err
	}
	out, err := gitx.Pull(dir, gitx.PullMode(mode))
	switch {
	case err == nil:
		res.Output = out
		return res, nil
	case errors.Is(err, gitx.ErrDiverged):
		return res, &proto.Error{Code: proto.CodeConflict, Message: err.Error(), Detail: "diverged"}
	case mode == "":
		return res, gitFailed(err)
	}
	op, err := stopped(ctx, dir, err)
	res.Conflicts = op.Conflicts
	return res, err
}

// Push sends the branch to its remote, setting the upstream the first time.
// Where the repository's settings would send more than that branch, or send it
// elsewhere, it is refused with a conflict whose detail names the setting, until
// confirm repeats that detail.
func Push(ctx context.Context, dir string, p proto.PushParams) (proto.GitOutput, error) {
	if _, err := repo(ctx, dir); err != nil {
		return proto.GitOutput{}, err
	}
	if risk := gitx.PushSettingsRisk(dir); risk != "" && risk != p.Confirm {
		return proto.GitOutput{}, &proto.Error{Code: proto.CodeConflict, Message: "this push needs confirmation: " + risk, Detail: risk}
	}
	return network(ctx, dir, func(dir string) (string, error) {
		return gitx.Push(dir, gitx.PushOptions{Lease: p.Lease, NoUpstream: p.NoUpstream})
	})
}

// PlanPush says what a push of the checked-out branch would send and where,
// and what on the remote branch it would replace, by the remote-tracking
// branches as the last fetch left them.
func PlanPush(ctx context.Context, dir string) (proto.PushPlan, error) {
	plan := proto.PushPlan{Commits: []proto.CommitInfo{}, Replaced: []proto.CommitInfo{}}
	if _, err := repo(ctx, dir); err != nil {
		return plan, err
	}
	if plan.Branch = gitx.CurrentBranch(dir); plan.Branch == "" {
		return plan, coded(proto.CodeConflict, "check out a branch first: HEAD is detached")
	}
	head, err := resolveCommit(ctx, dir, "HEAD")
	if err != nil {
		return plan, coded(proto.CodeConflict, "nothing to push yet: commit something first")
	}
	var ok bool
	if plan.Remote, plan.Target, ok = gitx.PushTarget(dir); !ok {
		return plan, coded(proto.CodeConflict, "there is no remote to push to, or more than one and none called origin")
	}
	plan.NewBranch = gitx.UpstreamOf(dir) == ""
	remoteAt, sent := pushedBy(ctx, dir, plan.Remote, plan.Target)
	if plan.Commits, plan.More, err = commitsIn(ctx, dir, head, "--not", sent); err != nil || remoteAt == "" {
		return plan, err
	}
	if plan.Replaced, plan.MoreReplaced, err = commitsIn(ctx, dir, remoteAt, "--not", head); err != nil {
		return plan, err
	}
	if len(plan.Replaced) > 0 {
		plan.Lease = remoteAt
	}
	return plan, nil
}

// pushedBy is the commit of branch target on remote as the last fetch left
// it, "" when the remote has no such branch, and the revision whose commits
// count as on the remote: that commit, or else every branch of the remote.
func pushedBy(ctx context.Context, dir, remote, target string) (remoteAt, sent string) {
	if at, err := resolveCommit(ctx, dir, "refs/remotes/"+remote+"/"+target); err == nil {
		return at, at
	}
	return "", "--remotes=" + remote
}

// sentBy is pushedBy's revision, for a caller that needs no commit id. Every
// status of a branch with no upstream asks it, so it is read from the
// repository's files where they say, and the count takes one run of git, not
// two.
func sentBy(ctx context.Context, dir, remote, target string) string {
	ref := "refs/remotes/" + remote + "/" + target
	if has, known := gitx.HasRef(dir, ref); known {
		if has {
			return ref
		}
		return "--remotes=" + remote
	}
	_, sent := pushedBy(ctx, dir, remote, target)
	return sent
}

// newBranchAhead is, for branch, which has no upstream, how many of its
// commits a push would send, as the push plan counts them, and whether a push
// would publish it: false when there is no remote to push it to. remotes are
// the repository's, as gitx.Remotes lists them. git that gave no answer (see
// gitx.Unanswered) is an error, not nothing to send.
func newBranchAhead(ctx context.Context, dir, branch string, remotes []string) (int, bool, error) {
	remote, ok := gitx.PushRemoteOf(remotes, branch)
	if !ok {
		return 0, false, nil
	}
	out, err := gitx.ReadOnly(ctx, dir, "rev-list", "--count", "HEAD", "--not", sentBy(ctx, dir, remote, branch), "--")
	if err != nil {
		return 0, true, unanswered(err)
	}
	n, _ := strconv.Atoi(strings.TrimSpace(out))
	return n, true, nil
}

// commitsIn lists the commits revs select, newest first, at most
// MaxPushPlanCommits of them, and says whether there are more. revs are full
// ids and --not, never text from a request.
func commitsIn(ctx context.Context, dir string, revs ...string) ([]proto.CommitInfo, bool, error) {
	layout := newCommitLayout()
	args := append(append(append([]string(nil), logArgs...), layout.format(false), "-n", strconv.Itoa(proto.MaxPushPlanCommits+1)), revs...)
	out, err := gitx.ReadOnlyCapped(ctx, dir, maxLogRead, append(args, "--")...)
	if err != nil {
		return nil, false, gitFailed(err)
	}
	commits, _ := layout.parse(out, false)
	if len(commits) > proto.MaxPushPlanCommits {
		return commits[:proto.MaxPushPlanCommits], true, nil
	}
	return commits, false, nil
}

// Branches lists the local branches, most recently used first.
func Branches(ctx context.Context, dir string) (proto.BranchList, error) {
	res := proto.BranchList{Branches: []string{}}
	if _, err := repo(ctx, dir); err != nil {
		return res, err
	}
	all, err := gitx.Branches(dir)
	if err != nil {
		return res, gitFailed(err)
	}
	res.Current = currentOf(dir, all)
	for _, b := range all {
		res.Branches = append(res.Branches, b.Name)
	}
	return res, nil
}

// currentOf is the branch checked out in dir: the one the list marks, or,
// when none is marked, as for a branch with no commit yet, which the list
// leaves out, what git says HEAD names ("" when detached).
func currentOf(dir string, all []gitx.Branch) string {
	for _, b := range all {
		if b.Current {
			return b.Name
		}
	}
	return gitx.CurrentBranch(dir)
}
