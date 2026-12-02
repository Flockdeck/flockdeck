package server

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/jmwri/flockdeck/internal/gitx"
)

// changeView is one modified file as the review panel shows it.
type changeView struct {
	Path      string `json:"path"`
	Status    string `json:"status"`
	Label     string `json:"label"`
	Added     int    `json:"added"`
	Removed   int    `json:"removed"`
	Untracked bool   `json:"untracked"`
	// Stamp is gitx.Stamp of the file as it was listed, which a commit made
	// from this list sends back so that a file written to since is noticed.
	Stamp string `json:"stamp,omitempty"`
}

type changesMsg struct {
	Type string `json:"type"`
	Cwd  string `json:"cwd"`
	// Path is the directory the listing was asked about, which is not Cwd
	// when it was a folder inside the checkout. The window uses it to drop
	// an answer to a question it has since replaced.
	Path      string       `json:"path,omitempty"`
	Branch    string       `json:"branch"`
	Upstream  string       `json:"upstream"`
	Ahead     int          `json:"ahead"`
	Behind    int          `json:"behind"`
	HasRemote bool         `json:"hasRemote"`
	Files     []changeView `json:"files"`
	// Detached is a checkout with no branch in HEAD, and Head the commit it
	// is on. Operation is "rebasing" or "bisecting" when it is detached for
	// one of those, with Branch the branch that will be back at the end of
	// it. The panel showed such a checkout as a branch with "no upstream yet"
	// and a Push that could only fail.
	Detached  bool   `json:"detached,omitempty"`
	Head      string `json:"head,omitempty"`
	Operation string `json:"operation,omitempty"`
	// Omitted counts the changed files left out of Files, which happens
	// only on a checkout with more of them than a list can usefully hold.
	Omitted int    `json:"omitted,omitempty"`
	Error   string `json:"error,omitempty"`
	// Repos is offered with an Error saying the directory is not a working
	// tree, when repositories are to be found just inside it: see reposUnder.
	Repos []repoChoice `json:"repos,omitempty"`
	// Reason says why this listing was sent, which is what the window's
	// record of what somebody has looked at goes by, and what it does with a
	// git-settings question or an action still out: "asked" for one it
	// asked to be shown -- the panel opening, or Refresh -- "follow" for one
	// the panel asked for itself because the tree moved (it changes the
	// listing and nothing else), "gitwarn" for the tree sent with a question
	// about the repository's programs (the question is still open),
	// "refused" for the tree as it is after a commit refused because it had
	// moved, and "committed" after a commit was made. It is empty for the
	// rest: the listing after a push, pull or fetch, and after a commit that
	// failed for another reason; those end the action the window has out.
	Reason string `json:"reason,omitempty"`
	// Committed is true on the listing sent with the question about a push
	// that follows a commit: its reason is "gitwarn", because the question is
	// still open, and this says the commit itself went through, so the window
	// can clear the message that was typed.
	Committed bool `json:"committed,omitempty"`
}

type diffMsg struct {
	Type  string `json:"type"`
	Cwd   string `json:"cwd"`
	File  string `json:"file"`
	Text  string `json:"text"`
	Error string `json:"error,omitempty"`
}

// reviewDir resolves which working tree a review command applies to: the one
// given, or the focused pane's, falling back to the project root.
func (s *Server) reviewDir(path string) string {
	if path != "" {
		return path
	}
	dir, _ := ask(s, func() string {
		if p := s.ws.FocusedPane(); p != nil && p.Cwd != "" {
			return p.Cwd
		}
		return s.ws.ActiveRoot()
	})
	return dir
}

// repoRoot resolves the top of the working tree dir belongs to, falling back
// to dir itself when it is not in one.
//
// git names changed files relative to that root whichever directory it was
// asked from, so a review has to be conducted from the root as well. A pane
// usually sits somewhere inside the project rather than at the top of it, and
// joining a root-relative name onto that subdirectory names a file that is not
// there: every diff came back empty and was reported as possibly binary.
//
// It is usually the root already, though. The panel is told the root when it
// asks what changed and sends it back with every command after that, and a
// working tree's top level is the directory holding the .git entry -- which is
// free to look for, where asking git costs a process, on every click in the
// file list and on every commit.
func repoRoot(dir string) string {
	if root, err := treeRoot(dir); err == nil {
		return root
	}
	return dir
}

// treeRoot is repoRoot for the caller that needs to know when there is no
// working tree at all rather than carry on with the directory it was given.
func treeRoot(dir string) (string, error) {
	if dir != "" {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return dir, nil
		}
	}
	return gitx.Root(dir)
}

// changeListings is the review panel's listings each window has asked for.
//
// Listing a checkout is several git processes, and a large one takes a while,
// so two can finish out of order: review one worktree, then another, and the
// first listing lands on top of the second. The panel draws whichever came
// last, so it showed the first checkout's files under the one just asked
// about -- and its Commit commits wherever the listing it drew came from.
var changeListings = newNewestAnswer()

// readChanges gathers a checkout's listing. It is a variable so a test can
// hold one back.
var readChanges = collectChanges

// listChanges answers a request for what has changed in a working tree.
// follow is a request the panel made by itself because the tree moved,
// rather than one somebody made by opening it or pressing Refresh.
func (s *Server) listChanges(c *controlClient, path string, follow bool) {
	asked := changeListings.asked(c)
	reason := "asked"
	if follow {
		reason = "follow"
	}
	s.sendChanges(c, s.reviewDir(path), asked, reason)
}

// sendChanges lists a checkout for a window, unless the window has asked for
// another listing since the request numbered asked. reason goes out as the
// listing's Reason.
func (s *Server) sendChanges(c *controlClient, dir string, asked uint64, reason string) {
	s.sendChangesWith(c, dir, asked, reason, false)
}

// sendChangesWith is sendChanges that can also say a commit was made, for the
// listing sent with the question about a push that follows it.
func (s *Server) sendChangesWith(c *controlClient, dir string, asked uint64, reason string, committed bool) {
	go func() {
		defer s.surviveFor(c, "reading what changed")
		// Run when readChanges panics, so the window is not held in the table
		// of newest requests after the panic has been recovered.
		defer changeListings.release(c, asked)
		msg := readChanges(dir)
		msg.Reason = reason
		msg.Committed = committed
		if !changeListings.answer(c, asked) {
			return
		}
		c.sendJSON(msg)
		// Said out loud, because a list that stops at two thousand rows looks
		// exactly like a working tree with two thousand changes in it, and the
		// difference matters to someone about to commit. Only for a listing
		// somebody asked to see, though: the window shows one notice at a time,
		// and this one came straight after -- and replaced -- the error saying
		// why a commit, push or pull had failed.
		if msg.Omitted > 0 && reason == "asked" {
			c.notify(fmt.Sprintf("Showing %d of %d changed files. The rest are left out to keep the list usable",
				len(msg.Files), len(msg.Files)+msg.Omitted), false)
		}
	}()
}

// maxPanelFiles bounds how many entries the panel is sent.
//
// A checkout that has picked up a build directory nobody ignored can have
// tens of thousands of changed files. Every one becomes a row the window
// builds before it draws anything, so the panel stops being usable long
// before the list stops being complete.
const maxPanelFiles = 2000

// collectChanges gathers everything the panel shows about one checkout.
//
// The branch summary, the remote list and the file list come from three
// independent git commands -- five processes between them, since listing the
// files is itself three. They are asked for together rather than one after
// another: this runs on opening the panel and again after every commit, push,
// pull and fetch, and on Windows the process starts are most of that wait.
func collectChanges(dir string) changesMsg { return collectChangesUpTo(dir, maxPanelFiles) }

// collectChangesUpTo is collectChanges with the limit given, so a test can
// reach it without a working tree full of thousands of files.
func collectChangesUpTo(dir string, limit int) changesMsg {
	msg := changesMsg{Type: "changes", Cwd: dir, Path: dir}
	if !gitx.Available() {
		msg.Error = "git is not installed"
		return msg
	}
	root, err := treeRoot(dir)
	if err != nil {
		msg.Error = noRepoReason(dir)
		msg.Repos = reposUnder(dir)
		return msg
	}
	// The panel works in root-relative paths from here on, and echoes this
	// back as the directory its later commands carry.
	msg.Cwd = root

	var (
		st    gitx.Status
		files []gitx.FileChange
		ferr  error
		wg    sync.WaitGroup
	)
	wg.Add(2)
	go func() { defer wg.Done(); st = gitx.StatusOf(root) }()
	go func() { defer wg.Done(); files, ferr = gitx.Changes(root) }()
	msg.HasRemote = gitx.HasRemote(root)
	wg.Wait()

	msg.Branch, msg.Upstream = st.Branch, st.Upstream
	msg.Ahead, msg.Behind = st.Ahead, st.Behind
	msg.Detached, msg.Operation = st.Detached, st.Operation
	if st.Detached {
		msg.Head = st.Head
	}
	if ferr != nil {
		msg.Error = ferr.Error()
		return msg
	}
	if len(files) > limit {
		msg.Omitted = len(files) - limit
		files = files[:limit]
	}
	for _, f := range files {
		msg.Files = append(msg.Files, changeView{
			Path: f.Path, Status: f.Status, Label: f.Label,
			Added: f.Added, Removed: f.Removed, Untracked: f.Untracked,
			Stamp: gitx.Stamp(root, f.Path),
		})
	}
	return msg
}

// noRepoReason explains why a directory has nothing to review.
//
// Removing a worktree deletes its directory, and a pane that was working in it
// is left somewhere that is not there any more. Reporting that as "not a git
// repository" sends the reader looking for the wrong thing entirely -- a
// missing .git, a project opened at the wrong level -- when the answer is that
// the checkout is gone.
func noRepoReason(dir string) string {
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return dir + " no longer exists"
	}
	return dir + " is not a git repository"
}

// repoChoice is a repository a window can be pointed at instead.
type repoChoice struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// maxRepoChoices bounds the list a window offers; a directory holding more
// repositories than this is somebody's whole source tree, and not a list to
// scroll for one.
const maxRepoChoices = 50

// reposUnder lists the repositories directly inside dir, for a window whose
// directory is not a repository itself.
//
// A project is often the folder above its repositories, and the git windows
// answered that with an error and nothing to do about it. A repository is a
// directory with a .git entry, which is a file in a linked worktree, so
// those are found too. Hidden directories and node_modules are not looked
// into, and the list is sorted so it does not move between requests.
func reposUnder(dir string) []repoChoice {
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []repoChoice
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || strings.HasPrefix(name, ".") || name == "node_modules" {
			continue
		}
		path := filepath.Join(dir, name)
		if _, err := os.Lstat(filepath.Join(path, ".git")); err != nil {
			continue
		}
		out = append(out, repoChoice{Name: name, Path: path})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	if len(out) > maxRepoChoices {
		out = out[:maxRepoChoices]
	}
	return out
}

// showDiff sends the diff of one file.
func (s *Server) showDiff(c *controlClient, path, file string) {
	dir := s.reviewDir(path)
	go func() {
		defer s.surviveFor(c, "showing a diff")
		dir = repoRoot(dir)
		msg := diffMsg{Type: "diff", Cwd: dir, File: file}
		text, err := gitx.Diff(dir, file)
		if err != nil {
			msg.Error = err.Error()
		} else if strings.TrimSpace(text) == "" && notUTF8Name(dir, file) {
			// The window was sent this name as JSON, with its bytes that are not
			// UTF-8 replaced, and the name it asks about is not a file at all:
			// the diff was empty, and was explained as a file that matches the
			// last commit.
			msg.Text = "(this file's name is not valid UTF-8, so its diff cannot be shown here. Look at it in a terminal. " +
				"A commit still includes it.)"
		} else if strings.TrimSpace(text) == "" {
			// Binary content is not the explanation it once looked like: git
			// says "Binary files differ" for a tracked one and gitx renders an
			// untracked one as a size. An empty diff now means the file agrees
			// with the last commit after all.
			msg.Text = "(nothing to show: this file matches the last commit, so it may have been changed back)"
		} else {
			msg.Text = text
		}
		c.sendJSON(msg)
	}()
}

// notUTF8Name reports whether a name the window asked about carries the
// replacement character JSON put in place of bytes that were not UTF-8, and
// names nothing in the working tree as it is spelled.
func notUTF8Name(dir, file string) bool {
	if !strings.ContainsRune(file, utf8.RuneError) {
		return false
	}
	_, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(file)))
	return err != nil
}

// commitChanges stages everything in a working tree and commits it, optionally
// pushing afterwards.
//
// listed are the files the panel showed and unlisted how many more it left
// out. Agents go on writing while the list is read, so a commit made from it
// is refused when what it would record is no longer what was listed, and the
// answer that follows is the tree as it is now. A window that sends no list
// commits everything, as the button always did.
func (s *Server) commitChanges(c *controlClient, path, message string, push bool, listed []string, stamps map[string]string, unlisted int, ans gitAnswer) {
	s.commitChangesPinned(c, path, message, push, listed, stamps, unlisted, ans, nil)
}

// pinnedRun is where a push or pull a person approved goes, and the commit the
// branch was at: the git command is run from these (gitx.PushPinned,
// gitx.PullPinned), not from the repository's settings as they are by then.
type pinnedRun struct {
	pin  gitx.RemotePin
	head string
}

// commitChangesPinned is commitChanges whose push, when there is one, is the
// pinned one. A nil pp pushes as the repository's settings say.
func (s *Server) commitChangesPinned(c *controlClient, path, message string, push bool, listed []string, stamps map[string]string, unlisted int, ans gitAnswer, pp *pinnedRun) {
	dir := s.reviewDir(path)
	// The listing a commit ends on counts from when the commit was asked for,
	// so a review opened while it ran is not drawn over when it finishes.
	asked := changeListings.asked(c)
	go func() {
		defer s.surviveFor(c, "committing")
		// The panel's buttons wait, disabled, until the tree is sent again,
		// so it is sent whatever becomes of the commit. One that panicked
		// sent nothing, and they went on saying "Committing…" until the panel
		// was closed.
		answered := false
		defer func() {
			if !answered {
				s.sendChanges(c, dir, asked, "")
			}
		}()
		dir = repoRoot(dir)
		action := "commit"
		if push {
			action = "commit and push"
		}
		if !s.gitProgramsAccepted(c, dir, path, action, "commit", ans.accept, ans.seen) {
			// The window has the question; the tree goes with it, and says so, so the question stays open.
			s.sendChanges(c, dir, asked, "gitwarn")
			answered = true
			return
		}
		// Looked at again once the files are staged, just before git commit starts
		// its hooks: staging a large repository takes time, and what was written
		// during it was not in the first look.
		guard := func() error {
			// Just before git commit starts, after the staging.
			if !c.mayStillAct() {
				return errors.New(e2eNotAllowed)
			}
			if s.gitProgramsAccepted(c, dir, path, action, "commit", ans.accept, ans.seen) {
				return nil
			}
			return errAskedAgain
		}
		// Before anything is staged.
		if !c.mayStillAct() {
			c.notify(e2eNotAllowed, true)
			return
		}
		commit := func() error { return gitx.CommitAllGuarded(dir, message, guard) }
		if listed != nil {
			r := gitx.Reviewed{Files: listed, Stamps: stamps, Unlisted: unlisted}
			commit = func() error { return commitReviewed(dir, message, r, guard) }
		}
		if err := commit(); err != nil {
			if errors.Is(err, errAskedAgain) {
				// The window has the question. The files are staged and nothing is
				// committed.
				c.notify("Nothing was committed: the repository's git settings or hooks changed while your files were being staged. They are staged. Answer the question to go on.", true)
				s.sendChanges(c, dir, asked, "gitwarn")
				answered = true
				return
			}
			c.notify(err.Error(), true)
			reason := ""
			if gitx.IsMoved(err) {
				reason = "refused"
			}
			s.sendChanges(c, dir, asked, reason)
			answered = true
			return
		}
		c.notify("Committed in "+shortName(dir), false)
		// The commit just made, read before anything else can move the branch: the
		// pinned push sends exactly this one.
		var made string
		if push && pp != nil {
			sha, nerr := gitx.NewCommit(dir, pp.head)
			if nerr != nil {
				c.notify("Committed, but not pushed: "+nerr.Error(), true)
				s.sendChanges(c, dir, asked, "committed")
				answered = true
				return
			}
			made = sha
		}
		if push {
			// A hook the commit ran may have changed what a push would run.
			if !s.gitProgramsAccepted(c, dir, path, "push", "gitPush", ans.accept, ans.seen) {
				// The commit is made, and the push waits on the question.
				s.sendChangesWith(c, dir, asked, "gitwarn", true)
				answered = true
				return
			}
			if !c.mayStillAct() {
				c.notify("Committed, but not pushed. "+e2eNotAllowed, true)
				s.sendChangesWith(c, dir, asked, "committed", true)
				answered = true
				return
			}
			var (
				out string
				err error
			)
			if pp != nil {
				out, err = gitx.PushPinned(dir, pp.pin, gitx.PushExpect{Head: pp.head, AfterCommit: true, Sha: made})
			} else {
				out, err = gitx.Push(dir)
			}
			if err != nil {
				c.notify(err.Error(), true)
			} else {
				c.notify(remoteSummary("push", out), false)
			}
		}
		s.sendChanges(c, dir, asked, "committed")
		answered = true
		// The pane headers show the same counts, so refresh them too. Asking
		// the git loop rather than sweeping here keeps one sweep running at a
		// time: each one shells out to git for every open checkout, and a
		// commit that lands while the interval comes round would otherwise
		// start a second pass over all of them.
		s.RefreshGitNow()
	}()
}

// commitReviewed is gitx.CommitReviewed. It is a variable so a test can have a
// commit go wrong in a way git itself never does.
var commitReviewed = gitx.CommitReviewedGuarded

// errAskedAgain is a commit stopped by its second look, which has put a question
// to the window.
var errAskedAgain = errors.New("the repository's git settings or hooks changed while staging")

// runRemote performs a push, pull or fetch and reports the result.
func (s *Server) runRemote(c *controlClient, action, path string, ans gitAnswer) {
	s.runRemotePinned(c, action, path, ans, nil)
}

// runRemotePinned is runRemote whose push or pull, when pp is set, goes where it
// was approved to go and sends or takes what was approved, however the
// repository's settings have changed since.
func (s *Server) runRemotePinned(c *controlClient, action, path string, ans gitAnswer, pp *pinnedRun) {
	dir := s.reviewDir(path)
	asked := changeListings.asked(c) // as a commit's: see commitChanges
	go func() {
		defer s.surviveFor(c, "talking to the remote")
		if !s.gitProgramsAccepted(c, repoRoot(dir), path, action, resendName(action), ans.accept, ans.seen) {
			s.sendChanges(c, repoRoot(dir), asked, "gitwarn")
			return
		}
		var (
			out string
			err error
		)
		// Push and pull are asked again here. A fetch is open to any relay window
		// in a known folder.
		allowed := s.mayStillIn(c, dir)
		if action != "fetch" {
			allowed = c.mayStillAct()
		}
		if !allowed {
			c.notify(e2eNotAllowed, true)
			s.sendChanges(c, dir, asked, "")
			return
		}
		switch action {
		case "push":
			if pp != nil {
				out, err = gitx.PushPinned(dir, pp.pin, gitx.PushExpect{Head: pp.head})
			} else {
				out, err = gitx.Push(dir)
			}
		case "pull":
			if pp != nil {
				out, err = gitx.PullPinned(dir, pp.pin, pp.head)
			} else {
				out, err = gitx.Pull(dir)
			}
		case "fetch":
			out, err = gitx.Fetch(dir)
		default:
			return
		}
		if err != nil {
			c.notify(err.Error(), true)
		} else {
			c.notify(remoteSummary(action, out), false)
		}
		s.sendChanges(c, dir, asked, "")
		s.RefreshGitNow()
	}()
}

// remoteSummary reduces git's output to the line worth showing.
//
// A fetch that found nothing prints nothing at all, and a bare "done" against
// a button press leaves it unclear whether anything was even looked at, so the
// quiet cases say what happened instead.
func remoteSummary(action, out string) string {
	out = strings.TrimSpace(out)
	if out == "" {
		switch action {
		case "fetch":
			return "Fetched, nothing new"
		case "pull":
			return "Already up to date"
		}
		return "Done"
	}
	lines := strings.Split(out, "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// shortName is the last element of a path, for messages.
func shortName(dir string) string {
	dir = strings.TrimRight(dir, `/\`)
	if i := strings.LastIndexAny(dir, `/\`); i >= 0 {
		return dir[i+1:]
	}
	return dir
}

// gitAnswer is what the window said to a gitWarn.
type gitAnswer struct{ accept, seen string }

// resendName is the command a window sends for a remote action.
func resendName(action string) string {
	switch action {
	case "push":
		return "gitPush"
	case "pull":
		return "gitPull"
	}
	return "gitFetch"
}
