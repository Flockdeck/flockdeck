package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/url"
	"os/exec"
	"strings"
	"syscall"
)

// Plain is err as a person is told it. Where the chain holds something Go or
// a tool it ran would say in its own terms (a URL error, a missing program, a
// file it may not touch, a deadline, an answer cut short or unreadable), that
// part is said in plain words with what to do, and what the callers said
// before it ("registering with the relay: ") is kept. An error in words of
// its own is returned as it is.
func Plain(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	raw, plain := plainPart(err)
	if raw == nil {
		return msg
	}
	prefix := ""
	if inner := raw.Error(); strings.HasSuffix(msg, inner) {
		prefix = msg[:len(msg)-len(inner)]
	}
	return prefix + plain
}

// plainPart finds the outermost error in err's chain that Plain says in its
// own words, and those words.
func plainPart(err error) (error, string) {
	for e := err; e != nil; e = errors.Unwrap(e) {
		if plain, ok := plainOne(e); ok {
			return e, plain
		}
	}
	return nil, ""
}

func plainOne(err error) (string, bool) {
	var (
		ue     *url.Error
		xe     *exec.Error
		pe     *fs.PathError
		syntax *json.SyntaxError
		typed  *json.UnmarshalTypeError
	)
	switch {
	case errors.As(err, &ue) && err == error(ue):
		return unreachable(hostOf(ue.URL), ue.Err), true
	case errors.As(err, &xe) && err == error(xe) && errors.Is(xe.Err, exec.ErrNotFound):
		return xe.Name + " was not found. Install it and make sure it is on PATH, then restart Flockdeck.", true
	case errors.As(err, &pe) && err == error(pe):
		switch {
		case errors.Is(pe.Err, fs.ErrPermission):
			return "Flockdeck is not allowed to " + verbOf(pe.Op) + " " + pe.Path + ". Check its permissions, then try again.", true
		case errors.Is(pe.Err, fs.ErrNotExist):
			return pe.Path + " does not exist.", true
		}
	case err == context.DeadlineExceeded:
		return "it took too long and was stopped. Try again.", true
	case err == io.EOF || err == io.ErrUnexpectedEOF:
		return "the connection closed before the answer was complete. Try again.", true
	case errors.As(err, &syntax) && err == error(syntax), errors.As(err, &typed) && err == error(typed):
		return "it could not be read. Try again, and if it keeps happening, update Flockdeck.", true
	}
	return "", false
}

// unreachable says why host could not be reached, never the URL, whose
// query may hold a credential.
func unreachable(host string, err error) string {
	var dns *net.DNSError
	switch {
	case errors.As(err, &dns) && dns.IsNotFound:
		return host + " could not be found. Check this computer's internet connection, then try again."
	case errors.Is(err, syscall.ECONNREFUSED):
		return host + " refused the connection. Check that it is running and the address is right, then try again."
	case errors.Is(err, context.DeadlineExceeded) || isTimeout(err):
		return host + " did not answer in time. Check this computer's internet connection, then try again."
	case errors.Is(err, context.Canceled):
		return "the request to " + host + " was stopped."
	}
	return host + " could not be reached. Check this computer's internet connection, then try again."
}

func isTimeout(err error) bool {
	var t interface{ Timeout() bool }
	return errors.As(err, &t) && t.Timeout()
}

func hostOf(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return u.Host
	}
	return "the server"
}

// verbOf is what a file operation was doing, as a person would say it.
func verbOf(op string) string {
	switch op {
	case "open", "stat", "lstat", "readdir", "read":
		return "read"
	default:
		return "change"
	}
}
