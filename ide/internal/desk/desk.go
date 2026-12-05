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
	return fmt.Sprintf("http://%s/#%s=%s", info.Addr, proto.TokenFragment, info.Token), true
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

// Serve is the command that runs the host from the window: no console window,
// and not ended with its parent.
func Serve(program string) error {
	cmd := exec.Command(program, "serve")
	detach(cmd)
	sysproc.NoWindow(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
