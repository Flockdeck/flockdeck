package vcs

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// fiveCommits adds five commits after the pushed first one, each adding its
// own file, and returns the first commit and the five.
func fiveCommits(t *testing.T, work string) (onto string, ids []string) {
	t.Helper()
	onto = git(t, work, "rev-parse", "HEAD")
	for _, n := range []string{"1", "2", "3", "4", "5"} {
		write(t, work, "f"+n+".txt", n+"\n")
		ids = append(ids, commitAll(t, work, "commit "+n))
	}
	return onto, ids
}

func rebase(dir, onto, head string, steps ...proto.RebaseStep) (proto.OperationResult, error) {
	return Rebase(ctx, dir, proto.RebaseParams{Onto: onto, Steps: steps, ExpectedHead: head})
}

func step(id string, action proto.RebaseAction, message ...string) proto.RebaseStep {
	return proto.RebaseStep{Commit: id, Action: action, Message: strings.Join(message, "")}
}

// One rebase reorders, rewords, squashes, fixes up and drops, and leaves the
// branch's files and the working tree as they should be.
func TestAnInteractiveRebaseReordersRewordsSquashesAndDrops(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	onto, c := fiveCommits(t, work)
	res, err := rebase(work, onto, c[4],
		step(c[1], proto.RebaseReword, "two, reworded\n\nwith a body"),
		step(c[0], proto.RebasePick),
		step(c[2], proto.RebaseSquash),
		step(c[3], proto.RebaseFixup),
		step(c[4], proto.RebaseDrop),
	)
	if err != nil || len(res.Conflicts) != 0 {
		t.Fatal(res, err)
	}
	if got := git(t, work, "log", "--format=%B%x00", "--reverse", onto+"..HEAD"); got != "two, reworded\n\nwith a body\n\x00\ncommit 1\n\ncommit 3\n\x00" {
		t.Errorf("messages %q", got)
	}
	if got := git(t, work, "show", "--name-only", "--format=", "HEAD"); got != "f1.txt\nf3.txt\nf4.txt" {
		t.Errorf("the squashed commit has %q", got)
	}
	if _, err := os.Stat(filepath.Join(work, "f5.txt")); err == nil {
		t.Error("the dropped commit's file is there")
	}
	if op := operationOf(t, work); op != "" {
		t.Errorf("%s left under way", op)
	}
	wantStatus(t, work)
}

// A message is given to git in a file, so nothing in it is run.
func TestARewordedMessageIsNeverRun(t *testing.T) {
	work, _ := repos(t)
	onto, c := fiveCommits(t, work)
	ran := filepath.ToSlash(filepath.Join(t.TempDir(), "ran"))
	// Redirections, which need no program on PATH.
	message := "x' ; echo ran > '" + ran + "' ; echo '\n$(echo ran > " + ran + ")"
	steps := []proto.RebaseStep{step(c[0], proto.RebaseReword, message)}
	for _, id := range c[1:] {
		steps = append(steps, step(id, proto.RebasePick))
	}
	if _, err := rebase(work, onto, c[4], steps...); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("the message was run")
	}
	if got := git(t, work, "show", "-s", "--format=%B", "HEAD~4"); !strings.HasPrefix(got, "x' ; echo ran") {
		t.Errorf("message %q", got)
	}
}

// Two commits that change the same lines, swapped, stop for the conflict as a
// rebase; an abort puts the branch back.
func TestAReorderThatConflictsStopsAndIsAborted(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	onto := git(t, work, "rev-parse", "HEAD")
	write(t, work, "a.txt", "two\n")
	first := commitAll(t, work, "two")
	write(t, work, "a.txt", "three\n")
	second := commitAll(t, work, "three")
	res, err := rebase(work, onto, second, step(second, proto.RebasePick), step(first, proto.RebasePick))
	if err != nil || len(res.Conflicts) != 1 || res.Conflicts[0].Path != "a.txt" {
		t.Fatal(res, err)
	}
	if op := operationOf(t, work); op != proto.OperationRebase {
		t.Fatalf("operation %q", op)
	}
	if err := Abort(ctx, work); err != nil {
		t.Fatal(err)
	}
	if got := git(t, work, "rev-parse", "HEAD"); got != second {
		t.Errorf("HEAD %s", got)
	}
}

func TestAnInteractiveRebaseIsRefused(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	onto, c := fiveCommits(t, work)
	all := func(action proto.RebaseAction) []proto.RebaseStep {
		var s []proto.RebaseStep
		for _, id := range c {
			s = append(s, step(id, action))
		}
		return s
	}
	picks := all(proto.RebasePick)
	for name, tc := range map[string]struct {
		head  string
		steps []proto.RebaseStep
		want  proto.Code
	}{
		"a head that moved":      {c[3], picks, proto.CodeConflict},
		"a commit left out":      {c[4], picks[1:], proto.CodeInvalid},
		"a commit twice":         {c[4], append(picks[:4:4], picks[0]), proto.CodeInvalid},
		"a squash first":         {c[4], append([]proto.RebaseStep{step(c[0], proto.RebaseSquash)}, picks[1:]...), proto.CodeInvalid},
		"a reword with no words": {c[4], append([]proto.RebaseStep{step(c[0], proto.RebaseReword, " ")}, picks[1:]...), proto.CodeInvalid},
		"an unknown action":      {c[4], all("edit"), proto.CodeInvalid},
	} {
		_, err := rebase(work, onto, tc.head, tc.steps...)
		if e := code(t, err, tc.want); e == nil {
			t.Errorf("%s: not refused", name)
		}
	}
	git(t, work, "config", "filter.x.smudge", "cat")
	_, err := rebase(work, onto, c[4], picks...)
	code(t, err, proto.CodeGit)
	git(t, work, "config", "--unset", "filter.x.smudge")

	// Once the first of them is on origin/main, rewriting it asks first.
	git(t, work, "push", "-q", "origin", c[0]+":refs/heads/main")
	git(t, work, "fetch", "-q", "origin")
	reworded := append([]proto.RebaseStep{step(c[0], proto.RebaseReword, "one, reworded")}, picks[1:]...)
	_, err = rebase(work, onto, c[4], reworded...)
	if e := code(t, err, proto.CodeConflict); e == nil || e.Detail != "rewrite" {
		t.Fatalf("rewriting a pushed commit: %v", err)
	}
	if got := git(t, work, "rev-parse", "HEAD"); got != c[4] {
		t.Fatalf("HEAD moved to %s", got)
	}
	if _, err := Rebase(ctx, work, proto.RebaseParams{Onto: onto, ExpectedHead: c[4], Rewrite: true, Steps: reworded}); err != nil {
		t.Fatal(err)
	}
	if got := git(t, work, "show", "-s", "--format=%s", "HEAD~4"); got != "one, reworded" {
		t.Errorf("subject %q", got)
	}
}

// A reword is a git commit that the rebase runs as an exec line, in a child
// git. The host's empty hooks folder reaches it through the -c settings git
// hands its children, so the repository's post-commit hook does not run, nor
// its post-rewrite hook after the rebase. A repository gpg.program is refused
// before the rebase starts, so the commit cannot sign with it.
func TestARewordRunsNoRepositoryHooksOrSigningProgram(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	onto, c := fiveCommits(t, work)
	marks := t.TempDir()
	hooks := filepath.Join(work, ".git", "hooks")
	for _, h := range []string{"post-commit", "post-rewrite", "pre-rebase"} {
		write(t, hooks, h, "#!/bin/sh\necho ran > '"+filepath.ToSlash(filepath.Join(marks, h))+"'\n")
		if err := os.Chmod(filepath.Join(hooks, h), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	res, err := rebase(work, onto, c[4], step(c[0], proto.RebaseReword, "one, reworded"),
		step(c[1], proto.RebasePick), step(c[2], proto.RebasePick), step(c[3], proto.RebasePick), step(c[4], proto.RebasePick))
	if err != nil || len(res.Conflicts) != 0 {
		t.Fatal(res, err)
	}
	if got := git(t, work, "log", "-1", "--format=%s", "HEAD~4"); !strings.HasPrefix(got, "one, reworded") {
		t.Fatalf("the reword did not happen: %q", got)
	}
	for _, h := range []string{"post-commit", "post-rewrite", "pre-rebase"} {
		if _, err := os.Stat(filepath.Join(marks, h)); err == nil {
			t.Errorf("the repository's %s hook ran", h)
		}
	}

	head := git(t, work, "rev-parse", "HEAD")
	program := filepath.Join(marks, "gpg.sh")
	write(t, marks, "gpg.sh", "#!/bin/sh\necho ran > '"+filepath.ToSlash(filepath.Join(marks, "gpg"))+"'\nexit 1\n")
	git(t, work, "config", "commit.gpgsign", "true")
	git(t, work, "config", "gpg.program", filepath.ToSlash(program))
	if _, err := rebase(work, onto, head, step(git(t, work, "rev-parse", "HEAD~4"), proto.RebaseReword, "again"),
		step(git(t, work, "rev-parse", "HEAD~3"), proto.RebasePick), step(git(t, work, "rev-parse", "HEAD~2"), proto.RebasePick),
		step(git(t, work, "rev-parse", "HEAD~1"), proto.RebasePick), step(head, proto.RebasePick)); err == nil {
		t.Error("a rebase went with a repository gpg.program set")
	}
	if _, err := os.Stat(filepath.Join(marks, "gpg")); err == nil {
		t.Error("the repository's gpg.program ran")
	}
	if got := git(t, work, "rev-parse", "HEAD"); got != head {
		t.Error("the refused rebase moved the branch")
	}
}

// A rebase whose todo list runs a command the host did not write, as one an
// agent started or one that came in with the repository, is not continued;
// it can still be aborted.
func TestContinueRefusesACommandTheHostDidNotWrite(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	head := git(t, work, "rev-parse", "HEAD")
	ran := filepath.ToSlash(filepath.Join(t.TempDir(), "ran"))
	gitDir := git(t, work, "rev-parse", "--absolute-git-dir")
	files := filepath.Join(gitDir, rebaseFiles)
	todo := filepath.Join(t.TempDir(), "todo")
	write(t, filepath.Dir(todo), "todo", "break\n")
	for _, line := range []string{
		"exec echo ran > '" + ran + "'",
		"x echo ran > '" + ran + "'",
		"  exec echo ran > " + ran,
		amendLine(filepath.Join(t.TempDir(), "message-1")) + " ; echo ran > '" + ran + "'",
		amendLine(filepath.Join(t.TempDir(), "message-1")),
		amendLine(filepath.Join(files, "notes")),
		amendLine(filepath.Join(files, "message-1")) + " ; echo ran > " + ran,
	} {
		if err := gitx.WriteIndexWithTodo(work, todo, "rebase", "--interactive", head); err != nil {
			t.Fatal(err)
		}
		// Written while the rebase is stopped, as anything in the repository can.
		write(t, filepath.Join(gitDir, "rebase-merge"), "git-rebase-todo", line+"\n")
		_, err := Continue(ctx, work)
		if _, serr := os.Stat(ran); serr == nil {
			t.Fatalf("%s ran", line)
		}
		if e := code(t, err, proto.CodeConflict); e == nil || !strings.Contains(e.Message, "did not write") {
			t.Errorf("%s: %v", line, err)
		}
		if err := Abort(ctx, work); err != nil {
			t.Fatal(err)
		}
		if op := operationOf(t, work); op != "" {
			t.Fatalf("%s left under way", op)
		}
	}
}

// A todo list too long to read whole is refused, not checked as far as it
// was read, which would miss a command after the cut.
func TestContinueRefusesATodoListTooLongToCheck(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	head := git(t, work, "rev-parse", "HEAD")
	ran := filepath.ToSlash(filepath.Join(t.TempDir(), "ran"))
	gitDir := git(t, work, "rev-parse", "--absolute-git-dir")
	todo := filepath.Join(t.TempDir(), "todo")
	write(t, filepath.Dir(todo), "todo", "break\n")
	if err := gitx.WriteIndexWithTodo(work, todo, "rebase", "--interactive", head); err != nil {
		t.Fatal(err)
	}
	padding := strings.Repeat("# a comment git skips\n", maxSequencerFile/22+1)
	write(t, filepath.Join(gitDir, "rebase-merge"), "git-rebase-todo", padding+"exec echo ran > '"+ran+"'\n")
	_, err := Continue(ctx, work)
	if _, serr := os.Stat(ran); serr == nil {
		t.Fatal("the command after the cut ran")
	}
	if e := code(t, err, proto.CodeConflict); e == nil || !strings.Contains(e.Message, "larger than Flockdeck reads") {
		t.Error(err)
	}
	if err := Abort(ctx, work); err != nil {
		t.Fatal(err)
	}
}

// The host's own todo, with the amend that sets a new message, goes on after
// a stop for conflicts.
func TestARewordThatStopsForAConflictIsContinued(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	onto := git(t, work, "rev-parse", "HEAD")
	write(t, work, "a.txt", "two\n")
	first := commitAll(t, work, "two")
	write(t, work, "a.txt", "three\n")
	second := commitAll(t, work, "three")
	res, err := rebase(work, onto, second, step(second, proto.RebaseReword, "three, first"), step(first, proto.RebasePick))
	if err != nil || len(res.Conflicts) != 1 {
		t.Fatal(res, err)
	}
	write(t, work, "a.txt", "three\n")
	git(t, work, "add", "a.txt")
	for {
		res, err = Continue(ctx, work)
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Conflicts) == 0 {
			break
		}
		write(t, work, "a.txt", "two\n")
		git(t, work, "add", "a.txt")
	}
	if got := git(t, work, "log", "--format=%s", onto+"..HEAD"); got != "two\nthree, first" {
		t.Errorf("log %q", got)
	}
}

// A merge strategy saved for a rebase or a cherry-pick is run by git as
// git merge-<name>, and so as an alias of that name: one that is not git's own
// is not continued.
func TestContinueRefusesAStrategyThatIsNotGits(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	ran := filepath.ToSlash(filepath.Join(t.TempDir(), "ran"))
	// A redirection, which needs no program on PATH.
	git(t, work, "config", "alias.merge-evil", "!echo ran > '"+ran+"'")
	gitDir := git(t, work, "rev-parse", "--absolute-git-dir")
	onto := git(t, work, "rev-parse", "HEAD")
	write(t, work, "a.txt", "two\n")
	first := commitAll(t, work, "two")
	write(t, work, "a.txt", "three\n")
	second := commitAll(t, work, "three")
	write(t, work, "b.txt", "b\n")
	third := commitAll(t, work, "b")

	resolve := func() {
		write(t, work, "a.txt", "resolved\n")
		git(t, work, "add", "a.txt")
	}
	refused := func(what string) {
		t.Helper()
		_, err := Continue(ctx, work)
		if _, serr := os.Stat(ran); serr == nil {
			t.Fatalf("%s: the strategy ran", what)
		}
		if e := code(t, err, proto.CodeConflict); e == nil || !strings.Contains(e.Message, "evil") {
			t.Errorf("%s: %v", what, err)
		}
		if err := Abort(ctx, work); err != nil {
			t.Fatal(err)
		}
	}

	res, err := rebase(work, onto, third, step(second, proto.RebasePick), step(first, proto.RebasePick), step(third, proto.RebasePick))
	if err != nil || len(res.Conflicts) == 0 {
		t.Fatal(res, err)
	}
	resolve()
	write(t, filepath.Join(gitDir, "rebase-merge"), "strategy", "evil\n")
	refused("rebase")

	git(t, work, "switch", "-q", "-c", "side", onto)
	write(t, work, "a.txt", "side\n")
	commitAll(t, work, "side")
	pick := exec.Command("git", "cherry-pick", second, third)
	pick.Dir = work
	if err := pick.Run(); err == nil {
		t.Fatal("the cherry-pick did not stop")
	}
	resolve()
	for _, opts := range []string{"[options]\n\tstrategy = evil\n", "[options]\n\tStrategy=\"ort\"\n"} {
		write(t, filepath.Join(gitDir, "sequencer"), "opts", opts)
		_, err := Continue(ctx, work)
		if e := code(t, err, proto.CodeConflict); e == nil {
			t.Errorf("%q: %v", opts, err)
		}
	}
	write(t, filepath.Join(gitDir, "sequencer"), "opts", "[options]\n\tstrategy = evil\n")
	refused("cherry-pick")
}
