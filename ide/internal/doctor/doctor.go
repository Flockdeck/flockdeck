// Package doctor checks the computer the host runs on: Claude Code, git, the
// host and its data folder, start at sign-in, the relay, language servers,
// disk space, updates and each project's folder. flockdeck doctor prints the
// report and host.doctor answers with it.
//
// Every fact comes through a port, so the rules here are tested with fakes.
// The report never holds a secret, a token or the account email.
package doctor

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/redact"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/guard"
)

// Check is one thing the doctor looks at. It gives one line or more.
type Check interface {
	// Name heads the line said for a check that did not answer in time.
	Name() string
	Run(ctx context.Context) []proto.DoctorCheck
}

// Timeout bounds the whole run. A check that has not answered by then is
// reported as not answering.
const Timeout = 20 * time.Second

// Run runs the checks side by side and returns their lines in the order the
// checks were given. A check still running when ctx ends, or after Timeout,
// is reported as not answering. Each check stops when its ctx ends, stopping
// any program it started, so nothing a report started outlives it.
func Run(ctx context.Context, checks []Check) []proto.DoctorCheck {
	return run(ctx, checks, func(int) {})
}

// run is Run, calling handed(i) once check i's lines are waiting to be read.
// A check counts as answered from then, not from when its Run returns.
func run(ctx context.Context, checks []Check, handed func(i int)) []proto.DoctorCheck {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	answers := make([]chan []proto.DoctorCheck, len(checks))
	for i, c := range checks {
		answers[i] = make(chan []proto.DoctorCheck, 1)
		go func() {
			defer guard.Recover("a doctor check")
			answers[i] <- c.Run(ctx)
			handed(i)
		}()
	}
	var lines []proto.DoctorCheck
	for i, c := range checks {
		select {
		case found := <-answers[i]:
			lines = append(lines, found...)
		case <-ctx.Done():
			lines = append(lines, late(c, answers[i])...)
		}
	}
	return lines
}

// late is what a check has said once time is up: its lines if it has
// answered, or else that it did not.
func late(c Check, answer chan []proto.DoctorCheck) []proto.DoctorCheck {
	select {
	case found := <-answer:
		return found
	default:
		return []proto.DoctorCheck{warn(c.Name(), "did not answer in time", "Run flockdeck doctor again. If it does not answer again, send the Flockdeck log to support.")}
	}
}

// Failed reports whether any line is a fail.
func Failed(lines []proto.DoctorCheck) bool {
	for _, l := range lines {
		if l.Status == proto.DoctorFail {
			return true
		}
	}
	return false
}

// Print writes the lines as text: the status, the name and what was found,
// then for a warn or a fail what to do, indented beneath.
func Print(w io.Writer, lines []proto.DoctorCheck) {
	for _, l := range lines {
		fmt.Fprintf(w, "%-4s  %s: %s\n", l.Status, l.Name, l.Detail)
		if l.Fix != "" {
			fmt.Fprintf(w, "      %s\n", l.Fix)
		}
	}
}

func ok(name, detail string) proto.DoctorCheck {
	return proto.DoctorCheck{Name: name, Status: proto.DoctorOK, Detail: detail}
}

func warn(name, detail, fix string) proto.DoctorCheck {
	return proto.DoctorCheck{Name: name, Status: proto.DoctorWarn, Detail: detail, Fix: fix}
}

func fail(name, detail, fix string) proto.DoctorCheck {
	return proto.DoctorCheck{Name: name, Status: proto.DoctorFail, Detail: detail, Fix: fix}
}

// reason is an error as one short clause for a detail.
func reason(err error) string {
	text, _, _ := strings.Cut(strings.TrimSpace(err.Error()), "\n")
	return strings.TrimSuffix(text, ".")
}

// Sources are the ports the standard checks read.
type Sources struct {
	Claude    ClaudeCode
	Git       GitProgram
	Host      HostFinder
	Folder    Folder
	LoginItem LoginItem
	Relay     RelayLink
	Updater   Updater
	Workspace Workspace
	// Background is the host's background work, which only the host has.
	Background BackgroundWork
	// Home is the user's home folder, which the report shows as ~.
	Home string
}

// Checks are the standard checks, in the order they are reported.
func Checks(s Sources) []Check {
	return []Check{
		Claude{s.Claude, s.Workspace},
		Git{s.Git},
		Host{s.Host},
		DataFolder{s.Folder},
		DiskSpace{s.Folder},
		StartAtSignIn{s.LoginItem},
		Relay{s.Relay},
		Updates{s.Updater},
		Projects{s.Workspace},
		Background{s.Background},
	}
}

// Examine runs the standard checks for the report.
func Examine(ctx context.Context, version string, s Sources) proto.DoctorReport {
	lines := Run(ctx, Checks(s))
	// A detail is often an error a program gave, which may name a remote
	// with its credentials, and the report is sent to support.
	home := homePattern(s.Home)
	for i := range lines {
		lines[i].Detail, lines[i].Fix = redact.Text(lines[i].Detail), redact.Text(lines[i].Fix)
		if home != nil {
			lines[i].Detail = home.ReplaceAllString(lines[i].Detail, "~$1")
			lines[i].Fix = home.ReplaceAllString(lines[i].Fix, "~$1")
		}
	}
	return proto.DoctorReport{Version: version, OS: runtime.GOOS, Arch: runtime.GOARCH, Checks: lines}
}

// homePattern matches the home folder at the start of a path, with either
// slash and in any case, as Windows spells paths both ways, and captures what
// follows it. It is nil for no home folder.
func homePattern(home string) *regexp.Regexp {
	home = strings.TrimRight(home, `\/`)
	if home == "" {
		return nil
	}
	var p strings.Builder
	p.WriteString("(?i)")
	for _, r := range home {
		if r == '/' || r == '\\' {
			p.WriteString(`[\\/]`)
		} else {
			p.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	// A folder whose name only starts with the home folder's is another.
	p.WriteString(`([^\pL\pN_.\-]|$)`)
	return regexp.MustCompile(p.String())
}
