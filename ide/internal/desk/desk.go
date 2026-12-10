// Package desk is what the desktop window needs of the host: finding the one
// that runs for this user, and starting it when none does. The host outlives
// the window.
package desk

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/state"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/sysproc"
)

// URL is the page of the host that host.json in dir names, if that host
// answers.
func URL(dir string) (string, bool) {
	info, err := state.ReadHost(dir)
	if err != nil || info.Token == "" {
		return "", false
	}
	host, _, err := net.SplitHostPort(info.Addr)
	// The token goes to nothing but this computer.
	if ip := net.ParseIP(host); err != nil || ip == nil || !ip.IsLoopback() {
		return "", false
	}
	c := &http.Client{Timeout: 2 * time.Second}
	resp, err := c.Get("http://" + info.Addr + "/")
	if err != nil {
		return "", false
	}
	resp.Body.Close()
	return PageURL(info.Addr, info.Token), true
}

// PageURL is the address to open. The token goes in the fragment, which the
// browser never sends in a request.
func PageURL(addr, token string) string {
	return fmt.Sprintf("http://%s/#%s=%s", addr, proto.TokenFragment, token)
}

// HostProgram is the host beside this program.
func HostProgram(self string) string {
	name := "flockdeck"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(filepath.Dir(self), name)
}

// Open returns the running host's page, starting a host first when there is
// none. start runs the host so that it stays when this process ends.
func Open(ctx context.Context, dir string, start func() error) (string, error) {
	if url, ok := URL(dir); ok {
		return url, nil
	}
	if err := start(); err != nil {
		return "", fmt.Errorf("could not start the Flockdeck host: %w", err)
	}
	for {
		if url, ok := URL(dir); ok {
			return url, nil
		}
		select {
		case <-ctx.Done():
			return "", errors.New("the Flockdeck host did not start; run \"flockdeck serve\" in a terminal to see why")
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// Serve starts the host so that it stays when this process ends.
func Serve(program string) error { return Start(program, "serve") }

// Start runs program with no console window, not ended with its parent.
func Start(program string, args ...string) error {
	err := start(program, args, false)
	if err != nil && breakawayRefused(err) {
		// A job that does not let its processes leave, such as another
		// program's terminal: started inside it, as before.
		err = start(program, args, true)
	}
	return err
}

func start(program string, args []string, inJob bool) error {
	cmd := exec.Command(program, args...)
	Detach(cmd)
	if inJob && !stayInJob(cmd) {
		return errors.New("desk: nothing to retry")
	}
	sysproc.NoWindow(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
