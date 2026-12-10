package vcs

import (
	"context"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
)

type resolver = func(proto.CheckoutParams) (string, error)

// GitRuns keeps files as they are before git changes them, and takes what
// changes in the checkout while git runs, and just after, to be git's work.
type GitRuns interface {
	Git(dir string, rels []string) (done func())
}

// History is GitRuns that also knows which session made a commit, or "" when
// it does not.
type History interface {
	GitRuns
	CommitSession(id string) string
}

type noHistory struct{}

func (noHistory) Git(string, []string) func() { return func() {} }
func (noHistory) CommitSession(string) string { return "" }

// named is the files a method names, which it may replace.
func named(p any) []string {
	switch p := p.(type) {
	case proto.PathsParams:
		return p.Paths
	case proto.ResolveParams:
		return []string{p.Path}
	case proto.HunkParams:
		if p.Action == proto.HunkRevert {
			return []string{p.Path}
		}
	}
	return nil
}

// handle registers a method on one checkout. A method that changes the
// checkout runs to the end even if the client goes, and tells every client,
// also when it failed, since it may have got part of the way.
func handle[P, R any](srv *api.Server, resolve resolver, h GitRuns, method string, changes bool,
	checkout func(P) proto.CheckoutParams, run func(context.Context, string, P) (R, error)) {
	srv.Handle(method, api.Func(func(ctx context.Context, c *api.Conn, p P) (R, error) {
		var none R
		dir, err := resolve(checkout(p))
		if err != nil {
			return none, err
		}
		// A Watch device reads nothing inside .git.
		if c.Role() != proto.RoleOwner {
			path, read := readOf(p)
			if read > 0 {
				release, err := c.Reserve(int64(read))
				if err != nil {
					return none, err
				}
				defer release()
			}
			if files.InGit(dir, path) {
				return none, api.Errorf(proto.CodeForbidden, "this device can only watch, and cannot read inside .git")
			}
		}
		if changes {
			ctx = context.WithoutCancel(ctx)
			defer srv.Broadcast("vcs.changed", checkout(p))
			defer h.Git(dir, named(p))()
		}
		return run(ctx, dir, p)
	}))
}

// readOf is the path a read names, and the most it holds in memory, which a
// Watch device has to have room for.
func readOf(p any) (path string, read int) {
	switch p := p.(type) {
	case proto.DiffParams:
		return p.Path, maxDiffRead
	case proto.LogParams:
		return p.Path, maxLogRead
	case proto.ShowParams:
		return "", maxLogRead
	case proto.PathParams:
		return p.Path, maxBlameRead
	}
	return "", 0
}

func same(p proto.CheckoutParams) proto.CheckoutParams { return p }

func output(f func(context.Context, string) (proto.GitOutput, error)) func(context.Context, string, proto.CheckoutParams) (proto.GitOutput, error) {
	return func(ctx context.Context, dir string, _ proto.CheckoutParams) (proto.GitOutput, error) {
		return f(ctx, dir)
	}
}

// Register serves the vcs methods. resolve gives the folder of a project's
// checkout, and refuses one that is not the project's. h may be nil.
func Register(srv *api.Server, resolve resolver, h History) {
	if h == nil {
		h = noHistory{}
	}
	handle(srv, resolve, h, "vcs.status", false, same,
		func(ctx context.Context, dir string, p proto.CheckoutParams) (proto.StatusResult, error) {
			return Status(ctx, p.ProjectID, dir)
		})
	handle(srv, resolve, h, "vcs.diff", false, func(p proto.DiffParams) proto.CheckoutParams { return p.CheckoutParams },
		func(ctx context.Context, dir string, p proto.DiffParams) (proto.DiffResult, error) {
			if p.Commit != "" {
				return CommitDiff(ctx, dir, p.Commit, p.Path)
			}
			switch {
			case p.Staged && p.Unstaged:
				return proto.DiffResult{}, coded(proto.CodeInvalid, "a diff is staged or unstaged, not both")
			case p.Staged:
				return Diff(ctx, dir, p.Path, Staged)
			case p.Unstaged:
				return Diff(ctx, dir, p.Path, Unstaged)
			}
			return Diff(ctx, dir, p.Path, SinceCommit)
		})
	handle(srv, resolve, h, "vcs.log", false, func(p proto.LogParams) proto.CheckoutParams { return p.CheckoutParams },
		func(ctx context.Context, dir string, p proto.LogParams) (proto.LogResult, error) {
			res, err := Log(ctx, dir, p)
			for i := range res.Commits {
				res.Commits[i].Session = h.CommitSession(res.Commits[i].ID)
			}
			return res, err
		})
	handle(srv, resolve, h, "vcs.blame", false, func(p proto.PathParams) proto.CheckoutParams { return p.CheckoutParams },
		func(ctx context.Context, dir string, p proto.PathParams) (proto.BlameResult, error) {
			return Blame(ctx, dir, p.Path)
		})
	handle(srv, resolve, h, "vcs.show", false, func(p proto.ShowParams) proto.CheckoutParams { return p.CheckoutParams },
		func(ctx context.Context, dir string, p proto.ShowParams) (proto.CommitDetail, error) {
			res, err := Show(ctx, dir, p.Commit)
			res.Session = h.CommitSession(res.ID)
			return res, err
		})
	paths := func(p proto.PathsParams) proto.CheckoutParams { return p.CheckoutParams }
	handle(srv, resolve, h, "vcs.stage", true, paths,
		func(ctx context.Context, dir string, p proto.PathsParams) (proto.Empty, error) {
			return proto.Empty{}, Stage(ctx, dir, p.Paths)
		})
	handle(srv, resolve, h, "vcs.hunk", true, func(p proto.HunkParams) proto.CheckoutParams { return p.CheckoutParams },
		func(ctx context.Context, dir string, p proto.HunkParams) (proto.Empty, error) {
			return proto.Empty{}, ApplyHunk(ctx, dir, p)
		})
	handle(srv, resolve, h, "vcs.revert", true, paths,
		func(ctx context.Context, dir string, p proto.PathsParams) (proto.Empty, error) {
			return proto.Empty{}, Revert(ctx, dir, p.Paths)
		})
	handle(srv, resolve, h, "vcs.unstage", true, paths,
		func(ctx context.Context, dir string, p proto.PathsParams) (proto.Empty, error) {
			return proto.Empty{}, Unstage(ctx, dir, p.Paths)
		})
	handle(srv, resolve, h, "vcs.commit", true, func(p proto.CommitParams) proto.CheckoutParams { return p.CheckoutParams },
		func(ctx context.Context, dir string, p proto.CommitParams) (proto.CommitResult, error) {
			return Commit(ctx, dir, p.Paths, p.Message, p.ExpectedHead)
		})
	handle(srv, resolve, h, "vcs.fetch", true, same, output(Fetch))
	handle(srv, resolve, h, "vcs.pull", true, same, output(Pull))
	handle(srv, resolve, h, "vcs.push", true, func(p proto.PushParams) proto.CheckoutParams { return p.CheckoutParams },
		func(ctx context.Context, dir string, p proto.PushParams) (proto.GitOutput, error) {
			return Push(ctx, dir, p.Confirm)
		})
	handle(srv, resolve, h, "vcs.conflicts", false, same,
		func(ctx context.Context, dir string, _ proto.CheckoutParams) (proto.ConflictList, error) {
			return Conflicts(ctx, dir)
		})
	handle(srv, resolve, h, "vcs.resolve", true, func(p proto.ResolveParams) proto.CheckoutParams { return p.CheckoutParams },
		func(ctx context.Context, dir string, p proto.ResolveParams) (proto.Empty, error) {
			return proto.Empty{}, Resolve(ctx, dir, p.Path, p.Take)
		})
	handle(srv, resolve, h, "vcs.mergeAbort", true, same,
		func(ctx context.Context, dir string, _ proto.CheckoutParams) (proto.Empty, error) {
			return proto.Empty{}, AbortMerge(ctx, dir)
		})
	handle(srv, resolve, h, "vcs.branches", false,
		func(p proto.ProjectParams) proto.CheckoutParams { return proto.CheckoutParams{ProjectID: p.ProjectID} },
		func(ctx context.Context, dir string, _ proto.ProjectParams) (proto.BranchList, error) {
			return Branches(ctx, dir)
		})
}
