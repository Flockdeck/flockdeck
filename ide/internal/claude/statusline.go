package claude

// Claude Code gives its status line command the session's cost, context and,
// for a subscription, the limits; no hook carries them. When the user turns
// reading on, a session's settings run `flockdeck statusline`, which posts what
// it was given to the host and then runs the user's own status line command,
// if there is one, and prints exactly what that prints.

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"flag"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/sysproc"
)

// StatusLinePath is where the host receives status line payloads.
const StatusLinePath = "/statusline"

// StatusSink takes what sessions' status lines report.
type StatusSink interface {
	Enabled() bool
	Report(sessionID string, payload []byte) error
}

const maxStatus = 256 << 10

// claudeHome is where Claude Code keeps the user's settings.
func claudeHome() string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude")
}

// userStatusLine finds the status line the user has set, where Claude Code
// would: the project's local settings, then the project's, then the user's.
// The first file to set one decides.
func userStatusLine(dir, home string) map[string]any {
	var files []string
	if dir != "" {
		files = append(files, filepath.Join(dir, ".claude", "settings.local.json"), filepath.Join(dir, ".claude", "settings.json"))
	}
	if home != "" {
		files = append(files, filepath.Join(home, "settings.json"))
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var settings map[string]json.RawMessage
		if json.Unmarshal(bytes.TrimPrefix(data, []byte("\ufeff")), &settings) != nil {
			continue
		}
		raw, ok := settings["statusLine"]
		if !ok {
			continue
		}
		var line map[string]any
		if json.Unmarshal(raw, &line) != nil || line["type"] != "command" {
			return nil
		}
		if c, _ := line["command"].(string); strings.TrimSpace(c) == "" {
			return nil
		}
		return line
	}
	return nil
}

// statusLineSetting is the statusLine of a session's settings file. The rest of
// the user's own (padding and the like) is carried over.
func (m *Manager) statusLineSetting(id, dir string) map[string]any {
	user := userStatusLine(dir, claudeHome())
	args := []string{"statusline", "--endpoint", strings.TrimSuffix(m.o.Endpoint, HookPath) + StatusLinePath, "--session", id}
	if then, _ := user["command"].(string); then != "" {
		// Encoded, so one shell's command line is never quoted for another.
		args = append(args, "--then", base64.RawURLEncoding.EncodeToString([]byte(then)))
	}
	out := map[string]any{}
	maps.Copy(out, user)
	out["type"] = "command"
	out["command"] = commandLine(m.goos, m.o.Self, args, gitBash() != "")
	return out
}

func plain(s string) bool {
	return s != "" && s[0] != '~' && strings.IndexFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(":/._-+=", r)
	}) < 0
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// psQuote quotes for PowerShell, which also reads typographic quotes as quotes.
func psQuote(s string) string {
	return "'" + strings.NewReplacer("'", "''", "\u2018", "\u2018\u2018", "\u2019", "\u2019\u2019", "\u201a", "\u201a\u201a", "\u201b", "\u201b\u201b").Replace(s) + "'"
}

// commandLine is a line for the shell Claude Code runs a status line with: sh,
// or on Windows Git Bash where there is one and PowerShell otherwise.
func commandLine(goos, exe string, args []string, bash bool) string {
	quote := shQuote
	call := ""
	if goos == "windows" {
		exe = strings.ReplaceAll(exe, `\`, "/")
		if !bash {
			quote = psQuote
			if !plain(exe) {
				call = "& "
			}
		}
	}
	words := []string{exe}
	words = append(words, args...)
	for i, w := range words {
		if !plain(w) {
			words[i] = quote(w)
		}
	}
	return call + strings.Join(words, " ")
}

// gitBash is the bash that comes with Git for Windows, or empty.
func gitBash() string {
	if runtime.GOOS != "windows" {
		return ""
	}
	if p := os.Getenv("CLAUDE_CODE_GIT_BASH_PATH"); p != "" {
		return p
	}
	git, err := exec.LookPath("git")
	if err != nil {
		return ""
	}
	for _, up := range []string{"..", filepath.Join("..", "..")} {
		p := filepath.Join(filepath.Dir(git), up, "bin", "bash.exe")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// StatusLine is the receiver at StatusLinePath.
func (m *Manager) StatusLine(w http.ResponseWriter, r *http.Request) {
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if r.Method != http.MethodPost || subtle.ConstantTimeCompare([]byte(token), []byte(m.hookToken)) != 1 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxStatus))
	if err != nil {
		http.Error(w, "too large", http.StatusRequestEntityTooLarge)
		return
	}
	id, launchID := r.URL.Query().Get("session"), r.Header.Get("Flockdeck-Launch")
	m.mu.Lock()
	s, err := m.find(id)
	current := err == nil && launchID != "" && s.LaunchID == launchID && s.State != proto.StateExited
	m.mu.Unlock()
	if current && m.o.Status != nil {
		if err := m.o.Status.Report(id, body); err != nil {
			http.Error(w, "bad payload", http.StatusBadRequest)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// RunStatusLine is the `flockdeck statusline` command. A host that has gone
// costs at most a second and changes nothing of what is printed.
func RunStatusLine(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	var payload []byte
	if stdin != nil {
		payload, _ = io.ReadAll(io.LimitReader(stdin, maxStatus))
	}
	fs := flag.NewFlagSet("statusline", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	endpoint := fs.String("endpoint", "", "")
	id := fs.String("session", "", "")
	then := fs.String("then", "", "")
	if fs.Parse(args) != nil {
		return 0
	}
	token := os.Getenv(envToken)
	if validID(*id) && token != "" && (strings.HasPrefix(*endpoint, "http://127.0.0.1:") || strings.HasPrefix(*endpoint, "http://[::1]:")) {
		post(ctx, *endpoint+"?session="+*id, token, os.Getenv(envLaunch), payload)
	}
	command, err := base64.RawURLEncoding.DecodeString(*then)
	if err != nil || len(command) == 0 {
		return 0
	}
	argv := []string{"/bin/sh", "-c", string(command)}
	if runtime.GOOS == "windows" {
		if bash := gitBash(); bash != "" {
			argv = []string{bash, "-c", string(command)}
		} else {
			argv = []string{"powershell", "-NoProfile", "-NonInteractive", "-Command", string(command)}
		}
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	sysproc.NoWindow(cmd)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(payload), stdout, stderr
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		if code := cmd.ProcessState; code != nil && code.ExitCode() > 0 {
			return code.ExitCode()
		}
		return 1
	}
	return 0
}

func post(ctx context.Context, url, token, launchID string, payload []byte) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Flockdeck-Launch", launchID)
	// No proxy: the token must not leave this computer.
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	if res, err := client.Do(req); err == nil {
		res.Body.Close()
	}
}
