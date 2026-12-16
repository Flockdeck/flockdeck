package claude

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/hostwait"
	"github.com/jmwri/flockdeck/ide/internal/provider"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/sysproc"
)

// minVersion is the oldest Claude Code whose hooks give the status. It is also
// the first that starts a hook as a program and arguments, with no shell.
var minVersion = [3]int{2, 1, 269}

// SetupURL is where Claude Code's install and sign-in steps are.
const SetupURL = "https://code.claude.com/docs/en/setup"

// MinVersion is minVersion as people read it.
var MinVersion = fmt.Sprintf("%d.%d.%d", minVersion[0], minVersion[1], minVersion[2])

// Supports reports whether Flockdeck runs the Claude Code version given, as
// `claude --version` prints it.
func Supports(version string) bool { return atLeast(version, minVersion) }

// optionsVersion is the Claude Code --effort and a fork (--resume with
// --fork-session and --session-id) were checked with. An older one may not
// have them, so they are refused before it is run.
var optionsVersion = [3]int{2, 1, 341}

type versionCache struct {
	sync.Mutex
	exe     string
	stamp   string // the size and modification time of exe when it was read
	version string
	// read runs `exe --version`; tests replace it.
	read func(ctx context.Context, exe string) (string, error)
}

// stampOf changes when the program at exe is replaced, as `claude update`
// does in place.
func stampOf(exe string) string {
	fi, err := os.Stat(exe)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d %d", fi.Size(), fi.ModTime().UnixNano())
}

func readVersion(ctx context.Context, exe string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, hostwait.Long)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "--version")
	cmd.Env = append(os.Environ(), sysproc.NoCwdSearch)
	sysproc.NoWindow(cmd)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// NotFoundFix is what to do when the host cannot find Claude Code. The
// folders its installers put it in are looked in at each check, so an
// install after the host started needs no restart.
var NotFoundFix = fmt.Sprintf("Install Claude Code from %s, then check again.", SetupURL)

// numberOf is the version number `claude --version` printed, without the
// " (Claude Code)" after it.
func numberOf(version string) string {
	n, _, _ := strings.Cut(strings.TrimSpace(version), " ")
	return n
}

// UpdateFix is the way past a Claude Code too old to run.
const UpdateFix = "Run claude update in a terminal, then try again."

// findProgram is the program name names, found on PATH. For claude, the
// default, the folders its installers use are looked in too, at each call:
// a host started before the install does not have them on its PATH.
func findProgram(name string) (string, error) {
	if name == "" {
		name = "claude"
	}
	exe, err := exec.LookPath(name)
	if err == nil || name != "claude" {
		return exe, err
	}
	for _, dir := range installDirs(runtime.GOOS) {
		// On Windows, LookPath tries PATHEXT's endings: npm's claude.cmd, the installer's claude.exe.
		if found, lerr := exec.LookPath(filepath.Join(dir, "claude")); lerr == nil {
			return found, nil
		}
	}
	return "", err
}

// brewDirs are Homebrew's folders on macOS: Apple silicon's, then Intel's.
var brewDirs = []string{"/opt/homebrew/bin", "/usr/local/bin"}

// installDirs are where Claude Code's installers put claude: the native
// installer's ~/.local/bin, npm's global folder, and on macOS Homebrew's.
func installDirs(goos string) []string {
	var dirs []string
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".local", "bin"))
	}
	if appData := os.Getenv("APPDATA"); goos == "windows" && appData != "" {
		dirs = append(dirs, filepath.Join(appData, "npm"))
	}
	if prefix := npmPrefix(); prefix != "" {
		// npm puts programs in the prefix itself on Windows, in its bin elsewhere.
		if goos != "windows" {
			prefix = filepath.Join(prefix, "bin")
		}
		dirs = append(dirs, prefix)
	}
	if goos == "darwin" {
		dirs = append(dirs, brewDirs...)
	}
	return dirs
}

// npmPrefix is npm's global prefix, or "" without npm. Read once: it runs
// npm. Tests replace it.
var npmPrefix = sync.OnceValue(func() string {
	npm, err := exec.LookPath("npm")
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, npm, "prefix", "-g")
	cmd.Env = append(os.Environ(), sysproc.NoCwdSearch)
	sysproc.NoWindow(cmd)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
})

// program finds claude and refuses one too old to report its state.
func (m *Manager) program(ctx context.Context) (string, error) {
	exe, err := findProgram(m.o.Program)
	if err != nil {
		return "", api.Errorf(proto.CodeClaude, "Claude Code was not found. %s", NotFoundFix)
	}
	m.version.Lock()
	defer m.version.Unlock()
	stamp := stampOf(exe)
	if m.version.exe == exe && m.version.stamp == stamp && atLeast(m.version.version, minVersion) {
		return exe, nil
	}
	read := m.version.read
	if read == nil {
		read = readVersion
	}
	version, err := read(ctx, exe)
	if version == "" {
		m.o.Log.Printf("claude: --version: %v", err)
		return "", api.Errorf(proto.CodeClaude, "could not read Claude Code's version")
	}
	if !atLeast(version, minVersion) {
		return "", api.Errorf(proto.CodeClaude, "Claude Code %s is too old; %s or later is needed. %s", shorten(numberOf(version)), MinVersion, UpdateFix)
	}
	m.version.exe, m.version.stamp, m.version.version = exe, stamp, version
	return exe, nil
}

// runsAtLeast says whether the Claude Code program found last is min or
// newer.
func (m *Manager) runsAtLeast(min [3]int) bool {
	m.version.Lock()
	defer m.version.Unlock()
	return atLeast(m.version.version, min)
}

// atLeast reads a version as `claude --version` prints it.
func atLeast(version string, min [3]int) bool {
	field, _, _ := strings.Cut(version, " ")
	parts := strings.SplitN(field, ".", 3)
	if len(parts) != 3 {
		return false
	}
	var got [3]int
	for i, part := range parts {
		if end := strings.IndexFunc(part, func(r rune) bool { return r < '0' || r > '9' }); end >= 0 {
			part = part[:end]
		}
		n, err := strconv.Atoi(part)
		if err != nil {
			return false
		}
		got[i] = n
	}
	return slices.Compare(got[:], min[:]) >= 0
}

// markers say the host itself was started inside a Claude Code session, which
// a new one must not believe about itself, nor be handed that session's
// messaging socket and token. Settings the user may have set for sign-in or
// configuration (ANTHROPIC_*, CLAUDE_CONFIG_DIR and the like) are kept.
var markers = []string{
	"CLAUDECODE", "CLAUDE_CODE_ENTRYPOINT", "CLAUDE_CODE_SESSION_ID", "CLAUDE_CODE_CHILD_SESSION",
	"CLAUDE_CODE_SSE_PORT", "CLAUDE_CODE_SESSION_ACCESS_TOKEN",
	"CLAUDE_CODE_MESSAGING_SOCKET", "CLAUDE_CODE_MESSAGING_TOKEN", "CLAUDE_PID",
	"CLAUDE_CODE_CHILD_NOTES_DIR", "CLAUDE_CODE_SESSION_ATTENDED",
	"CLAUDE_CODE_STARTER_READS_FOLDER_SETTINGS", "CLAUDE_CODE_EXECPATH",
	"CLAUDE_EFFORT", "AI_AGENT", envToken, envLaunch,
}

// environment is base without the markers, and on a Unix without the outer
// terminal's own variables, then extra.
func environment(base []string, goos string, extra ...string) []string {
	strip := markers
	if goos != "windows" {
		strip = append(slices.Clip(strip), "TERM", "TERM_PROGRAM", "TERM_PROGRAM_VERSION", "TMUX", "TMUX_PANE", "STY")
		extra = append(extra, "TERM=xterm-256color", "COLORTERM=truecolor")
	}
	var env []string
	for _, kv := range base {
		if !slices.Contains(strip, envName(kv, goos)) {
			env = append(env, kv)
		}
	}
	return append(env, extra...)
}

// launchEnv is a launch's environment: the host's, then the project's keys,
// then the provider's, then Flockdeck's own variables, each replacing what the
// one before set. A session on a provider other than Anthropic is started
// without Claude Code's ways of signing in to Anthropic, wherever they were
// set, so the real key never goes to that provider's server.
func launchEnv(goos string, host, keys, providerEnv []string, signedOut bool, own ...string) []string {
	env := environment(host, goos)
	env = override(env, goos, keys)
	env = override(env, goos, providerEnv)
	if signedOut {
		account := provider.AccountVars()
		env = slices.DeleteFunc(env, func(kv string) bool { return slices.Contains(account, envName(kv, goos)) })
	}
	return override(env, goos, own)
}

// override sets variables in env, taking out what they replace.
func override(env []string, goos string, set []string) []string {
	env = slices.DeleteFunc(env, func(kv string) bool {
		return slices.ContainsFunc(set, func(s string) bool { return envName(s, goos) == envName(kv, goos) })
	})
	return append(env, set...)
}

// envName is the name of a NAME=value entry, upper-cased on Windows, where
// names are not case-sensitive.
func envName(kv, goos string) string {
	name, _, _ := strings.Cut(kv, "=")
	if goos == "windows" {
		name = strings.ToUpper(name)
	}
	return name
}

// optionsSupported refuses an option the Claude Code found is too old for.
// It reads the version program found last.
func (m *Manager) optionsSupported(l launch) error {
	if l.effort == "" && !l.fork {
		return nil
	}
	if m.runsAtLeast(optionsVersion) {
		return nil
	}
	what := "An effort level"
	if l.fork {
		what = "Forking a conversation"
	}
	return api.Errorf(proto.CodeClaude, "%s needs Claude Code %d.%d.%d or later. Update it with `claude update`.",
		what, optionsVersion[0], optionsVersion[1], optionsVersion[2])
}
