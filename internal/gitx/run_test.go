package gitx

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestDeadlineHoldsWhenAChildKeepsTheOutputOpen is about what git starts
// rather than git itself. The deadline kills git; a hook or an ssh it left
// running still holds the pipes git wrote to, and waiting for those to close
// used to outlast the deadline by as long as the child cared to run.
func TestDeadlineHoldsWhenAChildKeepsTheOutputOpen(t *testing.T) {
	t.Parallel()
	if !gitAvailable() {
		t.Skip("git is not installed")
	}
	// The child is left running on purpose, and Windows will not delete a
	// directory a process is working in, so this one is not t.TempDir, whose
	// cleanup failing fails the test. It goes when it can.
	dir, err := os.MkdirTemp("", "gitx-hang-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	start := time.Now()
	_, _, err = runCapture(context.Background(), time.Second, dir,
		"-c", "alias.hang=!sleep 15", "hang")
	if err == nil || !strings.Contains(err.Error(), "gave up") {
		t.Fatalf("err = %v, want the deadline reported", err)
	}
	if took := time.Since(start); took > 8*time.Second {
		t.Fatalf("returned after %s, long past a 1s deadline", took)
	}
}

// TestErrorsKeepTheLineThatSaysWhatHappened: git's advice comes first and
// runs long, and the few lines kept for a toast were all advice.
func TestErrorsKeepTheLineThatSaysWhatHappened(t *testing.T) {
	t.Parallel()
	pull := "hint: Diverging branches can't be fast-forwarded, you need to either:\n" +
		"hint:\nhint: \tgit merge --no-ff\nhint:\nhint: or:\nhint:\nhint: \tgit rebase\n" +
		"hint:\nhint: Disable this message with \"git config set advice.diverging false\"\n" +
		"fatal: Not possible to fast-forward, aborting."
	if got := firstLines(withoutHints(pull), 5); got != "Not possible to fast-forward, aborting." {
		t.Errorf("pull failure reads %q", got)
	}
	if only := "hint: nothing but advice"; withoutHints(only) != only {
		t.Errorf("a message that is all advice should be kept whole, got %q", withoutHints(only))
	}
}

// TestARepositoryOfAnotherUsersKeepsTheWayPast: git refuses a repository that
// belongs to another user (a drive formatted elsewhere, a clone made as an
// administrator), and on Windows says who owns it and who is asking, a SID
// under each, before the command that lets it through. The lines kept for a
// toast were the report, and the command was cut off.
func TestARepositoryOfAnotherUsersKeepsTheWayPast(t *testing.T) {
	t.Parallel()
	refusal := "fatal: detected dubious ownership in repository at 'D:/work/api'\n" +
		"'D:/work/api' is owned by:\n\t'S-1-5-32-544'\n" +
		"but the current user is:\n\t'S-1-5-21-1004336348-1177238915-682003330-1001'\n" +
		"To add an exception for this directory, call:\n\n" +
		"\tgit config --global --add safe.directory D:/work/api"
	got := firstLines(withoutHints(refusal), 5)
	if !strings.Contains(got, "git config --global --add safe.directory D:/work/api") {
		t.Errorf("the refusal reads %q, without the command that gets past it", got)
	}
	if strings.Contains(got, "S-1-5") {
		t.Errorf("the refusal still spends its lines on who owns what: %q", got)
	}
}

// TestErrorsSkipBlankLines: git spaces its longer answers out, and the blank
// lines used up the few a toast has room for.
func TestErrorsSkipBlankLines(t *testing.T) {
	t.Parallel()
	identity := "Author identity unknown\n\n*** Please tell me who you are.\n\nRun\n\n" +
		"  git config --global user.email \"you@example.com\"\n" +
		"  git config --global user.name \"Your Name\"\n\n" +
		"to set your account's default identity.\n"
	if got := firstLines(identity, 5); !strings.Contains(got, "user.name") {
		t.Errorf("identity failure reads %q, want the commands that fix it", got)
	}
}

// TestHeadWriterKeepsOnlyWhatIsShown: a diff of tens of megabytes was held
// whole to be cut down to the few hundred kilobytes the panel is sent.
func TestHeadWriterKeepsOnlyWhatIsShown(t *testing.T) {
	t.Parallel()
	w := &headWriter{limit: 10}
	for range 1000 {
		w.Write([]byte("0123456789abcdef"))
	}
	if w.String() != "0123456789" || w.total != 16000 || cap(w.head) > 64 {
		t.Errorf("kept %q (cap %d) of %d bytes; want the first 10 of 16000", w.String(), cap(w.head), w.total)
	}
}

// TestErrorsNameTheCommandNotItsArguments: a toast led with the whole
// argument list, absolute paths and all, before what git said was wrong.
func TestErrorsNameTheCommandNotItsArguments(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"commit", "-m", "a long message"}, "git commit"},
		{[]string{"worktree", "remove", "--force", "--", "/some/path"}, "git worktree remove"},
		{[]string{"push", "--set-upstream", "origin", "main"}, "git push"},
		{[]string{"-c", "k=v", "status"}, "git status"},
	} {
		if got := gitLabel(tc.args); got != tc.want {
			t.Errorf("gitLabel(%q) = %q, want %q", tc.args, got, tc.want)
		}
	}
}

// git started here has no terminal, so an editor it opened would wait until
// the deadline. One named by this process's environment or by the repository
// is never used.
func TestGitNeverOpensAnEditor(t *testing.T) {
	if !gitAvailable() {
		t.Skip("git is not installed")
	}
	t.Setenv("GIT_EDITOR", "vi")
	dir := t.TempDir()
	if _, err := run(dir, "init", "-q"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_SEQUENCE_EDITOR", "vi")
	for _, key := range []string{"core.editor", "sequence.editor"} {
		if _, err := run(dir, "config", key, "vi"); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"GIT_EDITOR", "GIT_SEQUENCE_EDITOR"} {
		if got, err := run(dir, "var", name); err != nil || strings.TrimSpace(got) != ":" {
			t.Errorf("git's %s is %q (%v), want :", name, got, err)
		}
	}
}

// A rebase's todo is the file the caller wrote, and a path git could not be
// given in its shell is refused before git starts.
func TestARebaseTakesItsTodoFromTheCallersFile(t *testing.T) {
	t.Parallel()
	if !gitAvailable() {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.name", "T"}, {"config", "user.email", "t@example.com"}, {"commit", "-q", "--allow-empty", "-m", "one"}, {"commit", "-q", "--allow-empty", "-m", "two"}} {
		if _, err := run(dir, args...); err != nil {
			t.Fatal(err)
		}
	}
	todo := filepath.Join(t.TempDir(), "todo")
	if err := os.WriteFile(todo, []byte("drop HEAD\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteIndexWithTodo(dir, todo, "rebase", "--interactive", "HEAD~1"); err != nil {
		t.Fatal(err)
	}
	if got, _ := run(dir, "log", "--format=%s"); strings.TrimSpace(got) != "one" {
		t.Errorf("log %q", got)
	}
	if err := WriteIndexWithTodo(dir, filepath.Join(t.TempDir(), "it's"), "rebase", "--interactive", "HEAD"); err == nil {
		t.Error("a path with a quote was given to git")
	}
}

// With no git on PATH every command failed with Go's own words, `exec: "git":
// executable file not found in %PATH%`, which a new user saw on the first
// project they opened. It says what is missing and what to do.
func TestNoGitOnPathSaysToInstallIt(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	_, err := run(t.TempDir(), "status")

	if err == nil {
		t.Fatal("git ran with no git on PATH")
	}
	if msg := err.Error(); msg != "git status: "+NoGitFix || strings.Contains(msg, "exec:") {
		t.Errorf("err = %q", msg)
	}
}

// git's messages are read by the host and the window (a refused push, a
// checkout over changes, a login git could not ask for), so every command,
// a push's included, is told to speak English whatever the user's language;
// the character set is left as the user has it.
func TestEveryGitCommandSpeaksEnglishAndKeepsTheCharacterSet(t *testing.T) {
	t.Setenv("LANGUAGE", "de")
	t.Setenv("LC_MESSAGES", "de_DE.UTF-8")
	t.Setenv("LC_CTYPE", "de_DE.UTF-8")
	seen := map[string][]string{}
	// Keyed by the command, after the -c settings a network command is given.
	envHook = func(args, env []string) { seen[strings.Join(afterConfig(args), " ")] = env }
	t.Cleanup(func() { envHook = nil })
	dir := t.TempDir()
	_, _ = run(dir, "version")
	_, _ = runVerbose(dir, "push")
	if seen["version"] == nil || seen["push"] == nil {
		t.Fatalf("saw %v, want version and push among them", seen)
	}
	for cmd, env := range seen {
		last := map[string]string{}
		for _, kv := range env {
			k, v, _ := strings.Cut(kv, "=")
			last[k] = v
		}
		if last["LANGUAGE"] != "C" || last["LC_MESSAGES"] != "C" {
			t.Errorf("git %s: LANGUAGE=%q LC_MESSAGES=%q, want C", cmd, last["LANGUAGE"], last["LC_MESSAGES"])
		}
		if last["LC_CTYPE"] != "de_DE.UTF-8" {
			t.Errorf("git %s: LC_CTYPE=%q, want the user's", cmd, last["LC_CTYPE"])
		}
	}
}
