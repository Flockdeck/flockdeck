package vcs

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

type resolver = func(proto.CheckoutParams) (string, error)

// canonical is c with its repository named as resolve finds it on disk: the
// repository's folder relative to the project folder. Where case is ignored
// a client may send "API" for api, and what the host echoes names api.
func canonical(resolve resolver, c proto.CheckoutParams) proto.CheckoutParams {
	if c.Repo == "" {
		return c
	}
	top, err := resolve(proto.CheckoutParams{ProjectID: c.ProjectID})
	if err != nil {
		return c
	}
	dir, err := resolve(proto.CheckoutParams{ProjectID: c.ProjectID, Repo: c.Repo})
	if err != nil {
		return c
	}
	if rel, err := filepath.Rel(top, dir); err == nil && filepath.IsLocal(rel) {
		c.Repo = filepath.ToSlash(rel)
	}
	return c
}

// Main is the main working tree of the repository that from, the folder p
// names, belongs to: the checkout its branches merge into. In a project that
// is one repository, that is the project folder, even when the folder is
// inside its repository's checkout rather than its top.
func Main(resolve resolver, p proto.CheckoutParams, from string) (string, error) {
	repo, err := resolve(proto.CheckoutParams{ProjectID: p.ProjectID, Repo: p.Repo})
	common, cerr := gitx.CommonDir(from)
	if err != nil || cerr != nil || filepath.Base(common) != ".git" || within(filepath.Dir(common), repo) {
		return repo, err
	}
	return resolve(proto.CheckoutParams{ProjectID: p.ProjectID, Repo: p.Repo, Checkout: filepath.Dir(common)})
}

// within says whether dir is top or a folder inside it. top has its links
// resolved, as gitx.CommonDir gives it.
func within(top, dir string) bool {
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	return files.InDir(top, dir)
}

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

// GitRun tells h that git runs on the checkout at dir of project projectID,
// naming rels of it, and returns what h gives to call once git ends. In a
// project folder of repositories the editor and the file watcher keep a
// repository's files under the project folder, as api/main.go, so git's work
// in a repository's own folder is told as the project folder's. A worktree
// is a checkout of its own.
func GitRun(h GitRuns, resolve resolver, projectID, dir string, rels []string) (done func()) {
	root, err := resolve(proto.CheckoutParams{ProjectID: projectID})
	if err != nil || root == dir {
		return h.Git(dir, rels)
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil || !filepath.IsLocal(rel) {
		return h.Git(dir, rels)
	}
	repo := filepath.ToSlash(rel)
	if at, err := files.RepoDir(root, repo); err != nil || at != dir {
		return h.Git(dir, rels)
	}
	under := make([]string, len(rels))
	for i, r := range rels {
		under[i] = repo + "/" + r
	}
	return h.Git(root, under)
}

// touches says which files of the checkout at dir a method may write over, so
// that they are kept first. A method without one only reads.
type touches[P any] func(ctx context.Context, dir string, p P) []string

// byName is the touches of a method that names the files it replaces.
func byName[P any](_ context.Context, _ string, p P) []string { return named(p) }

// none is the touches of a method that writes no file of the checkout's, but
// changes what git says of it.
func none[P any](context.Context, string, P) []string { return nil }

// changed is the touches of a method that may write over any changed file.
func changed[P any](ctx context.Context, dir string, _ P) []string { return Touched(ctx, dir) }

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
	case proto.UndoHunkParams:
		return []string{p.Path}
	}
	return nil
}

// handle registers a method on one checkout. A method that changes the
// checkout runs to the end even if the client goes, and tells every client,
// also when it failed, since it may have got part of the way.
func handle[P, R any](srv *api.Server, resolve resolver, h GitRuns, method string, touched touches[P],
	checkout func(P) proto.CheckoutParams, run func(context.Context, string, P) (R, error)) {
	srv.Handle(method, api.Func(func(ctx context.Context, c *api.Conn, p P) (R, error) {
		var none R
		dir, err := resolve(checkout(p))
		if err != nil {
			return none, err
		}
		release, err := watchRead(c, dir, p)
		if err != nil {
			return none, err
		}
		defer release()
		if touched != nil {
			ctx = context.WithoutCancel(ctx)
			defer srv.Broadcast("vcs.changed", canonical(resolve, checkout(p)))
			defer GitRun(h, resolve, checkout(p).ProjectID, dir, touched(ctx, dir, p))()
		}
		res, err := run(ctx, dir, p)
		if c.Role() != proto.RoleOwner {
			res = forWatch(res)
		}
		return res, err
	}))
}

// watchTop refuses a Watch device a path from the top of the repository that
// is outside the checkout: the project is the folder the user opened, though
// its repository may hold more. It returns p with the path from the checkout,
// for watchRead's check.
func watchTop(ctx context.Context, c *api.Conn, dir string, p proto.FileAtParams) (proto.FileAtParams, error) {
	if !p.Top || c.Role() == proto.RoleOwner {
		return p, nil
	}
	if err := checkPath(p.Path); err != nil {
		return p, err
	}
	prefix, err := repo(ctx, dir)
	if err != nil {
		return p, err
	}
	rel, inside := strings.CutPrefix(p.Path, prefix)
	if !inside {
		return p, api.WatchOnly("this device can only watch, and reads no file outside the project")
	}
	p.Path = rel
	return p, nil
}

// watchRead holds room for what a Watch device's read keeps in memory, and
// refuses one inside .git. An Owner's read is not limited here.
func watchRead(c *api.Conn, dir string, p any) (release func(), err error) {
	release = func() {}
	if c.Role() == proto.RoleOwner {
		return release, nil
	}
	paths, read := readOf(p)
	if read > 0 {
		if release, err = c.Reserve(int64(read)); err != nil {
			return nil, err
		}
	}
	for _, path := range paths {
		if files.InGit(dir, path) {
			release()
			return nil, api.WatchOnly("this device can only watch, and cannot read inside .git")
		}
	}
	return release, nil
}

// readOf is the paths a read names, and the most it holds in memory, which a
// Watch device has to have room for.
func readOf(p any) (paths []string, read int) {
	switch p := p.(type) {
	case proto.DiffParams:
		return []string{p.Path}, maxDiffRead
	case proto.LogParams:
		return []string{p.Path}, maxLogRead
	case proto.ShowParams, proto.WorktreeDiffParams:
		return nil, maxLogRead
	case proto.CompareBranchesParams:
		return nil, 2 * maxLogRead
	case proto.PathParams:
		return []string{p.Path}, maxBlameRead
	case proto.PathsParams:
		return p.Paths, maxDiffRead
	case proto.LineLogParams:
		return []string{p.Path}, maxLineLogRead
	case proto.FileAtParams:
		return []string{p.Path}, proto.MaxFileSize
	}
	return nil, 0
}

// target is the checkout of a request whose params embed CheckoutParams.
func target[P interface{ Target() proto.CheckoutParams }](p P) proto.CheckoutParams {
	return p.Target()
}

// forWatch takes out of an answer what a Watch device is not told: which
// operation is under way, beyond a merge, which it was always told of.
func forWatch[R any](res R) R {
	if st, ok := any(res).(proto.StatusResult); ok {
		if st.Operation != proto.OperationMerge {
			st.MergeMessage = ""
		}
		st.Operation, st.Progress, st.StaleLock = "", nil, false
		return any(st).(R)
	}
	return res
}

func output(f func(context.Context, string) (proto.GitOutput, error)) func(context.Context, string, proto.CheckoutParams) (proto.GitOutput, error) {
	return func(ctx context.Context, dir string, _ proto.CheckoutParams) (proto.GitOutput, error) {
		return f(ctx, dir)
	}
}

// PullModes gives the pull mode a project keeps, for a pull that names none.
type PullModes interface {
	PullMode(projectID string) proto.PullMode
}

type noPullModes struct{}

func (noPullModes) PullMode(string) proto.PullMode { return "" }

// Audit writes an action to the host's audit log.
type Audit func(ctx context.Context, action, target string)

// Register serves the vcs methods. resolve gives the folder of a project's
// checkout, and refuses one that is not the project's. record writes to the
// audit log what cannot be undone from the window. h, modes and record may be
// nil.
func Register(srv *api.Server, resolve resolver, h History, modes PullModes, record Audit) {
	if record == nil {
		record = func(context.Context, string, string) {}
	}
	if h == nil {
		h = noHistory{}
	}
	if modes == nil {
		modes = noPullModes{}
	}
	handle(srv, resolve, h, "vcs.status", nil, target[proto.CheckoutParams],
		func(ctx context.Context, dir string, p proto.CheckoutParams) (proto.StatusResult, error) {
			return Status(ctx, p.ProjectID, dir)
		})
	handle(srv, resolve, h, "vcs.diff", nil, target[proto.DiffParams],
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
	handle(srv, resolve, h, "vcs.worktreeDiff", nil, target[proto.WorktreeDiffParams],
		func(ctx context.Context, dir string, p proto.WorktreeDiffParams) (proto.WorktreeDiff, error) {
			if p.From != "" {
				return CommitsDiff(ctx, dir, p.From, p.Ref)
			}
			return WorktreeDiff(ctx, dir, p.Ref)
		})
	handle(srv, resolve, h, "vcs.patch", nil, target[proto.PathsParams],
		func(ctx context.Context, dir string, p proto.PathsParams) (proto.DiffResult, error) {
			return Patch(ctx, dir, p.Paths)
		})
	handle(srv, resolve, h, "vcs.applyPatch",
		// Only paths that passed every check are read into local history.
		func(ctx context.Context, dir string, p proto.ApplyPatchParams) []string {
			paths, err := patchFiles(ctx, dir, p.Patch)
			if err != nil || p.Check {
				return nil
			}
			return paths
		},
		target[proto.ApplyPatchParams],
		func(ctx context.Context, dir string, p proto.ApplyPatchParams) (proto.ApplyPatchResult, error) {
			return ApplyPatch(ctx, dir, p.Patch, p.Check)
		})
	handle(srv, resolve, h, "vcs.log", nil, target[proto.LogParams],
		func(ctx context.Context, dir string, p proto.LogParams) (proto.LogResult, error) {
			res, err := Log(ctx, dir, p)
			for i := range res.Commits {
				res.Commits[i].Session = h.CommitSession(res.Commits[i].ID)
			}
			return res, err
		})
	srv.Handle("vcs.branchSummary", api.Func(func(ctx context.Context, c *api.Conn, p proto.CheckoutParams) (proto.BranchSummary, error) {
		from, err := resolve(p)
		if err != nil {
			return proto.BranchSummary{}, err
		}
		into, err := Main(resolve, p, from)
		if err != nil {
			return proto.BranchSummary{}, err
		}
		// A Watch device has room for the log and the file list it reads.
		if c.Role() != proto.RoleOwner {
			release, err := c.Reserve(2 * maxLogRead)
			if err != nil {
				return proto.BranchSummary{}, err
			}
			defer release()
		}
		s, err := BranchSummary(ctx, from, into, proto.MaxSummaryCommits)
		for i := range s.Commits {
			s.Commits[i].Session = h.CommitSession(s.Commits[i].ID)
		}
		return s, err
	}))
	handle(srv, resolve, h, "vcs.blame", nil, target[proto.PathParams],
		func(ctx context.Context, dir string, p proto.PathParams) (proto.BlameResult, error) {
			return Blame(ctx, dir, p.Path)
		})
	handle(srv, resolve, h, "vcs.lineLog", nil, target[proto.LineLogParams],
		func(ctx context.Context, dir string, p proto.LineLogParams) (proto.LineLogResult, error) {
			return LineLog(ctx, dir, p)
		})
	handle(srv, resolve, h, "vcs.compareBranches", nil, target[proto.CompareBranchesParams],
		func(ctx context.Context, dir string, p proto.CompareBranchesParams) (proto.CompareBranchesResult, error) {
			res, err := CompareBranches(ctx, dir, p.A, p.B)
			for _, side := range [][]proto.CommitInfo{res.OnlyA, res.OnlyB} {
				for i := range side {
					side[i].Session = h.CommitSession(side[i].ID)
				}
			}
			return res, err
		})
	handle(srv, resolve, h, "vcs.show", nil, target[proto.ShowParams],
		func(ctx context.Context, dir string, p proto.ShowParams) (proto.CommitDetail, error) {
			res, err := Show(ctx, dir, p.Commit)
			res.Session = h.CommitSession(res.ID)
			return res, err
		})
	// The file comes on a stream, so this one is not registered by handle.
	srv.Handle("vcs.fileAt", api.Func(func(ctx context.Context, c *api.Conn, p proto.FileAtParams) (proto.FileAtResult, error) {
		dir, err := resolve(p.CheckoutParams)
		if err != nil {
			return proto.FileAtResult{}, err
		}
		check, err := watchTop(ctx, c, dir, p)
		if err != nil {
			return proto.FileAtResult{}, err
		}
		release, err := watchRead(c, dir, check)
		if err != nil {
			return proto.FileAtResult{}, err
		}
		read := FileAt
		if p.Top {
			read = FileAtTop
		}
		res, data, err := read(ctx, dir, p.Path, p.Ref)
		release()
		if err != nil || res.Missing {
			return res, err
		}
		return res, sendFile(ctx, c, data, &res)
	}))
	handle(srv, resolve, h, "vcs.stage", byName[proto.PathsParams], target[proto.PathsParams],
		func(ctx context.Context, dir string, p proto.PathsParams) (proto.Empty, error) {
			return proto.Empty{}, Stage(ctx, dir, p.Paths)
		})
	handle(srv, resolve, h, "vcs.hunk", byName[proto.HunkParams], target[proto.HunkParams],
		func(ctx context.Context, dir string, p proto.HunkParams) (proto.Empty, error) {
			return proto.Empty{}, ApplyHunk(ctx, dir, p)
		})
	handle(srv, resolve, h, "vcs.undoHunk", byName[proto.UndoHunkParams], target[proto.UndoHunkParams],
		func(ctx context.Context, dir string, p proto.UndoHunkParams) (proto.Empty, error) {
			return proto.Empty{}, UndoHunk(ctx, dir, p)
		})
	handle(srv, resolve, h, "vcs.revert", byName[proto.PathsParams], target[proto.PathsParams],
		func(ctx context.Context, dir string, p proto.PathsParams) (proto.Empty, error) {
			return proto.Empty{}, Revert(ctx, dir, p.Paths)
		})
	handle(srv, resolve, h, "vcs.unstage", byName[proto.PathsParams], target[proto.PathsParams],
		func(ctx context.Context, dir string, p proto.PathsParams) (proto.Empty, error) {
			return proto.Empty{}, Unstage(ctx, dir, p.Paths)
		})
	handle(srv, resolve, h, "vcs.commit", byName[proto.CommitParams], target[proto.CommitParams],
		func(ctx context.Context, dir string, p proto.CommitParams) (proto.CommitResult, error) {
			if p.Staged {
				return CommitStaged(ctx, dir, p.Paths, p.Message, p.ExpectedHead, p.Amend)
			}
			if p.Amend {
				return Amend(ctx, dir, p.Paths, p.Message, p.ExpectedHead)
			}
			return Commit(ctx, dir, p.Paths, p.Message, p.ExpectedHead)
		})
	handle(srv, resolve, h, "vcs.lastCommit", nil, target[proto.CheckoutParams],
		func(ctx context.Context, dir string, _ proto.CheckoutParams) (proto.LastCommit, error) {
			return LastCommitOf(ctx, dir)
		})
	handle(srv, resolve, h, "vcs.pushPlan", nil, target[proto.CheckoutParams],
		func(ctx context.Context, dir string, _ proto.CheckoutParams) (proto.PushPlan, error) {
			return PlanPush(ctx, dir)
		})
	handle(srv, resolve, h, "vcs.init", none[proto.CheckoutParams], target[proto.CheckoutParams],
		func(ctx context.Context, dir string, _ proto.CheckoutParams) (proto.Empty, error) {
			return proto.Empty{}, Init(ctx, dir)
		})
	handle(srv, resolve, h, "vcs.unlock", none[proto.CheckoutParams], target[proto.CheckoutParams],
		func(ctx context.Context, dir string, _ proto.CheckoutParams) (proto.Empty, error) {
			return proto.Empty{}, Unlock(ctx, dir)
		})
	handle(srv, resolve, h, "vcs.fetch", byName[proto.CheckoutParams], target[proto.CheckoutParams], output(Fetch))
	handle(srv, resolve, h, "vcs.pull", byName[proto.PullParams], target[proto.PullParams],
		func(ctx context.Context, dir string, p proto.PullParams) (proto.PullResult, error) {
			mode := p.Mode
			if mode == "" {
				mode = modes.PullMode(p.ProjectID)
			}
			return Pull(ctx, dir, mode)
		})
	handle(srv, resolve, h, "vcs.push", byName[proto.PushParams], target[proto.PushParams],
		func(ctx context.Context, dir string, p proto.PushParams) (proto.GitOutput, error) {
			return Push(ctx, dir, p)
		})
	handle(srv, resolve, h, "vcs.conflicts", nil, target[proto.CheckoutParams],
		func(ctx context.Context, dir string, _ proto.CheckoutParams) (proto.ConflictList, error) {
			return Conflicts(ctx, dir)
		})
	handle(srv, resolve, h, "vcs.resolve", byName[proto.ResolveParams], target[proto.ResolveParams],
		func(ctx context.Context, dir string, p proto.ResolveParams) (proto.Empty, error) {
			return proto.Empty{}, Resolve(ctx, dir, p.Path, p.Take)
		})
	registerBranches(srv, resolve, h, record)
	handle(srv, resolve, h, "vcs.branches", nil, proto.RepoParams.Checkout,
		func(ctx context.Context, dir string, _ proto.RepoParams) (proto.BranchList, error) {
			return Branches(ctx, dir)
		})
}

// sendFile puts data on a stream for res, holding room for it until it is sent.
func sendFile(ctx context.Context, c *api.Conn, data []byte, res *proto.FileAtResult) error {
	hold, err := c.Reserve(int64(len(data)))
	if err != nil {
		return err
	}
	res.Size = int64(len(data))
	res.Stream, err = c.Stream(ctx, func(s *api.Stream) error {
		_, _ = s.Write(data)
		return nil
	}, hold)
	if err != nil {
		hold()
	}
	return err
}

// noFiles is the touches of a method that changes the repository and no file.
func noFiles[P any](context.Context, string, P) []string { return nil }

// registerBranches serves the branch, stash and operation methods. Each that
// moves the checkout keeps first the files it may write over.
func registerBranches(srv *api.Server, resolve resolver, h GitRuns, record Audit) {
	empty := func(err error) (proto.Empty, error) { return proto.Empty{}, err }
	handle(srv, resolve, h, "vcs.refs", nil, target[proto.CheckoutParams],
		func(ctx context.Context, dir string, _ proto.CheckoutParams) (proto.RefList, error) {
			return Refs(ctx, dir)
		})
	handle(srv, resolve, h, "vcs.switch",
		func(ctx context.Context, dir string, p proto.SwitchParams) []string {
			kind := "refs/heads/"
			if p.Remote {
				kind = "refs/remotes/"
			}
			return Touched(ctx, dir, "HEAD", kind+p.Branch)
		},
		target[proto.SwitchParams],
		func(ctx context.Context, dir string, p proto.SwitchParams) (proto.Empty, error) {
			return empty(Switch(ctx, dir, p.Branch, p.Remote))
		})
	handle(srv, resolve, h, "vcs.branchCreate",
		func(ctx context.Context, dir string, p proto.BranchCreateParams) []string {
			if !p.Switch || p.From == "" {
				return nil
			}
			return Touched(ctx, dir, "HEAD", p.From)
		},
		target[proto.BranchCreateParams],
		func(ctx context.Context, dir string, p proto.BranchCreateParams) (proto.Empty, error) {
			return empty(CreateBranch(ctx, dir, p.Name, p.From, p.Switch))
		})
	handle(srv, resolve, h, "vcs.branchRename", noFiles[proto.BranchRenameParams],
		target[proto.BranchRenameParams],
		func(ctx context.Context, dir string, p proto.BranchRenameParams) (proto.Empty, error) {
			return empty(RenameBranch(ctx, dir, p.Name, p.To))
		})
	handle(srv, resolve, h, "vcs.branchDelete", noFiles[proto.BranchDeleteParams],
		target[proto.BranchDeleteParams],
		func(ctx context.Context, dir string, p proto.BranchDeleteParams) (proto.BranchDeleted, error) {
			gone, err := DeleteBranch(ctx, dir, p.Name, p.Force)
			if err == nil {
				record(ctx, "delete branch", p.Name+" at "+gone.Commit+" in "+dir)
			}
			return gone, err
		})
	handle(srv, resolve, h, "vcs.tagCreate", noFiles[proto.TagCreateParams], target[proto.TagCreateParams],
		func(ctx context.Context, dir string, p proto.TagCreateParams) (proto.Empty, error) {
			return empty(CreateTag(ctx, dir, p))
		})
	handle(srv, resolve, h, "vcs.tagPush", noFiles[proto.TagParams], target[proto.TagParams],
		func(ctx context.Context, dir string, p proto.TagParams) (proto.GitOutput, error) {
			return PushTag(ctx, dir, p.Name)
		})
	handle(srv, resolve, h, "vcs.tagDelete", noFiles[proto.TagDeleteParams], target[proto.TagDeleteParams],
		func(ctx context.Context, dir string, p proto.TagDeleteParams) (proto.TagDeleted, error) {
			return DeleteTag(ctx, dir, p.Name, p.Remote)
		})
	handle(srv, resolve, h, "vcs.tagRestore", noFiles[proto.TagRestoreParams], target[proto.TagRestoreParams],
		func(ctx context.Context, dir string, p proto.TagRestoreParams) (proto.Empty, error) {
			return empty(RestoreTag(ctx, dir, p.Name, p.Object))
		})
	touchedBy := func(ctx context.Context, dir string, p proto.CommitsParams) []string {
		if len(p.Commits) > proto.MaxCommits {
			return nil // refused before it runs
		}
		spans := make([][]string, 0, len(p.Commits))
		for _, c := range p.Commits {
			spans = append(spans, []string{c + "^!"})
		}
		return TouchedEach(ctx, dir, spans)
	}
	handle(srv, resolve, h, "vcs.cherryPick", touchedBy, target[proto.CommitsParams],
		func(ctx context.Context, dir string, p proto.CommitsParams) (proto.OperationResult, error) {
			return CherryPick(ctx, dir, p.Commits...)
		})
	handle(srv, resolve, h, "vcs.revertCommit", touchedBy, target[proto.CommitsParams],
		func(ctx context.Context, dir string, p proto.CommitsParams) (proto.OperationResult, error) {
			return RevertCommit(ctx, dir, p.Commits...)
		})
	handle(srv, resolve, h, "vcs.rebase",
		func(ctx context.Context, dir string, p proto.RebaseParams) []string {
			return Touched(ctx, dir, p.Onto, "HEAD")
		},
		func(p proto.RebaseParams) proto.CheckoutParams { return p.CheckoutParams },
		func(ctx context.Context, dir string, p proto.RebaseParams) (proto.OperationResult, error) {
			return Rebase(ctx, dir, p)
		})
	handle(srv, resolve, h, "vcs.reset",
		func(ctx context.Context, dir string, p proto.ResetParams) []string {
			// Only a hard reset writes files: those it may drop changes to.
			if p.Mode != proto.ResetHard {
				return nil
			}
			return Touched(ctx, dir, p.Commit, "HEAD")
		},
		target[proto.ResetParams],
		func(ctx context.Context, dir string, p proto.ResetParams) (proto.Empty, error) {
			return empty(Reset(ctx, dir, p.Commit, p.Mode, p.ExpectedHead))
		})
	handle(srv, resolve, h, "vcs.resetPreview", nil, target[proto.ResetPreviewParams],
		func(ctx context.Context, dir string, p proto.ResetPreviewParams) (proto.ResetPreview, error) {
			return ResetPreview(ctx, dir, p.Commit, p.ExpectedHead)
		})
	handle(srv, resolve, h, "vcs.integrate",
		func(ctx context.Context, dir string, p proto.IntegrateParams) []string {
			if p.Rebase {
				return Touched(ctx, dir, "HEAD", "refs/heads/"+p.Branch)
			}
			return Touched(ctx, dir, "HEAD...refs/heads/"+p.Branch)
		},
		target[proto.IntegrateParams],
		func(ctx context.Context, dir string, p proto.IntegrateParams) (proto.OperationResult, error) {
			return Integrate(ctx, dir, p.Branch, p.Rebase)
		})
	handle(srv, resolve, h, "vcs.continue", changed[proto.CheckoutParams], target[proto.CheckoutParams],
		func(ctx context.Context, dir string, _ proto.CheckoutParams) (proto.OperationResult, error) {
			return Continue(ctx, dir)
		})
	handle(srv, resolve, h, "vcs.skip", changed[proto.CheckoutParams], target[proto.CheckoutParams],
		func(ctx context.Context, dir string, _ proto.CheckoutParams) (proto.OperationResult, error) {
			return Skip(ctx, dir)
		})
	handle(srv, resolve, h, "vcs.abort", changed[proto.CheckoutParams], target[proto.CheckoutParams],
		func(ctx context.Context, dir string, _ proto.CheckoutParams) (proto.Empty, error) {
			return empty(Abort(ctx, dir))
		})
	handle(srv, resolve, h, "vcs.stashes", nil, target[proto.CheckoutParams],
		func(ctx context.Context, dir string, _ proto.CheckoutParams) (proto.StashList, error) {
			return Stashes(ctx, dir)
		})
	handle(srv, resolve, h, "vcs.stash", changed[proto.StashParams],
		target[proto.StashParams],
		func(ctx context.Context, dir string, p proto.StashParams) (proto.Empty, error) {
			return empty(Stash(ctx, dir, p.Message, p.Untracked, p.Paths))
		})
	handle(srv, resolve, h, "vcs.bisect", nil, target[proto.CheckoutParams],
		func(ctx context.Context, dir string, _ proto.CheckoutParams) (proto.BisectState, error) {
			return BisectStateOf(ctx, dir)
		})
	// Each step checks out another commit, over the files changed since HEAD.
	handle(srv, resolve, h, "vcs.bisectStart", changed[proto.BisectStartParams], target[proto.BisectStartParams],
		func(ctx context.Context, dir string, p proto.BisectStartParams) (proto.BisectState, error) {
			return BisectStart(ctx, dir, p.Bad, p.Good)
		})
	handle(srv, resolve, h, "vcs.bisectMark", changed[proto.BisectMarkParams], target[proto.BisectMarkParams],
		func(ctx context.Context, dir string, p proto.BisectMarkParams) (proto.BisectState, error) {
			return BisectMarkCurrent(ctx, dir, p.Mark)
		})
	handle(srv, resolve, h, "vcs.stashBranch",
		// The checkout moves to the stash's own commit, then the stash applies.
		func(ctx context.Context, dir string, p proto.StashBranchParams) []string {
			return append(Touched(ctx, dir, "HEAD", p.ID+"^1"), Touched(ctx, dir, p.ID+"^1", p.ID)...)
		},
		target[proto.StashBranchParams],
		func(ctx context.Context, dir string, p proto.StashBranchParams) (proto.OperationResult, error) {
			return StashBranch(ctx, dir, p.ID, p.Name)
		})
	handle(srv, resolve, h, "vcs.unstash",
		func(ctx context.Context, dir string, p proto.StashIDParams) []string {
			return Touched(ctx, dir, p.ID+"^1", p.ID)
		},
		target[proto.StashIDParams],
		func(ctx context.Context, dir string, p proto.StashIDParams) (proto.OperationResult, error) {
			return Unstash(ctx, dir, p.ID, p.Keep)
		})
	handle(srv, resolve, h, "vcs.stashDrop", noFiles[proto.StashIDParams], target[proto.StashIDParams],
		func(ctx context.Context, dir string, p proto.StashIDParams) (proto.StashDropped, error) {
			return DropStash(ctx, dir, p.ID)
		})
	handle(srv, resolve, h, "vcs.stashRestore", noFiles[proto.StashRestoreParams], target[proto.StashRestoreParams],
		func(ctx context.Context, dir string, p proto.StashRestoreParams) (proto.Empty, error) {
			return empty(RestoreStash(ctx, dir, p.Commit, p.Message))
		})
}
