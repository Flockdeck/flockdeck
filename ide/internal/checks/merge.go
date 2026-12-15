package checks

// The merge gate: a branch is merged only when every check passed on the commit
// being merged.

import (
	"context"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/vcs"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Gate is why commit, of the checkout at from, may not be merged into the one
// at into, or empty. The count is the checks that passed.
func (r *Runner) Gate(ctx context.Context, projectID, from, into, commit string) (why string, passed int, err error) {
	s, err := r.Get(ctx, projectID, from)
	if err != nil {
		return "", 0, err
	}
	if s.Commit != commit {
		return "The branch has new commits; review it again.", 0, nil
	}
	runs := map[string]proto.CheckRun{}
	for _, x := range s.Runs {
		runs[x.Name] = x
	}
	for _, c := range s.Checks {
		if x, ok := runs[c.Name]; ok && !x.Running && x.Exit == 0 {
			passed++
		}
	}
	switch {
	case s.Problem != "":
		return s.Problem, passed, nil
	case s.Dirty:
		return "There are uncommitted changes.", passed, nil
	case !s.Present || len(s.Checks) == 0:
		// A branch does not get past the gate by removing it.
		if defs, hash, err := list(into); err != nil || hash != "" && (len(defs) > 0) {
			return "This branch removes the project's checks.", 0, nil
		}
		return "", 0, nil
	case !s.Allowed:
		return "The checks have not been allowed to run.", passed, nil
	}
	for _, c := range s.Checks {
		x, ok := runs[c.Name]
		switch {
		case !ok:
			return c.Name + " has not run on this commit.", passed, nil
		case x.Running:
			return c.Name + " is still running.", passed, nil
		case x.Exit != 0:
			return c.Name + " failed.", passed, nil
		}
	}
	return "", passed, nil
}

// preview is the merge preview of from into into as read reads it, after
// the gate: vcs.MergeSummary, or a preview with its diffs.
func (r *Runner) preview(ctx context.Context, projectID, from, into string, read func(ctx context.Context, from, into string) (proto.MergeState, error)) (proto.MergeState, error) {
	s, err := read(ctx, from, into)
	if err != nil {
		return s, err
	}
	why, passed, err := r.Gate(ctx, projectID, from, into, s.Commit)
	if err != nil {
		return s, err
	}
	s.Passed = passed
	if s.Blocked == "" {
		s.Blocked = why
	}
	return s, nil
}

// Merge merges, after the gate.
func (r *Runner) Merge(ctx context.Context, projectID, from, into, commit, intoCommit string, fastForward bool) (proto.MergeResult, error) {
	s, err := r.preview(ctx, projectID, from, into, vcs.MergeSummary)
	switch {
	case err != nil:
		return proto.MergeResult{}, err
	case s.Commit != commit || s.IntoCommit != intoCommit:
		return proto.MergeResult{}, api.Errorf(proto.CodeConflict, "the branch has new commits; review it again")
	case s.Blocked != "":
		return proto.MergeResult{}, api.Errorf(proto.CodeConflict, "%s", s.Blocked)
	}
	// The summary just read is the one vcs would read again.
	return vcs.MergeSummarised(ctx, s, into, commit, intoCommit, fastForward)
}

// RegisterMerge adds the merge methods. They are the Owner's, and a merge is
// written to the audit log with who confirmed it. What the merge changes in
// the project's checkout is git's in h, the local history.
func RegisterMerge(srv *api.Server, r *Runner, resolve func(proto.CheckoutParams) (string, error), record func(ctx context.Context, action, target string), h vcs.GitRuns) {
	dirs := func(p proto.CheckoutParams) (from, into string, err error) {
		if from, err = resolve(p); err != nil {
			return "", "", err
		}
		into, err = vcs.Main(resolve, p, from)
		return from, into, err
	}
	srv.Handle("vcs.mergePreview", api.Func(func(ctx context.Context, _ *api.Conn, p proto.MergePreviewParams) (proto.MergeState, error) {
		from, into, err := dirs(p.CheckoutParams)
		if err != nil {
			return proto.MergeState{}, err
		}
		read := vcs.MergePreview
		switch {
		case p.Summary:
			read = vcs.MergeSummary
		case p.IgnoreSpace:
			read = vcs.MergePreviewIgnoringSpace
		}
		return r.preview(ctx, p.ProjectID, from, into, read)
	}))
	srv.Handle("vcs.merge", api.Func(func(ctx context.Context, _ *api.Conn, p proto.MergeParams) (proto.MergeResult, error) {
		from, into, err := dirs(p.CheckoutParams)
		if err != nil {
			return proto.MergeResult{}, err
		}
		// A merge that has started runs to its end if the client goes.
		done := vcs.GitRun(h, resolve, p.ProjectID, into, nil)
		defer done()
		res, err := r.Merge(context.WithoutCancel(ctx), p.ProjectID, from, into, p.Commit, p.IntoCommit, p.FastForward)
		if err != nil {
			return res, err
		}
		record(ctx, "merge", p.Commit+" into "+into)
		// The project folder's own checkout is named by no path, as clients name it.
		changed := proto.CheckoutParams{ProjectID: p.ProjectID, Checkout: into}
		if root, err := resolve(proto.CheckoutParams{ProjectID: p.ProjectID}); err == nil && root == into {
			changed.Checkout = ""
		}
		srv.Broadcast("vcs.changed", changed)
		return res, nil
	}))
}
