// Package checks runs the commands a project lists in .flockdeck/checks.json
// and keeps what became of them against the commit they ran on. The file comes
// from the repository, so nothing in it runs until the user has allowed that
// exact content.
package checks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/id"
	"github.com/jmwri/flockdeck/ide/internal/statefile"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
	"github.com/jmwri/flockdeck/internal/guard"
	"github.com/jmwri/flockdeck/internal/proctree"
	"github.com/jmwri/flockdeck/internal/sysproc"
)

// File is where a project's checks are listed, relative to the checkout.
const File = ".flockdeck/checks.json"

const (
	maxFile   = 64 << 10
	maxChecks = 20
	maxLog    = 4 << 20
	// maxShown is the most of a log a client is sent: its end.
	maxShown = 256 << 10
	// keep is how many runs of a project are remembered, with their logs.
	keep    = 20
	timeout = 30 * time.Minute
)

// saved is checks/state.json.
type saved struct {
	// Allowed is the hash of the checks file the user allowed, by project.
	Allowed map[string]string `json:"allowed"`
	// Runs are oldest first.
	Runs []run `json:"runs"`
}

type run struct {
	proto.CheckRun
	File string `json:"file"` // hash of the checks file it came from
}

// Runner holds the allowances and the runs.
type Runner struct {
	dir       string
	broadcast func(string, any)
	log       *log.Logger
	ctx       context.Context
	stop      context.CancelFunc
	wg        sync.WaitGroup

	mu    sync.Mutex
	state saved
	busy  map[string]bool // checkouts with a run in progress

	checkout Checkout
}

// Open reads what is stored under stateDir. A run the last host left unfinished
// has failed.
func Open(stateDir string, broadcast func(string, any), logger *log.Logger) (*Runner, error) {
	if broadcast == nil {
		broadcast = func(string, any) {}
	}
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	r := &Runner{dir: filepath.Join(stateDir, "checks"), broadcast: broadcast, log: logger, busy: map[string]bool{}, checkout: Git{}}
	r.ctx, r.stop = context.WithCancel(context.Background())
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		return nil, err
	}
	if _, _, err := statefile.Recover(r.statePath(), &r.state); err != nil {
		return nil, err
	}
	if r.state.Allowed == nil {
		r.state.Allowed = map[string]string{}
	}
	for i := range r.state.Runs {
		if r.state.Runs[i].Running {
			r.state.Runs[i].Running, r.state.Runs[i].Exit = false, -1
		}
	}
	return r, nil
}

// Close ends the runs in progress and what they started.
func (r *Runner) Close() {
	r.stop()
	r.wg.Wait()
}

func (r *Runner) statePath() string { return filepath.Join(r.dir, "state.json") }

// save writes the state. The caller holds r.mu.
func (r *Runner) save() error {
	return statefile.Save(r.statePath(), r.state)
}

// list reads the checks file of a checkout. A link that leads outside the
// checkout is not followed.
func list(dir string) (defs []proto.CheckDef, hash string, err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, "", err
	}
	defer root.Close()
	f, err := root.Open(filepath.FromSlash(File))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", fmt.Errorf("%s cannot be read", File)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil || len(data) > maxFile {
		return nil, "", fmt.Errorf("%s cannot be read, or is over %d KB", File, maxFile>>10)
	}
	sum := sha256.Sum256(data)
	hash = hex.EncodeToString(sum[:])
	var body struct {
		Checks []proto.CheckDef `json:"checks"`
	}
	if err := json.Unmarshal(data, &body); err != nil {
		return nil, hash, fmt.Errorf("%s is not valid JSON: %v", File, err)
	}
	if len(body.Checks) > maxChecks {
		return nil, hash, fmt.Errorf("%s lists more than %d checks", File, maxChecks)
	}
	seen := map[string]bool{}
	for _, c := range body.Checks {
		// What the user is shown must be what runs: one line each, with
		// nothing that a screen hides.
		if !shown(c.Name, 80) || !shown(c.Command, 2000) || seen[c.Name] {
			return nil, hash, fmt.Errorf("%s: each check needs its own name and a command, each one line of visible characters", File)
		}
		seen[c.Name] = true
	}
	return body.Checks, hash, nil
}

// shown reports whether s is a line that can be read in full before it is run.
func shown(s string, max int) bool {
	return strings.TrimSpace(s) != "" && len(s) <= max && !api.Hidden(s, "")
}

// Checkout reads what a check runs on. Git is the one the host uses.
type Checkout interface {
	// Head is the commit checked out in dir and whether the folder differs
	// from it.
	Head(ctx context.Context, dir string) (commit string, dirty bool, err error)
}

// Git reads a checkout with git.
type Git struct{}

// Head runs rev-parse, status and ls-files. A file git does not ignore counts
// as a difference, tracked or not: a check could pass on it. So does a tracked
// file git was told to assume unchanged, or one it was told to skip that is
// there all the same.
func (Git) Head(ctx context.Context, dir string) (commit string, dirty bool, err error) {
	out, err := gitx.ReadOnly(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		return "", false, &proto.Error{Code: proto.CodeGit, Message: "this folder has no commit to check", Detail: gitx.ErrorOutput(err)}
	}
	// status compares the working tree, which runs what the repository's own
	// config names, and a watcher may ask: such a checkout is not read.
	if err := gitx.UnsafeReadConfig(ctx, dir); err != nil {
		return "", false, &proto.Error{Code: proto.CodeGit, Message: "this checkout is not read: " + err.Error()}
	}
	status, err := gitx.ReadOnly(ctx, dir, "status", "--porcelain", "--untracked-files=normal")
	if err != nil {
		return "", false, &proto.Error{Code: proto.CodeGit, Message: "git status failed", Detail: gitx.ErrorOutput(err)}
	}
	dirty = strings.TrimSpace(status) != ""
	if !dirty {
		// -z: without it git quotes a name outside ASCII, and the quoted
		// name is not a file there.
		files, err := gitx.ReadOnly(ctx, dir, "ls-files", "-v", "-z")
		if err != nil {
			return "", false, &proto.Error{Code: proto.CodeGit, Message: "git ls-files failed", Detail: gitx.ErrorOutput(err)}
		}
		// A lower-case tag marks an assumed-unchanged file, S one in
		// skip-worktree. A sparse checkout's skipped files are not there.
		for _, l := range strings.Split(files, "\x00") {
			skipped := strings.HasPrefix(l, "S ")
			if skipped {
				_, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(l[2:])))
				skipped = err == nil
			}
			if skipped || l != "" && l[0] >= 'a' && l[0] <= 'z' {
				dirty = true
				break
			}
		}
	}
	return strings.TrimSpace(out), dirty, nil
}

// Get is what the Review page shows: the listed checks, whether they are
// allowed, and the latest run of each on the checkout's commit.
func (r *Runner) Get(ctx context.Context, projectID, dir string) (proto.ChecksState, error) {
	s := proto.ChecksState{Checks: []proto.CheckDef{}, Runs: []proto.CheckRun{}}
	var err error
	if s.Commit, s.Dirty, err = r.checkout.Head(ctx, dir); err != nil {
		return s, err
	}
	defs, hash, err := list(dir)
	if err != nil {
		s.Present, s.Problem = true, err.Error()
		return s, nil
	}
	s.Present, s.Hash = hash != "", hash
	s.Checks = append(s.Checks, defs...)
	r.mu.Lock()
	defer r.mu.Unlock()
	s.Allowed = hash != "" && r.state.Allowed[projectID] == hash
	for _, d := range defs {
		if latest, ok := r.latest(projectID, s.Commit, hash, d); ok {
			s.Runs = append(s.Runs, latest)
		}
	}
	return s, nil
}

// latest is the newest run of a check on a commit. A run of another commit, of
// another checks file or of another command does not count. The caller holds
// r.mu.
func (r *Runner) latest(projectID, commit, hash string, d proto.CheckDef) (proto.CheckRun, bool) {
	for _, x := range slices.Backward(r.state.Runs) {
		if x.ProjectID == projectID && x.Commit == commit && x.File == hash && x.Name == d.Name && x.Command == d.Command {
			return x.CheckRun, true
		}
	}
	return proto.CheckRun{}, false
}

// Allow records that the user has seen the file with this hash and lets its
// commands run.
func (r *Runner) Allow(projectID, dir, hash string) error {
	_, now, err := list(dir)
	if err != nil {
		return api.Errorf(proto.CodeInvalid, "%v", err)
	}
	if hash == "" || now != hash {
		return api.Errorf(proto.CodeConflict, "%s changed since it was shown", File)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.state.Allowed[projectID] = hash
	return r.save()
}

// Run starts every check of a checkout, one after another, and returns once
// they are recorded as running.
func (r *Runner) Run(ctx context.Context, projectID, dir string) error {
	commit, dirty, err := r.checkout.Head(ctx, dir)
	if err != nil {
		return err
	}
	if dirty {
		return api.Errorf(proto.CodeConflict, "commit or revert your changes first; results are recorded per commit")
	}
	defs, hash, err := list(dir)
	if err != nil {
		return api.Errorf(proto.CodeInvalid, "%v", err)
	}
	if len(defs) == 0 {
		return api.Errorf(proto.CodeNotFound, "no checks for this project")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state.Allowed[projectID] != hash {
		return api.Errorf(proto.CodeForbidden, "these checks have not been allowed")
	}
	if r.busy[dir] {
		return api.Errorf(proto.CodeConflict, "checks are already running here")
	}
	if r.ctx.Err() != nil {
		return api.Errorf(proto.CodeUnavailable, "Flockdeck is stopping")
	}
	var ids []string
	for _, d := range defs {
		log := id.New(8)
		ids = append(ids, log)
		r.state.Runs = append(r.state.Runs, run{File: hash, CheckRun: proto.CheckRun{
			ProjectID: projectID, Commit: commit, Name: d.Name, Command: d.Command, Running: true,
			StartedAt: time.Now().UTC().Format(time.RFC3339), LogFile: log,
		}})
	}
	r.prune(projectID)
	if err := r.save(); err != nil {
		return err
	}
	r.busy[dir] = true
	r.tell(ids)
	r.wg.Add(1)
	go func() {
		defer guard.Recover("running a project's checks")
		defer r.wg.Done()
		defer func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			delete(r.busy, dir)
		}()
		for i, id := range ids {
			r.one(dir, commit, id, defs[i].Command)
		}
	}()
	return nil
}

// tell broadcasts the runs with these log ids. The caller holds r.mu.
func (r *Runner) tell(ids []string) {
	for _, x := range r.state.Runs {
		if slices.Contains(ids, x.LogFile) {
			r.broadcast("check.changed", x.CheckRun)
		}
	}
}

// prune forgets the oldest finished runs of a project, with their logs. The
// caller holds r.mu.
func (r *Runner) prune(projectID string) {
	over := -keep
	for _, x := range r.state.Runs {
		if x.ProjectID == projectID {
			over++
		}
	}
	r.state.Runs = slices.DeleteFunc(r.state.Runs, func(x run) bool {
		if over <= 0 || x.ProjectID != projectID || x.Running {
			return false
		}
		over--
		_ = os.Remove(r.logPath(x.LogFile))
		return true
	})
}

// Forget drops what is kept of projects that are gone, those known says no
// to: the checks file each allowed, and their runs with the logs. A run still
// going is kept until a later Forget.
func (r *Runner) Forget(known func(projectID string) bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	allowed := maps.Clone(r.state.Allowed)
	maps.DeleteFunc(allowed, func(projectID, _ string) bool { return !known(projectID) })
	var logs []string
	runs := slices.DeleteFunc(slices.Clone(r.state.Runs), func(x run) bool {
		if known(x.ProjectID) || x.Running {
			return false
		}
		logs = append(logs, x.LogFile)
		return true
	})
	if len(allowed) == len(r.state.Allowed) && len(logs) == 0 {
		return nil
	}
	was := r.state
	r.state.Allowed, r.state.Runs = allowed, runs
	if err := r.save(); err != nil {
		r.state = was
		return err
	}
	for _, id := range logs {
		_ = os.Remove(r.logPath(id))
	}
	return nil
}

func (r *Runner) logPath(id string) string { return filepath.Join(r.dir, filepath.Base(id)+".log") }

// capped keeps the first maxLog bytes of a command's output.
type capped struct {
	f    *os.File
	left int
}

func (c *capped) Write(p []byte) (int, error) {
	if c.left > 0 {
		n := min(len(p), c.left)
		c.left -= n
		_, _ = c.f.Write(p[:n])
		if c.left == 0 {
			_, _ = io.WriteString(c.f, "\n[the rest of the output is not kept]\n")
		}
	}
	// The command is never held up or ended for writing too much.
	return len(p), nil
}

// one runs a check and records how it ended.
func (r *Runner) one(dir, commit, id, command string) {
	exit := -1
	defer func() {
		// A pass counts only if the checkout is still the commit it ran on.
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		now, dirty, err := r.checkout.Head(ctx, dir)
		if exit == 0 && (err != nil || now != commit || dirty) {
			exit = -1
			r.note(id, "\n[flockdeck: the folder changed while this ran, so it does not count]\n")
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		for i := range r.state.Runs {
			if r.state.Runs[i].LogFile == id {
				r.state.Runs[i].Running, r.state.Runs[i].Exit = false, exit
			}
		}
		if err := r.save(); err != nil {
			r.log.Printf("checks: saving: %v", err)
		}
		r.tell([]string{id})
	}()
	if r.ctx.Err() != nil {
		return
	}
	f, err := os.OpenFile(r.logPath(id), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		r.log.Printf("checks: %v", err)
		return
	}
	defer f.Close()
	out := &capped{f: f, left: maxLog}
	cmd := shell(command)
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = out, out
	// A process left behind holding the output open is not waited for.
	cmd.WaitDelay = 5 * time.Second
	tree, err := proctree.Start(cmd)
	err = sysproc.StartError(runtime.GOOS, cmd.Dir, err)
	if err != nil {
		fmt.Fprintf(f, "flockdeck: could not start: %v\n", err)
		return
	}
	reaped := make(chan struct{})
	var waitErr error
	go func() {
		waitErr = cmd.Wait()
		close(reaped)
	}()
	limit := time.NewTimer(timeout)
	defer limit.Stop()
	stopped := ""
	select {
	case <-reaped:
	case <-limit.C:
		stopped = "it ran longer than " + timeout.String()
	case <-r.ctx.Done():
		stopped = "Flockdeck stopped"
	}
	// Also after a normal end: nothing a check started is left running.
	tree.End(cmd.Process, reaped, 2*time.Second)
	<-reaped
	switch {
	case stopped != "":
		fmt.Fprintf(f, "\n[flockdeck: ended because %s]\n", stopped)
	case cmd.ProcessState != nil && (waitErr == nil || cmd.ProcessState.ExitCode() >= 0):
		exit = cmd.ProcessState.ExitCode()
	}
}

func (r *Runner) note(id, text string) {
	if f, err := os.OpenFile(r.logPath(id), os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		_, _ = f.WriteString(text)
		_ = f.Close()
	}
}

// Output is the end of the log of a project's run.
func (r *Runner) Output(projectID, id string) (proto.CheckOutput, error) {
	r.mu.Lock()
	known := slices.ContainsFunc(r.state.Runs, func(x run) bool { return x.ProjectID == projectID && x.LogFile == id })
	r.mu.Unlock()
	var out proto.CheckOutput
	if !known {
		return out, api.Errorf(proto.CodeNotFound, "that output is gone")
	}
	f, err := os.Open(r.logPath(id))
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return out, err
	}
	if fi.Size() > maxShown {
		out.Truncated = true
		if _, err := f.Seek(-maxShown, io.SeekEnd); err != nil {
			return out, err
		}
	}
	data, err := io.ReadAll(io.LimitReader(f, maxShown))
	out.Text = strings.ToValidUTF8(string(data), "�")
	return out, err
}

// Register adds the checks methods. resolve gives the folder of a project's
// checkout, and record writes to the audit log.
func Register(srv *api.Server, r *Runner, resolve func(proto.CheckoutParams) (string, error), record func(ctx context.Context, action, target string)) {
	srv.Handle("checks.get", api.Func(func(ctx context.Context, _ *api.Conn, p proto.CheckoutParams) (proto.ChecksState, error) {
		dir, err := resolve(p)
		if err != nil {
			return proto.ChecksState{}, err
		}
		return r.Get(ctx, p.ProjectID, dir)
	}))
	srv.Handle("checks.allow", api.Func(func(ctx context.Context, _ *api.Conn, p proto.CheckAllowParams) (proto.Empty, error) {
		dir, err := resolve(p.CheckoutParams)
		if err != nil {
			return proto.Empty{}, err
		}
		if err := r.Allow(p.ProjectID, dir, p.Hash); err != nil {
			return proto.Empty{}, err
		}
		record(ctx, "checks_allow", dir)
		return proto.Empty{}, nil
	}))
	srv.Handle("checks.run", api.Func(func(ctx context.Context, _ *api.Conn, p proto.CheckoutParams) (proto.Empty, error) {
		dir, err := resolve(p)
		if err != nil {
			return proto.Empty{}, err
		}
		return proto.Empty{}, r.Run(ctx, p.ProjectID, dir)
	}))
	srv.Handle("checks.output", api.Func(func(_ context.Context, _ *api.Conn, p proto.CheckOutputParams) (proto.CheckOutput, error) {
		return r.Output(p.ProjectID, p.LogFile)
	}))
}
