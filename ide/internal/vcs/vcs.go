package vcs

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
	"github.com/jmwri/flockdeck/internal/heldfile"
)

// maxStatus bounds what git status may write before the listing is refused.
const maxStatus = 8 << 20

// maxChanges is the most changes a status lists. Its answer is one control
// message: at about 94 bytes a change, 5,000 changes were 470 KB, and some
// 11,000 would pass the 1 MB a message may hold, which the window was told
// only as an answer too large to send.
const maxChanges = 10_000

// tooManyChanges is the refusal of a status over maxStatus or maxChanges.
const tooManyChanges = "too many changed files to list: commit or ignore some to see them here"

// detailLines is how much of git's own output an error carries.
const detailLines = 20

func coded(code proto.Code, message string) error {
	return &proto.Error{Code: code, Message: message}
}

// gitFailed is a failure of git, with its own words.
func gitFailed(err error) error {
	var pe *proto.Error
	if err == nil || errors.As(err, &pe) {
		return err
	}
	// A write of the host's own, a shelf saved say, is told by its error and
	// not its words: Go words ENOSPC in lower case, as git does not.
	if api.DiskFull(err) {
		return &proto.Error{Code: proto.CodeUnavailable, Message: api.DiskFullMessage}
	}
	if api.ReadOnly(err) {
		return &proto.Error{Code: proto.CodeUnavailable, Message: api.ReadOnlyMessage}
	}
	out := gitx.ErrorOutput(err)
	lines := detailOf(out)
	// git says a full disk in its own words, as the system words it: the
	// reader is told it as a write of the host's own is.
	if noSpace(out) {
		return &proto.Error{Code: proto.CodeUnavailable, Message: api.DiskFullMessage, Detail: strings.Join(lines, "\n")}
	}
	if strings.Contains(out, "Read-only file system") {
		return &proto.Error{Code: proto.CodeUnavailable, Message: api.ReadOnlyMessage, Detail: strings.Join(lines, "\n")}
	}
	// On Windows another program had the index open past what git and
	// gitx waited for.
	if runtime.GOOS == "windows" && strings.Contains(out, "unable to write new index file") {
		return &proto.Error{Code: proto.CodeGit, Message: "git could not put the repository's new index in place: " + heldfile.Why + ". Wait a moment, then try again.", Detail: strings.Join(lines, "\n")}
	}
	if path, ok := deniedPath(out); ok {
		return &proto.Error{Code: proto.CodeGit, Message: deniedMessage(path), Detail: strings.Join(lines, "\n")}
	}
	return &proto.Error{Code: proto.CodeGit, Message: api.Plain(err), Detail: strings.Join(lines, "\n")}
}

// detailOf is the first detailLines lines of git's output out.
func detailOf(out string) []string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) > detailLines {
		lines = lines[:detailLines]
	}
	return lines
}

// noSpace reports whether git's output out says the disk had no room: "No
// space left on device" on Unix and from Git for Windows, "There is not enough
// space on the disk" from a Windows call it passes on.
func noSpace(out string) bool {
	return strings.Contains(out, "No space left on device") || strings.Contains(out, "not enough space on the disk")
}

// deniedPath reports whether git's output out says the system refused it a
// file, and the path, when git quoted one on that line: "error: open("a.txt"):
// Permission denied", "fatal: Unable to create '/r/.git/index.lock':
// Permission denied".
func deniedPath(out string) (path string, ok bool) {
	for _, line := range strings.Split(out, "\n") {
		if !strings.Contains(line, "Permission denied") {
			continue
		}
		return quoted(line), true
	}
	return "", false
}

// quoted is the first text in single or double quotes in line, or "".
func quoted(line string) string {
	for _, q := range []string{"'", "\""} {
		if from := strings.Index(line, q); from >= 0 {
			if to := strings.Index(line[from+1:], q); to > 0 {
				return line[from+1 : from+1+to]
			}
		}
	}
	return ""
}

// deniedMessage says a refused file in the reader's terms, with what to do.
func deniedMessage(path string) string {
	if path == "" {
		return "git was not allowed to use a file of the repository. Check the permissions of its files and .git folder, then try again."
	}
	return "git was not allowed to use " + path + ". Check its permissions, then try again."
}

// repo returns dir's path inside its repository, "" at the top and otherwise
// ending in a slash.
// meanwhile runs f in a goroutine of its own and returns what waits for it,
// any number of times. Each run of git costs about 40 ms on Windows, so runs
// that do not need each other's answers go together. A panic in f is the
// waiter's, raised again when it waits, so the request it is part of fails
// and the host does not.
func meanwhile(f func()) (wait func()) {
	done := make(chan struct{})
	var p any
	go func() {
		defer close(done)
		defer func() { p = recover() }()
		f()
	}()
	return func() {
		<-done
		if p != nil {
			panic(p)
		}
	}
}

// repo refuses a folder that is not in a working tree, and gives where in
// it the folder is. A folder git said yes for is remembered (knownRepos).
func repo(ctx context.Context, dir string) (string, error) {
	if prefix, ok := known.get(dir); ok {
		return prefix, nil
	}
	prefix, _, err := repoAsking(ctx, dir)
	if err != nil {
		return "", err
	}
	known.put(dir, prefix)
	return prefix, nil
}

// repoAsking is repo, with git asked the rev-parse options more in the same
// run, and the lines it answered them with.
func repoAsking(ctx context.Context, dir string, more ...string) (prefix string, answers []string, err error) {
	out, err := gitx.ReadOnly(ctx, dir, append([]string{"rev-parse", "--is-inside-work-tree", "--show-prefix"}, more...)...)
	if err != nil {
		// git's words for it change with its language, so it is asked again.
		if !gitx.IsRepo(dir) {
			return "", nil, notARepo(dir)
		}
		return "", nil, gitFailed(err)
	}
	lines := strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n")
	if strings.TrimSpace(lines[0]) != "true" {
		return "", nil, &proto.Error{Code: proto.CodeNotFound, Message: "this folder is not a git working tree", Reason: proto.ReasonNotRepo}
	}
	if len(lines) > 1 {
		prefix = lines[1]
	}
	if len(lines) > 2 {
		answers = lines[2:]
	}
	return prefix, answers, nil
}

// notARepo is the refusal of the folder dir, which is in no repository. A
// worktree set's folder holds a worktree of each of its repositories, and
// is told so with the ones to open.
func notARepo(dir string) error {
	trees := files.LinkedWorktrees(dir)
	switch len(trees) {
	case 0:
		return &proto.Error{Code: proto.CodeNotFound, Message: "this folder is not a git repository", Reason: proto.ReasonNotRepo}
	case 1:
		return coded(proto.CodeNotFound, "this folder holds a worktree of "+trees[0]+": open it")
	}
	names := strings.Join(trees[:len(trees)-1], ", ") + " and " + trees[len(trees)-1]
	return coded(proto.CodeNotFound, "this folder holds a worktree of each of "+names+": open one of them")
}

// checkPath refuses a path that is not a plain relative path inside the
// checkout and outside git's own folder.
func checkPath(path string) error {
	if files.NotUTF8(path) {
		return coded(proto.CodeInvalid, files.NotUTF8Message)
	}
	// Paths have / between folders on every system, and Windows reads a
	// backslash as one, so a name with one in it means two things.
	if strings.Contains(path, "\\") {
		return coded(proto.CodeInvalid, "Flockdeck cannot work on a file whose name has a backslash in it: "+path)
	}
	ok := path != "" && !strings.ContainsAny(path, "\x00\\") && filepath.IsLocal(filepath.FromSlash(path)) && filepath.ToSlash(filepath.Clean(path)) == strings.TrimSuffix(path, "/") && path != "."
	for part := range strings.SplitSeq(path, "/") {
		// Windows reads ".git. " as ".git".
		if strings.EqualFold(strings.TrimRight(part, ". "), ".git") {
			ok = false
		}
	}
	if !ok {
		return coded(proto.CodeInvalid, "not a path inside the checkout: "+path)
	}
	return nil
}

// literal makes git read a path as a name and not as a pattern.
func literal(path string) string { return ":(literal)" + path }
