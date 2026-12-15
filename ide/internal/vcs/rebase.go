package vcs

// An interactive rebase, planned in the window and written out by the host.
// git's todo list is a file the host writes, which git takes in place of the
// editor it would open; a new message is a file too, given to git commit by
// an exec line that names only that file. Nothing from the window reaches a
// shell.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// rebaseFiles is where git keeps the host's todo list and messages for a
// rebase, so that they are there through stops.
const rebaseFiles = "flockdeck-rebase"

// Rebase runs an interactive rebase of the checkout's branch onto p.Onto, as
// p.Steps say. It stops for conflicts as any rebase does, to be continued or
// aborted.
func Rebase(ctx context.Context, dir string, p proto.RebaseParams) (proto.OperationResult, error) {
	var none proto.OperationResult
	if _, err := startsOperation(ctx, dir); err != nil {
		return none, err
	}
	if gitx.CurrentBranch(dir) == "" {
		return none, coded(proto.CodeConflict, "check out a branch first: HEAD is detached")
	}
	head, err := line(ctx, dir, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return none, err
	}
	if p.ExpectedHead == "" || head != p.ExpectedHead {
		return none, coded(proto.CodeConflict, "the branch has a new commit since the log was listed")
	}
	onto, err := commitOf(ctx, dir, p.Onto)
	if err != nil {
		return none, err
	}
	if _, err := gitx.ReadOnly(ctx, dir, "merge-base", "--is-ancestor", "--end-of-options", onto, head); err != nil {
		return none, coded(proto.CodeInvalid, "the branch checked out does not hold that commit")
	}
	span := onto + ".." + head
	if merges, err := line(ctx, dir, "rev-list", "--merges", "--end-of-options", span); err != nil {
		return none, err
	} else if merges != "" {
		return none, coded(proto.CodeInvalid, "a merge commit is among these commits; rebase them from a terminal")
	}
	list, err := line(ctx, dir, "rev-list", "--reverse", "--end-of-options", span)
	if err != nil {
		return none, err
	}
	if err := checkSteps(outputLines(list), p.Steps); err != nil {
		return none, err
	}
	if !p.Rewrite {
		if n, up := onUpstream(ctx, dir, outputLines(list)); n > 0 {
			return none, &proto.Error{Code: proto.CodeConflict, Detail: "rewrite",
				Message: fmt.Sprintf("%d of these commits are on %s already: the rewritten branch can only replace it there by a force push", n, up)}
		}
	}
	files, err := gitPath(ctx, dir, rebaseFiles)
	if err != nil {
		return none, err
	}
	if err := os.RemoveAll(files); err != nil {
		return none, err
	}
	if err := os.MkdirAll(files, 0o700); err != nil {
		return none, err
	}
	todo, err := writeTodo(ctx, dir, files, p.Steps)
	if err != nil {
		return none, err
	}
	// A full id, after --end-of-options.
	args := withBase(withRebase([]string{"rebase", "--interactive", "--no-autosquash", "--empty=keep", "--end-of-options", onto}))
	return stopped(ctx, dir, gitx.WriteIndexWithTodo(dir, todo, args...))
}

// checkSteps refuses steps that are not ids each once, in some order, with
// actions that make sense where they are.
func checkSteps(ids []string, steps []proto.RebaseStep) error {
	if len(steps) != len(ids) {
		return coded(proto.CodeInvalid, fmt.Sprintf("the rebase names %d commits, and the branch has %d after the one it starts from", len(steps), len(ids)))
	}
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	kept := false
	for _, s := range steps {
		if !want[s.Commit] {
			return coded(proto.CodeInvalid, "the rebase names a commit that is not on the branch after the one it starts from, or names one twice")
		}
		delete(want, s.Commit)
		switch s.Action {
		case proto.RebasePick:
		case proto.RebaseReword:
			if strings.TrimSpace(s.Message) == "" {
				return coded(proto.CodeInvalid, "a reworded commit needs a message")
			}
		case proto.RebaseSquash, proto.RebaseFixup:
			if !kept {
				return coded(proto.CodeInvalid, "the first commit kept cannot be squashed or fixed up: there is none before it")
			}
			if s.Message != "" {
				return coded(proto.CodeInvalid, "the message of a squash goes on the commit it is squashed into")
			}
		case proto.RebaseDrop:
			if s.Message != "" {
				return coded(proto.CodeInvalid, "a dropped commit has no message")
			}
		default:
			return coded(proto.CodeInvalid, "not a rebase action: "+string(s.Action))
		}
		kept = kept || s.Action != proto.RebaseDrop
	}
	return nil
}

// onUpstream counts the commits of ids that the branch's upstream holds, and
// names the upstream.
func onUpstream(ctx context.Context, dir string, ids []string) (int, string) {
	up := gitx.UpstreamOf(dir)
	if up == "" {
		return 0, ""
	}
	n := 0
	for _, id := range ids {
		if _, err := gitx.ReadOnly(ctx, dir, "merge-base", "--is-ancestor", "--end-of-options", id, "refs/remotes/"+up); err == nil {
			n++
		}
	}
	return n, up
}

// writeTodo writes git's todo list for steps under files, and a message file
// for each commit whose message changes, and returns the todo's path. A pick
// or reword starts a commit, and squashes and fixups after it are folded in
// with fixup; the commit's new message, when it has one, is then set by git
// commit --amend reading its file.
func writeTodo(ctx context.Context, dir, files string, steps []proto.RebaseStep) (string, error) {
	var todo strings.Builder
	var head *proto.RebaseStep
	var squashed []string
	n := 0
	finish := func() error {
		if head == nil || (head.Message == "" && len(squashed) == 0) {
			return nil
		}
		message := head.Message
		if message == "" {
			first, err := messageOf(ctx, dir, head.Commit)
			if err != nil {
				return err
			}
			message = strings.Join(append([]string{first}, squashed...), "\n\n")
		}
		n++
		name := filepath.Join(files, fmt.Sprintf("message-%d", n))
		if err := os.WriteFile(name, []byte(message), 0o600); err != nil {
			return err
		}
		// The path is the host's own, under the repository's git folder.
		if strings.ContainsAny(name, "'\n") {
			return coded(proto.CodeInvalid, "the repository's folder name cannot be given to git in a rebase")
		}
		fmt.Fprintln(&todo, amendLine(name))
		return nil
	}
	for i := range steps {
		s := &steps[i]
		switch s.Action {
		case proto.RebasePick, proto.RebaseReword:
			if err := finish(); err != nil {
				return "", err
			}
			head, squashed = s, nil
			fmt.Fprintf(&todo, "pick %s\n", s.Commit)
		case proto.RebaseSquash:
			m, err := messageOf(ctx, dir, s.Commit)
			if err != nil {
				return "", err
			}
			squashed = append(squashed, m)
			fmt.Fprintf(&todo, "fixup %s\n", s.Commit)
		case proto.RebaseFixup:
			fmt.Fprintf(&todo, "fixup %s\n", s.Commit)
		case proto.RebaseDrop:
			fmt.Fprintf(&todo, "drop %s\n", s.Commit)
		}
	}
	if err := finish(); err != nil {
		return "", err
	}
	path := filepath.Join(files, "todo")
	return path, os.WriteFile(path, []byte(todo.String()), 0o600)
}

// messageOf is a commit's message, without the blank lines around it.
func messageOf(ctx context.Context, dir, id string) (string, error) {
	return line(ctx, dir, "log", "-1", "--no-show-signature", "--format=%B", "--end-of-options", id)
}

// amendLine is the one exec line the host writes into a todo list: an amend
// that takes its message from file name.
func amendLine(name string) string {
	return "exec " + amendCommand + " '" + filepath.ToSlash(name) + "'"
}

// amendCommand is amendLine's command, without the file.
const amendCommand = "git commit --amend --quiet --allow-empty --no-verify -F"

// hostMessage matches the name of a message file the host writes.
var hostMessage = regexp.MustCompile(`^message-[0-9]+$`)

// checkResume refuses to go on with op when what git saved for it would run a
// program the host did not choose: an exec line in its todo list, or a merge
// strategy that is not one of git's own, which git runs as git merge-<name>
// and so as any alias of that name. Both are files in the repository that an
// agent, a script or an unpacked repository can write, and neither is a
// setting the write gate sees.
func checkResume(ctx context.Context, dir string, op proto.Operation) error {
	if err := checkTodo(ctx, dir, op); err != nil {
		return err
	}
	return checkStrategy(ctx, dir, op)
}

// gitStrategies are the merge strategies git has built in.
var gitStrategies = map[string]bool{"ort": true, "recursive": true, "resolve": true, "octopus": true, "ours": true, "subtree": true}

// checkStrategy refuses a saved strategy that is not one of gitStrategies:
// rebase-merge/strategy for a rebase, options.strategy in sequencer/opts for
// a cherry-pick or revert. The host never saves one.
func checkStrategy(ctx context.Context, dir string, op proto.Operation) error {
	var saved []string
	switch op {
	case proto.OperationRebase:
		text, err := readGitFile(ctx, dir, "rebase-merge/strategy", maxSequencerFile)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if s := strings.TrimSpace(text); s != "" {
			saved = append(saved, s)
		}
	case proto.OperationCherryPick, proto.OperationRevert:
		text, err := readGitFile(ctx, dir, "sequencer/opts", maxSequencerFile)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		// Read by hand, so a value written in a way this does not follow
		// (quoted, continued) is refused rather than missed.
		for _, m := range strategyKey.FindAllStringSubmatch(text, -1) {
			saved = append(saved, m[1])
		}
	}
	for _, s := range saved {
		if !gitStrategies[strings.TrimSpace(s)] {
			return coded(proto.CodeConflict, fmt.Sprintf("the %s was saved with the merge strategy %q, which is not one of git's own, and git would run it as a program. Abort it, or continue it from a terminal if you trust it", op, s))
		}
	}
	return nil
}

// maxSequencerFile is the largest todo list or option file read: a rebase of
// some hundred thousand commits.
const maxSequencerFile = 16 << 20

// strategyKey finds a strategy setting anywhere in sequencer/opts.
var strategyKey = regexp.MustCompile(`(?im)\bstrategy[ \t]*=[ \t]*([^\r\n]*)`)

// todoFiles are the lists git works through when an operation is continued.
var todoFiles = map[proto.Operation]string{
	proto.OperationRebase:     "rebase-merge/git-rebase-todo",
	proto.OperationCherryPick: "sequencer/todo",
	proto.OperationRevert:     "sequencer/todo",
}

// checkTodo refuses to go on with op when the list git would work through
// has a command to run that the host did not write. The list is a file in the
// repository, which an agent, a script or an unpacked repository can write,
// and git runs its exec lines through a shell; the repository's settings are
// checked elsewhere, but this is not a setting. Only the host's own amend,
// naming a message file in its own folder, may run.
func checkTodo(ctx context.Context, dir string, op proto.Operation) error {
	name, ok := todoFiles[op]
	if !ok {
		return nil
	}
	text, err := readGitFile(ctx, dir, name, maxSequencerFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	files, err := gitPath(ctx, dir, rebaseFiles)
	if err != nil {
		return err
	}
	for _, l := range outputLines(text) {
		l = strings.TrimSpace(l)
		f := strings.Fields(l)
		if len(f) == 0 || (f[0] != "exec" && f[0] != "x") {
			continue
		}
		if !hostAmend(l, files) {
			if len(l) > 200 {
				l = l[:200] + "..."
			}
			return coded(proto.CodeConflict, fmt.Sprintf("the %s's todo list runs a command Flockdeck did not write: %q. Abort it, or continue it from a terminal if you trust it", op, l))
		}
	}
	return nil
}

// hostAmend says whether line is amendLine, or git's short form of it, for a
// message file in files.
func hostAmend(line, files string) bool {
	m := hostAmendLine.FindStringSubmatch(line)
	if m == nil {
		return false
	}
	name := path.Base(m[1])
	return hostMessage.MatchString(name) && m[1] == filepath.ToSlash(filepath.Join(files, name))
}

// hostAmendLine matches amendLine, and git's short form of it, taking out the
// file.
var hostAmendLine = regexp.MustCompile(`^(?:exec|x) ` + regexp.QuoteMeta(amendCommand) + ` '([^']+)'$`)
