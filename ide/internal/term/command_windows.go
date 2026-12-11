package term

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"github.com/aymanbagabas/go-pty"
	"github.com/jmwri/flockdeck/internal/sysproc"
)

func shell() []string {
	for _, name := range []string{"pwsh.exe", "powershell.exe"} {
		if path, err := exec.LookPath(name); err == nil {
			return []string{path}
		}
	}
	if s := os.Getenv("COMSPEC"); s != "" {
		return []string{s}
	}
	return []string{"cmd.exe"}
}

func hostEnv() []string { return os.Environ() }

// npmShim finds the script an npm .cmd shim starts node on.
var npmShim = regexp.MustCompile(`"%(?:_prog)%"\s+"%(?:~dp0|dp0%)\\([^"%]+\.[cm]?js)"\s+%\*`)

// command builds the process for exe. A batch file is run by cmd.exe, which
// reads the command line by rules no argument quoting protects against, so
// arguments (a task typed by somebody, say) could run commands of their own. An
// npm shim is therefore not run: node is started on its script. Any other batch
// file is run only with arguments cmd.exe reads as plain text.
func command(p pty.Pty, exe string, args []string) (*pty.Cmd, error) {
	ext := strings.ToLower(filepath.Ext(exe))
	if ext != ".cmd" && ext != ".bat" {
		return p.Command(exe, args...), nil
	}
	if node, script, ok := npmScript(exe); ok {
		return p.Command(node, append([]string{script}, args...)...), nil
	}
	const special = "&|<>^%!()\"\r\n"
	// The path is always quoted. syscall.EscapeArg quotes only a path with a
	// space, and cmd.exe reads &|<>^() in an unquoted one as commands. A
	// Windows path cannot hold a quote, and % and ! are refused below.
	words := []string{`"` + exe + `"`}
	for _, a := range args {
		if strings.ContainsAny(a, special) {
			return nil, invalid("%s is a batch file, which cannot be given an argument holding quotes, line breaks or any of &|<>^%%!()", filepath.Base(exe))
		}
		words = append(words, syscall.EscapeArg(a))
	}
	if strings.ContainsAny(exe, "%!") {
		return nil, invalid("a batch file under a folder named with %% or ! cannot be run")
	}
	cmd := p.Command(os.Getenv("COMSPEC"))
	if cmd.Path == "" {
		cmd.Path = filepath.Join(sysproc.SystemRoot(), "System32", "cmd.exe")
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd.exe /d /s /v:off /c "` + strings.Join(words, " ") + `"`}
	return cmd, nil
}

func npmScript(shim string) (node, script string, ok bool) {
	data, err := os.ReadFile(shim)
	if err != nil || len(data) > 64<<10 {
		return "", "", false
	}
	m := npmShim.FindSubmatch(data)
	if m == nil {
		return "", "", false
	}
	dir := filepath.Dir(shim)
	script = filepath.Join(dir, string(m[1]))
	if fi, err := os.Stat(script); err != nil || fi.IsDir() {
		return "", "", false
	}
	node = filepath.Join(dir, "node.exe")
	if _, err := os.Stat(node); err != nil {
		if node, err = exec.LookPath("node.exe"); err != nil {
			return "", "", false
		}
	}
	return node, script, true
}
