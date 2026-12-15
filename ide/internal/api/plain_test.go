package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/url"
	"os/exec"
	"strings"
	"syscall"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// What Go and the tools it runs say is turned into words a person can act on,
// keeping what the caller said it was doing.
func TestPlainSaysWhatToDo(t *testing.T) {
	dns := &url.Error{Op: "Post", URL: "https://relay.example/api/v1/hosts?t=secret", Err: &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: "relay.example", IsNotFound: true}}}
	refused := &url.Error{Op: "Get", URL: "https://relay.example/x", Err: &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}}
	slow := &url.Error{Op: "Get", URL: "https://relay.example/x", Err: context.DeadlineExceeded}
	var syntax *json.SyntaxError
	_ = json.Unmarshal([]byte("{"), &struct{}{})
	if err := json.Unmarshal([]byte("{x"), &struct{}{}); !errors.As(err, &syntax) {
		t.Fatal("no syntax error to test with")
	}
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"a name that does not resolve", fmt.Errorf("registering with the relay: %w", dns),
			"registering with the relay: relay.example could not be found. Check this computer's internet connection, then try again."},
		{"a refused connection", refused,
			"relay.example refused the connection. Check that it is running and the address is right, then try again."},
		{"a request that timed out", slow,
			"relay.example did not answer in time. Check this computer's internet connection, then try again."},
		{"a program that is not installed", fmt.Errorf("could not run pytest: %w", &exec.Error{Name: "pytest", Err: exec.ErrNotFound}),
			"could not run pytest: pytest was not found. Install it and make sure it is on PATH, then restart Flockdeck."},
		{"a folder it may not write", fmt.Errorf("could not make a folder for the test report: %w", &fs.PathError{Op: "mkdir", Path: `C:\work\.flockdeck`, Err: fs.ErrPermission}),
			`could not make a folder for the test report: Flockdeck is not allowed to change C:\work\.flockdeck. Check its permissions, then try again.`},
		{"a file that is not there", &fs.PathError{Op: "open", Path: "/work/.env", Err: fs.ErrNotExist},
			"/work/.env does not exist."},
		{"an answer cut short", fmt.Errorf("reading the update: %w", io.ErrUnexpectedEOF),
			"reading the update: the connection closed before the answer was complete. Try again."},
		{"a deadline", fmt.Errorf("the debugger: %w", context.DeadlineExceeded),
			"the debugger: it took too long and was stopped. Try again."},
		{"an answer that is not JSON", fmt.Errorf("the relay's answer: %w", syntax),
			"the relay's answer: it could not be read. Try again, and if it keeps happening, update Flockdeck."},
		{"words of its own", errors.New("the relay would not register this machine (403): registration is closed"),
			"the relay would not register this machine (403): registration is closed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Plain(tc.err); got != tc.want {
				t.Errorf("Plain =\n  %q\nwant\n  %q", got, tc.want)
			}
		})
	}
}

// A URL can carry a credential in its query, so none of it is said.
func TestPlainNeverRepeatsTheURL(t *testing.T) {
	err := &url.Error{Op: "Post", URL: "https://relay.example/start?t=fdh_secret", Err: errors.New("tls: handshake failure")}
	if got := Plain(err); strings.Contains(got, "fdh_secret") || strings.Contains(got, "/start") || !strings.Contains(got, "relay.example") {
		t.Errorf("Plain = %q", got)
	}
}

// Errorf passes every error it is given through Plain, so a handler that
// wraps what went wrong cannot hand the client Go's own words.
func TestErrorfSaysErrorsPlainly(t *testing.T) {
	err := &exec.Error{Name: "git", Err: exec.ErrNotFound}
	got := Errorf(proto.CodeUnavailable, "%v", err).Message
	if got != "git was not found. Install it and make sure it is on PATH, then restart Flockdeck." {
		t.Errorf("Message = %q", got)
	}
}
