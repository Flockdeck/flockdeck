// Package desk is what the desktop window needs of the host: finding the one
// that runs for this user, and starting it when none does. The host outlives
// the window.
package desk

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/state"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/sysproc"
)

// Found is what Probe found at the address host.json names.
type Found int

const (
	// NoHost: nothing answers there, or there is no host.json.
	NoHost Found = iota
	// ThisHost: the host there proved it holds host.json's token.
	ThisHost
	// Unproven: something answers there but did not prove it is this
	// Flockdeck host: another program on a port a dead host left behind, or a
	// host from before the proof. It is not opened, as that would hand it the
	// token.
	Unproven
)

// ErrUnproven is what Open says of an address it will not open.
var ErrUnproven = errors.New("the program at the Flockdeck host's address did not prove it is this computer's Flockdeck host. " +
	"If an older Flockdeck is running, quit it (or end flockdeck in the task manager) and start Flockdeck again")

// URL is the page of the host that host.json in dir names, if that host
// answers and proves it holds the token.
func URL(dir string) (string, bool) {
	url, found := Probe(dir)
	return url, found == ThisHost
}

// Probe looks for the host that host.json in dir names. The url is set only
// for ThisHost.
func Probe(dir string) (string, Found) {
	info, err := state.ReadHost(dir)
	if err != nil || info.Token == "" {
		return "", NoHost
	}
	host, _, err := net.SplitHostPort(info.Addr)
	// The token goes to nothing but this computer.
	if ip := net.ParseIP(host); err != nil || ip == nil || !ip.IsLoopback() {
		return "", NoHost
	}
	var nonce [32]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", NoHost
	}
	challenge := hex.EncodeToString(nonce[:])
	req, err := http.NewRequest(http.MethodGet, "http://"+info.Addr+state.ProofPath, nil)
	if err != nil {
		return "", NoHost
	}
	req.Header.Set(state.ProofChallengeHeader, challenge)
	c := &http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(req)
	if err != nil {
		return "", NoHost
	}
	resp.Body.Close()
	if !state.ValidProof(info.Token, challenge, resp.Header.Get(state.ProofHeader)) &&
		!(resp.StatusCode == http.StatusNotFound && legacyHost(c, info.Addr)) {
		return "", Unproven
	}
	return PageURL(info.Addr, info.Token), ThisHost
}

// legacyCSP is the Content-Security-Policy that the pages of every 1.0.x host
// carry (ide/internal/webui at v1.0.0 to v1.0.3), word for word.
const legacyCSP = "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; " +
	"img-src 'self' data: blob:; manifest-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// legacyHost reports whether the program at addr looks like a 1.0.x host,
// which has no proof path: someone who installed a new Flockdeck over a
// running one would otherwise be told to restart it. It is a weaker check
// than the proof, so it takes the exact page header and nothing less.
//
// This can go once 1.0.x hosts are gone.
func legacyHost(c *http.Client, addr string) bool {
	resp, err := c.Get("http://" + addr + "/")
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK && resp.Header.Get("Content-Security-Policy") == legacyCSP
}

// PageURL is the address to open. The token goes in the fragment, which the
// browser never sends in a request.
func PageURL(addr, token string) string {
	return fmt.Sprintf("http://%s/#%s=%s", addr, proto.TokenFragment, token)
}

// AppURL is a page URL as the desktop window opens it: marked, so that the
// page can say what to do in a window rather than in a browser. The mark is
// a query, before the fragment that holds the token.
func AppURL(page string) string {
	before, frag, hasFrag := strings.Cut(page, "#")
	if hasFrag {
		frag = "#" + frag
	}
	return before + "?window=app" + frag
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
//
// An address that answers without proving it is this host is never opened. A
// host is started anyway: where the program there is not a Flockdeck host (a
// port a dead host left behind), the new host takes over host.json; where it
// is an older host that cannot prove itself, the new one finds it holding the
// lock and stops, and ErrUnproven says to restart it.
func Open(ctx context.Context, dir string, start func() error) (string, error) {
	url, found := Probe(dir)
	if found == ThisHost {
		return url, nil
	}
	if err := start(); err != nil {
		if found == Unproven {
			return "", ErrUnproven
		}
		return "", fmt.Errorf("could not start the Flockdeck host: %w", err)
	}
	for {
		if url, found = Probe(dir); found == ThisHost {
			return url, nil
		}
		select {
		case <-ctx.Done():
			if found == Unproven {
				return "", ErrUnproven
			}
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
