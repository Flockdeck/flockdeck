package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/internal/sysproc"
)

// commandTimeout bounds a git invocation that only reads the local repository,
// so a hung command cannot freeze the UI thread.
const commandTimeout = 20 * time.Second

// networkTimeout bounds push, pull and fetch instead.
//
// Twenty seconds is nothing to a command that talks to a remote: a first push
// of a branch with any history behind it, a fetch of a repository nobody has
// cloned recently, or any of it over a link that is having a bad day. Killing
// those part way through and reporting a hang is worse than waiting, and
// nothing is waiting on them, since they run off the UI thread and tell the
// panel when they are done. Asking for a password is already refused outright,
// so the hang these guard against cannot happen here in the first place.
//
// A commit gets it too, for its hooks, which are just as free to take their time.
//
// It is a variable so a test can shorten it; nothing else assigns to it.
var networkTimeout = 10 * time.Minute

// worktreeTimeout bounds `git worktree add`, which writes out a whole working
// tree.
//
// That is no quick local read. A repository of thirty thousand files took
// longer than commandTimeout, and git killed at the deadline is not the end of
// it: the checkout runs in a child git starts, which goes on writing files
// after its parent has gone, and the worktree it leaves is registered, locked
// "initializing", with the new branch checked out in it, so that the branch
// cannot be deleted. Nothing is waiting on it (a fan-out makes its worktrees
// off the UI thread), so it is given as long as a push.
//
// It is a variable so a test can shorten it; nothing else assigns to it.
var worktreeTimeout = 10 * time.Minute

// pipeGrace is how long git's output is waited for once git has exited.
const pipeGrace = 2 * time.Second

// ownConfig goes ahead of every git command Flockdeck runs.
//
// core.fsmonitor may name a command, which git status then runs, and a
// repository's own .git/config can set it. Flockdeck reads the status of every
// checkout a pane is opened in, in the background, the moment the pane opens:
// a repository unpacked from an archive somebody sent had a command of its
// choosing run before anybody had looked at it, let alone told an agent to
// trust it. An empty value turns the monitor off: git since 2.36 reads it as
// false, and older git as no command at all, where "false" would be run as
// one.
//
// On Windows git also skips any path longer than 260 characters, without a
// word on stdout, unless core.longpaths is on: a file deep in a checkout was
// missing from its changes and could not be committed.
var ownConfig = ownConfigFor(runtime.GOOS)

func ownConfigFor(goos string) []string {
	cfg := []string{"-c", "core.fsmonitor="}
	if goos == "windows" {
		cfg = append(cfg, "-c", "core.longpaths=true")
	}
	return cfg
}

// noHooks points core.hooksPath at nowhere. It goes ahead of the commands that
// only read or tidy: status, diff, update-index, the radar's scratch index and
// the rest run hooks of their own (post-index-change, reference-transaction)
// that nobody asked for and that a repository can set. Commit, push, pull,
// fetch and worktree creation keep the repository's hooks, which run on
// purpose and are what the check before those buttons is about.
var noHooks = []string{"-c", "core.hooksPath=" + os.DevNull}

// hookRunners are the subcommands that run the repository's hooks.
var hookRunners = map[string]bool{"commit": true, "push": true, "pull": true, "fetch": true, "worktree": true}

// afterConfig drops the "-c key=value" pairs a caller put ahead of the
// subcommand, so what is left starts with the subcommand.
func afterConfig(args []string) []string {
	for len(args) >= 2 && args[0] == "-c" {
		args = args[2:]
	}
	return args
}

// configFor is what goes ahead of a git command's arguments.
func configFor(args []string) []string {
	cfg := append([]string{}, ownConfig...)
	if rest := afterConfig(args); len(rest) == 0 || !hookRunners[rest[0]] {
		cfg = append(cfg, noHooks...)
	}
	return cfg
}

// run executes git in dir and returns stdout.
func run(dir string, args ...string) (string, error) {
	out, _, err := runCapture(context.Background(), commandTimeout, dir, args...)
	return out, err
}

// runUntil is run for a command whose answer stops being wanted part way
// through, so that cancelling ctx kills the process rather than leaving it to
// finish work nobody will read.
func runUntil(ctx context.Context, dir string, args ...string) (string, error) {
	out, _, err := runCapture(ctx, commandTimeout, dir, args...)
	return out, err
}

// englishEnv makes git write its messages in English, for every command. The
// host reads git's own words: transientIndexError, runVerbose's sign-in and
// ssh explanations, and the window's reading of a refused push or checkout. A
// translated git says "Konnte Index-Datei nicht oeffnen" instead, which never
// matches. Only the messages are pinned: LC_ALL and LC_CTYPE stay as they are,
// because a clean filter git runs (Git LFS, a formatter) may need the user's
// character set. The window is in English, so git's words shown in it are too.
var englishEnv = []string{"LANGUAGE=C", "LC_MESSAGES=C"}

// envHook, when set by a test, is given the arguments and the environment of each
// git command just before it starts.
var envHook func(args, env []string)

// runIndex is runUntil for the commands that retryIndex asks again.
func runIndex(ctx context.Context, dir string, args ...string) (string, error) {
	var out bytes.Buffer
	_, err := runToEnv(ctx, commandTimeout, dir, nil, nil, &out, args...)
	if err != nil {
		return "", err
	}
	return out.String(), nil
}

// runVerbose returns what git said on both streams, under the network deadline.
//
// push, pull and fetch write their progress and their summary to stderr, so a
// caller that shows the user only stdout shows them nothing at all: stderr
// comes first because that is the order the two were written in. They are also
// the only commands here that talk to anything outside the machine, which is
// why they are the ones given the longer deadline.
func runVerbose(dir string, args ...string) (string, error) {
	var outb bytes.Buffer
	errText, err := runToEnv(context.Background(), networkTimeout, dir, batchSSH(dir), nil, &outb, append(slowRemote(dir), args...)...)
	out := outb.String()
	if err != nil {
		msg := err.Error()
		// A remote that wants a login, on a machine with no credential helper
		// to supply one, is refused a prompt here because there is no terminal
		// to type into, and git says only that it "could not read Username ...
		// terminal prompts disabled". Saying how to get past it is the useful
		// part: sign in once where git can ask.
		if strings.Contains(msg, "terminal prompts disabled") {
			return "", &gitError{"the remote " + quotedURL(msg) + "wants a login, and git cannot ask for one from inside Flockdeck. " +
				"Sign in once from a terminal in " + dir + " (git fetch will do), or set up a credential helper; the panel then uses the saved login."}
		}
		// ssh is kept from asking anything here (see batchSSH), and what it
		// says instead is its own shorthand followed by git's advice to check
		// the access rights. That is the wrong lead for a host it has simply
		// not been told to trust, or a key it could not unlock.
		if strings.Contains(msg, "Host key verification failed") && !strings.Contains(msg, "HOST IDENTIFICATION HAS CHANGED") {
			return "", &gitError{"ssh has not been told to trust " + unknownHost(msg) + "yet, and cannot ask whether to from inside Flockdeck. " +
				"Run git fetch once from a terminal in " + dir + " and answer yes when ssh asks; the panel then connects."}
		}
		// The low-speed limit slowRemote sets, or the user's own.
		if strings.Contains(strings.ToLower(msg), "operation too slow") {
			return "", &gitError{"the remote all but stopped sending, so git gave up. The remote or the network to it may be down: try again later."}
		}
		if strings.Contains(msg, "Permission denied (publickey") {
			return "", &gitError{"the remote refused the ssh key offered. If your key has a passphrase, ssh cannot ask for it from inside Flockdeck: " +
				"add it to your ssh agent (ssh-add) and try again. Otherwise the remote does not know this key; git fetch from a terminal in " +
				dir + " says more."}
		}
		return "", err
	}
	return withoutLogin(cleanProgress(errText + out)), nil
}

// loginInURL is the user, or user and password, in an address such as
// https://user:token@host.
var loginInURL = regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*://)[^\s/@'"]+@`)

// withoutLogin is git's message with the logins taken out of the addresses
// it names. git hides a remote's password, but names its user when it cannot
// ask for the password, and a token is often given as the user; what git runs
// for it, an LFS filter or a hook, may name the whole login.
func withoutLogin(msg string) string { return loginInURL.ReplaceAllString(msg, "${1}") }

// lowSpeedLimit and lowSpeedTime end a transfer over http that has slowed to
// under lowSpeedLimit bytes a second for lowSpeedTime seconds. git has no such
// limit of its own, so a remote that answered and then stalled held push,
// pull or fetch for all of networkTimeout. Variables, for a test.
var lowSpeedLimit, lowSpeedTime = "1000", "60"

// slowRemote is the config that sets the low-speed limit, unless the user set
// one, in the environment or in git's config, for every remote or one.
func slowRemote(dir string) []string {
	for _, name := range []string{"GIT_HTTP_LOW_SPEED_LIMIT", "GIT_HTTP_LOW_SPEED_TIME"} {
		if _, ok := os.LookupEnv(name); ok {
			return nil
		}
	}
	if set, err := run(dir, "config", "--get-regexp", `^http\..*lowspeed(limit|time)$`); err == nil && strings.TrimSpace(set) != "" {
		return nil
	}
	return []string{"-c", "http.lowSpeedLimit=" + lowSpeedLimit, "-c", "http.lowSpeedTime=" + lowSpeedTime}
}

// batchSSH is the environment push, pull and fetch are given so that ssh
// cannot stop to ask a question.
//
// GIT_TERMINAL_PROMPT stops only git's own prompts. ssh opens the terminal
// itself to ask whether to trust a host it has not seen, or for a key's
// passphrase, so a run started from a terminal was asked there, where nobody
// was looking, and waited all of networkTimeout for an answer. BatchMode makes
// ssh fail at once instead, saying why.
//
// A user who has chosen an ssh command of their own keeps it: GIT_SSH_COMMAND
// or GIT_SSH in the environment, or core.sshCommand in git's config, which is
// often what names the key a repository needs and which GIT_SSH_COMMAND would
// override. The config is asked here, one short local git process ahead of a
// command that goes out to the network, rather than ahead of every status.
func batchSSH(dir string) []string {
	for _, name := range []string{"GIT_SSH_COMMAND", "GIT_SSH"} {
		if _, ok := os.LookupEnv(name); ok {
			return nil
		}
	}
	if cmd, err := run(dir, "config", "--get", "core.sshCommand"); err == nil && strings.TrimSpace(cmd) != "" {
		return nil
	}
	return []string{"GIT_SSH_COMMAND=ssh -o BatchMode=yes"}
}

// quotedURL picks the address out of git's "could not read Username for
// 'https://…'", with a space after it, or "" when there is none to pick.
func quotedURL(msg string) string {
	_, rest, ok := strings.Cut(msg, " for '")
	if !ok {
		return ""
	}
	url, _, ok := strings.Cut(rest, "'")
	if !ok || url == "" {
		return ""
	}
	return url + " "
}

// cleanProgress collapses git's in-place progress lines ("Writing objects:
// 33%\rWriting objects: 100%, done.") down to the state they finished in.
func cleanProgress(s string) string {
	var kept []string
	for _, line := range strings.Split(s, "\n") {
		if i := strings.LastIndex(line, "\r"); i >= 0 {
			line = line[i+1:]
		}
		if strings.TrimSpace(line) != "" {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}

// runCapture executes git in dir and returns stdout and stderr separately.
func runCapture(parent context.Context, timeout time.Duration, dir string, args ...string) (string, string, error) {
	var out bytes.Buffer
	errText, err := runTo(parent, timeout, dir, nil, &out, args...)
	if err != nil {
		return "", "", err
	}
	return out.String(), errText, nil
}

// output is where runTo puts what git writes to stdout. It is read back only
// for an error message, when git explained itself there instead of on stderr.
type output interface {
	io.Writer
	String() string
}

// runTo is runCapture with stdout going to out, for a caller that means to
// keep only part of it; stderr is returned.
func runTo(parent context.Context, timeout time.Duration, dir string, in io.Reader, out output, args ...string) (string, error) {
	return runToEnv(parent, timeout, dir, nil, in, out, args...)
}

// gitEnv is the environment every git command is started with: this process's,
// without the variables that name a repository's files, then extra. Git
// itself clears them when it moves to another repository, as a hook does: a
// GIT_DIR or GIT_WORK_TREE that Flockdeck was started under, from a hook or a
// shell inside a rebase, would point every command at that repository rather
// than the checkout, and a GIT_INDEX_FILE every status, diff and refresh at an
// index that is not the checkout's, and the lock this code looks for at the
// wrong file. The scratch index and objects of a snapshot are given by extra,
// deliberately. The user's GIT_CONFIG_COUNT settings are kept.
//
// No git started here has a terminal, so none may open an editor: one that
// did (rebase --continue, merge --continue) would wait for it until its
// deadline, and the repository's own config could name any program as one.
// GIT_EDITOR=: tells git to take the message as it is, and wins over an editor
// this process's environment or the repository names; GIT_SEQUENCE_EDITOR=:
// does the same for a rebase's list of commits, which sequence.editor names
// ahead of GIT_EDITOR.
// repositoryVars are those of git rev-parse --local-env-vars that say where
// a repository's files are.
var repositoryVars = []string{
	"GIT_DIR", "GIT_WORK_TREE", "GIT_IMPLICIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_PREFIX",
	"GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES",
	"GIT_SHALLOW_FILE", "GIT_GRAFT_FILE",
}

func gitEnv(extra []string) []string {
	var env []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if slices.ContainsFunc(repositoryVars, func(v string) bool { return strings.EqualFold(v, name) }) {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "GIT_EDITOR=:", "GIT_SEQUENCE_EDITOR=:")
	env = append(env, englishEnv...)
	return append(env, extra...)
}

// runToEnv is runTo with env added to what git is given, for the commands
// that go out to the network (see batchSSH).
func runToEnv(parent context.Context, timeout time.Duration, dir string, env []string, in io.Reader, out output, args ...string) (string, error) {
	// An empty Dir does not mean "no repository" to exec: it means the
	// directory this process happens to be running in. Flockdeck is often
	// started from inside a checkout of something, so a caller that lost track
	// of which working tree it meant (a review panel opened with no project
	// open, a pane whose directory never got set) would have been answered
	// with a real status for an entirely unrelated repository, and shown it as
	// though it were the project's.
	if strings.TrimSpace(dir) == "" {
		return "", fmt.Errorf("git %s: no working tree was named", strings.Join(args, " "))
	}
	if err := farGitDir(dir); err != nil {
		return "", fmt.Errorf("%s: %w", gitLabel(args), err)
	}

	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	if rest := afterConfig(args); len(rest) == 0 || !networkCommands[rest[0]] {
		leave, err := gate.enter(ctx, isBackground(parent))
		if err != nil {
			if ctx.Err() == context.DeadlineExceeded && parent.Err() == nil {
				return "", &timeoutError{msg: fmt.Sprintf("%s: gave up after %s", gitLabel(args), timeout)}
			}
			return "", fmt.Errorf("%s: %w", gitLabel(args), err)
		}
		defer leave()
	}
	if gitHook != nil {
		if err := gitHook(ctx, args); err != nil {
			if ctx.Err() == context.DeadlineExceeded {
				return "", &timeoutError{msg: fmt.Sprintf("%s: gave up after %s", gitLabel(args), timeout)}
			}
			return "", &commandError{msg: gitLabel(args) + ": " + err.Error(), err: err, full: err.Error()}
		}
	}

	var errb bytes.Buffer
	ended, err := launch(ctx, dir, env, in, out, &errb, args)
	if err != nil && !ended && ctx.Err() == nil && outOfMemoryAtStart(err, errb.String()) && out.String() == "" && rewound(in) {
		// Nothing was done: git, or the process for it, never got going.
		select {
		case <-time.After(memoryPause):
			errb.Reset()
			ended, err = launch(ctx, dir, env, in, out, &errb, args)
		case <-ctx.Done():
		}
	}
	if errors.Is(err, exec.ErrWaitDelay) {
		// git finished, and succeeded; only something it left running in the
		// background was still holding its output, which git had long since
		// finished writing.
		err = nil
	}
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return "", &timeoutError{msg: fmt.Sprintf("%s: gave up after %s", gitLabel(args), timeout)}
		}
		if parent.Err() != nil {
			// Which command was running when the caller's own time ran out is said, for
			// the caller that logs it; errors.Is still finds the context's error.
			return "", fmt.Errorf("%s: %w", gitLabel(args), parent.Err())
		}
		// Some git subcommands explain themselves on stdout rather than stderr
		// ("nothing to commit" is the one people hit), so fall back to it
		// before showing a bare "exit status 1".
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = strings.TrimSpace(out.String())
		}
		if msg == "" && errors.Is(err, exec.ErrNotFound) {
			msg = NoGitFix
		}
		if msg == "" {
			msg = err.Error()
		}
		// Whatever the command: an LFS filter in a checkout, a submodule or a
		// hook can name a remote with its login as well as push can.
		msg = withoutLogin(msg)
		return "", &commandError{msg: fmt.Sprintf("%s: %s", gitLabel(args), firstLines(withoutHints(msg), 5)), err: err, full: msg}
	}
	return errb.String(), nil
}

// NoGitFix is what a command says when there is no git to run.
const NoGitFix = "git was not found. Install git and make sure it is on PATH, then restart Flockdeck."

// launch is startGit; a test starts git another way.
var launch = startGit

// startGit runs git once, its stderr to errb, and says whether it was ended
// at the deadline rather than finishing.
func startGit(ctx context.Context, dir string, env []string, in io.Reader, out output, errb *bytes.Buffer, args []string) (ended bool, err error) {
	cmd := exec.CommandContext(ctx, "git", append(configFor(args), args...)...)
	cmd.Dir = dir
	// Flockdeck on Windows is a GUI program with no console of its own, so
	// without this every one of these would open a terminal window, and the
	// branch labels alone run one per checkout every fifteen seconds.
	sysproc.NoWindow(cmd)
	// Nothing here has a terminal to answer on, so a command that would ask
	// for a password has to fail instead of sitting until the timeout. Giving
	// up the optional index lock also keeps the status polling of several
	// panes from colliding with an agent's own commit.
	cmd.Env = gitEnv(env)
	if envHook != nil {
		envHook(args, cmd.Env)
	}
	cmd.Stdin = in
	cmd.Stdout = out
	cmd.Stderr = errb
	// The deadline kills git and, on Unix, nothing git started. A hook, an ssh
	// or a credential helper still holding the output pipes kept Run waiting
	// for them regardless, so a push given up on after ten minutes went on
	// being waited for until whatever it was stuck on let go, if it ever did.
	// This stops waiting for the pipes that long after git itself has gone.
	cmd.WaitDelay = pipeGrace
	// On Windows the process started is often a wrapper around git rather
	// than git, and ending it alone left git running; the tree is what ends
	// the lot (see tree_windows.go).
	tree := newTree()
	// ended is set by Cancel. exec has finished with Cancel by the time Wait
	// returns, and it is only read after that. A git that finished on its own
	// just as the deadline passed was not ended, and whatever it left running
	// is not waited for.
	cmd.Cancel = func() error {
		ended = true
		tree.end()
		return cmd.Process.Kill()
	}
	err = sysproc.StartError(runtime.GOOS, dir, tree.start(cmd))
	if err == nil {
		err = cmd.Wait()
	}
	tree.settle(ended)
	return ended, err
}

// commandError is a git command that ran and failed, with the message the
// callers have always been given. Unwrap finds the *exec.ExitError under it,
// for the caller whose answer is in the exit code: merge-tree exits 1 for
// "conflicts", which is a result and not a failure.
type commandError struct {
	msg string
	err error
	// full is everything git said, where msg has only its first lines.
	full string
}

func (e *commandError) Error() string { return e.msg }
func (e *commandError) Unwrap() error { return e.err }

// gitLabel names a command for an error message by its subcommand ("git
// worktree add", "git push") rather than by its whole argument list. The
// arguments carry absolute paths and whole commit messages, and in a toast
// they came before, and crowded out, what git had actually said.
func gitLabel(args []string) string {
	words := []string{"git"}
	for _, a := range afterConfig(args) {
		if strings.HasPrefix(a, "-") || len(words) == 3 {
			break
		}
		words = append(words, a)
	}
	// Every message starts with it, a timeout's too, so an address with a
	// login among the words loses it here.
	return withoutLogin(strings.Join(words, " "))
}

// withoutHints drops git's advice when there is anything else to say.
//
// The advice comes first and runs long, so the lines kept for a toast were all
// of it: a pull that could not fast-forward was reported as four lines of
// "hint:", with the "fatal: Not possible to fast-forward" that said what had
// happened cut off below them.
//
// git's "fatal: " goes too. The toast is already an error, and the word only
// stands between the reader and what went wrong.
//
// So does who owns what, in git's refusal of a repository that belongs to
// another user. On Windows it names the owner and the current user, a SID on a
// line of its own under each. Those four lines came before the line that is
// the way past it, `git config --global --add safe.directory`, and pushed it
// out of the toast.
func withoutHints(msg string) string {
	var kept []string
	owner := false // the line before was one of the ownership report's headings
	for _, line := range strings.Split(msg, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "hint:"):
		case strings.HasSuffix(trimmed, "is owned by:") || trimmed == "but the current user is:":
			owner = true
			continue
		case owner && strings.HasPrefix(line, "\t"):
		default:
			kept = append(kept, strings.TrimPrefix(line, "fatal: "))
		}
		owner = false
	}
	if len(kept) == 0 {
		return msg
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}

// firstLines keeps an error message short enough to sit in a toast: git can
// answer with a dozen lines of advice, of which the first few carry the point.
//
// Blank lines are left out rather than counted. git spaces its longer answers
// out with them, and a commit with no identity set kept "Author identity
// unknown", "*** Please tell me who you are." and two blank lines, but not the
// two commands that would fix it.
func firstLines(msg string, n int) string {
	var lines []string
	for _, line := range strings.Split(msg, "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) <= n {
		return strings.Join(lines, "\n")
	}
	return strings.Join(lines[:n], "\n") + "\n…"
}

type gitError struct{ msg string }

func (e *gitError) Error() string { return e.msg }

// timeoutError is a command given up on at its deadline. errors.Is finds
// context.DeadlineExceeded in it, so a caller can tell a checkout that did not
// answer in time (whose last answer is now of unknown age) from one that
// answered with an error, such as no longer being a repository.
type timeoutError struct {
	msg string
}

func (e *timeoutError) Error() string { return e.msg }
func (e *timeoutError) Unwrap() error { return context.DeadlineExceeded }

// gitHook, when set, is called before each git command is started, with the
// command's own context and arguments. An error it returns is the command's
// failure, and git is not run. It is for tests that need a command to fail the way
// a real one rarely does, or to hang until its deadline; nothing sets it otherwise.
var gitHook func(ctx context.Context, args []string) error
