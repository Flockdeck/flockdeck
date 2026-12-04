//go:build !windows

package term

import (
	"os"
	"strings"

	"github.com/aymanbagabas/go-pty"
)

func shell() []string {
	if s := os.Getenv("SHELL"); s != "" {
		return []string{s}
	}
	return []string{"/bin/sh"}
}

// hostEnv is the host's environment, naming a terminal type: a host run as a
// service has none.
func hostEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "TERM=") {
			env = append(env, kv)
		}
	}
	return append(env, "TERM=xterm-256color")
}

func command(p pty.Pty, exe string, args []string) (*pty.Cmd, error) {
	return p.Command(exe, args...), nil
}
