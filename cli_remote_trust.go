package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/jmwri/flockdeck/internal/proctree"
	"github.com/jmwri/flockdeck/internal/remote"
	"github.com/jmwri/flockdeck/internal/server"
	"github.com/jmwri/flockdeck/internal/store"
	"github.com/jmwri/flockdeck/internal/sysproc"
)

// `flockdeck remote verify`, `unverify`, `role` and `control` are the desk's
// trust steps done from a shell on this machine, for a machine with no window.
// Whoever has the shell already owns the machine, so they may give rights as
// well as take them.
//
// An agent must not be able to verify its own device or grant it control, so
// all of them are refused from inside a pane, by two checks: the variables a
// pane is started with, and whether the running instance is among this
// process's ancestors. Neither is a boundary against a program that sets out to
// get round it; docs/remote.md says what such a program can do.

// paneVariables are set in every pane's environment.
var paneVariables = []string{"FLOCKDECK_PANE", "FLOCKDECK_TOKEN", "FLOCKDECK_API"}

const refusedInPane = "this cannot be run from inside a Flockdeck pane or anything one started: an agent must not be able to verify a device or give it rights. Run it from a shell on this machine that Flockdeck did not start, such as an SSH session or `docker exec`"

// trustLink is how these commands see their surroundings, so a test can give
// them others.
type trustLink struct {
	getenv  func(string) string
	pid     int
	parents func() map[int]int
	// instance is the running flockdeck's process id and a way to ask it; ask
	// is nil when none is running.
	instance func() (pid int, ask trustAsk, err error)
}

type trustAsk func(server.TrustRequest) (server.TrustReply, error)

func realTrustLink() *trustLink {
	return &trustLink{getenv: os.Getenv, pid: os.Getpid(), parents: processParents, instance: runningTrust}
}

func runningTrust() (int, trustAsk, error) {
	inst, base, err := runningInstance()
	if err != nil || inst == nil {
		return 0, nil, err
	}
	return inst.PID, func(req server.TrustRequest) (server.TrustReply, error) {
		reply, err := server.RequestRemoteTrust(base, inst.Token, req)
		if err != nil {
			err = errors.New(redactToken(err.Error(), inst.Token))
		}
		return reply, err
	}, nil
}

// processParents is proctree.Parents, with ps on macOS, where that lists none.
func processParents() map[int]int {
	if m := proctree.Parents(); m != nil || runtime.GOOS != "darwin" {
		return m
	}
	cmd := exec.Command("/bin/ps", "-A", "-o", "pid=,ppid=")
	sysproc.NoWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	m := map[int]int{}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		ppid, err2 := strconv.Atoi(f[1])
		if err1 == nil && err2 == nil {
			m[pid] = ppid
		}
	}
	return m
}

func (l *trustLink) inPaneEnv() bool {
	return slices.ContainsFunc(paneVariables, func(n string) bool { return l.getenv(n) != "" })
}

// startedBy refuses a caller that has instPID among its ancestors. It fails
// closed: a process table that cannot be read refuses.
func (l *trustLink) startedBy(instPID int) error {
	if instPID <= 0 {
		return errors.New("the running flockdeck did not say which process it is, so it cannot be checked that it did not start this shell; nothing was changed")
	}
	parents := l.parents()
	if _, ok := parents[l.pid]; !ok {
		return errors.New("the process list could not be read, so it cannot be checked that Flockdeck did not start this shell; nothing was changed")
	}
	seen := map[int]bool{}
	for pid := parents[l.pid]; pid > 0 && !seen[pid]; pid = parents[pid] {
		if pid == instPID {
			return errors.New(refusedInPane)
		}
		seen[pid] = true
	}
	return nil
}

// ask checks the caller and returns how to reach the running instance.
func (l *trustLink) ask() (trustAsk, error) {
	// The variables first: a pane is told no whatever else is wrong, and
	// before anything is sent anywhere.
	if l.inPaneEnv() {
		return nil, errors.New(refusedInPane)
	}
	pid, ask, err := l.instance()
	if err != nil {
		return nil, err
	}
	if ask == nil {
		return nil, errors.New("flockdeck is not running here. Start it (`flockdeck -no-window` on a server) and run this again; the running program makes the change, so that it takes effect at once")
	}
	if err := l.startedBy(pid); err != nil {
		return nil, err
	}
	return ask, nil
}

type remoteTrustFlags struct {
	desk, watch, yes bool
	code             string
}

func remoteTrustFlagSet(name string, f *remoteTrustFlags) *flag.FlagSet {
	fs := remoteFlags(name)
	switch name {
	case "verify":
		fs.StringVar(&f.code, "code", "", "the safety code read from the device itself (one copied from remote devices checks nothing); verified only if it matches, with no question asked")
		fs.BoolVar(&f.desk, "desk", false, "the device's key for the full interface, not its usual one")
	case "unverify":
		fs.BoolVar(&f.desk, "desk", false, "the device's key for the full interface, not its usual one")
	case "role":
		fs.BoolVar(&f.watch, "watch", false, "with viewer: let it watch panes too")
		fs.BoolVar(&f.yes, "yes", false, "with full: do not ask")
	}
	return fs
}

// parseAnywhere parses flags written before, between or after the other words,
// and returns those words.
func parseAnywhere(fs *flag.FlagSet, args []string) ([]string, error) {
	var words []string
	for {
		if err := parseFlags(fs, args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return words, nil
		}
		words = append(words, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

// remoteTrustCmd is verify, unverify, role and control.
func remoteTrustCmd(name string, args []string, rio remoteIO) error {
	var f remoteTrustFlags
	words, err := parseAnywhere(remoteTrustFlagSet(name, &f), args)
	if err != nil {
		return err
	}
	want := 1
	if name == "role" || name == "control" {
		want = 2
	}
	if len(words) != want {
		return fmt.Errorf("usage: flockdeck remote %s%s", name, remoteSynopses[name][0])
	}
	req := server.TrustRequest{Op: name, Origin: "usual"}
	if f.desk {
		req.Origin = "desk"
	}
	switch name {
	case "role":
		req.Role, req.Watch = words[1], f.watch
		if req.Role != string(store.RoleFull) && req.Role != string(store.RoleViewer) {
			return fmt.Errorf("a device is either full or viewer, not %q", words[1])
		}
		if f.watch && req.Role != string(store.RoleViewer) {
			return errors.New("-watch goes with viewer")
		}
	case "control":
		if words[1] != "on" && words[1] != "off" {
			return fmt.Errorf("say on or off, not %q", words[1])
		}
		req.On = words[1] == "on"
	}
	if rio.trust == nil {
		return errors.New("this command is not available here")
	}
	ask, err := rio.trust.ask()
	if err != nil {
		return err
	}

	device, label := words[0], words[0]
	var found server.TrustDevice
	listed, err := ask(server.TrustRequest{Op: server.TrustList})
	switch {
	case err == nil:
		r := &remote.Roster{}
		for _, d := range listed.Devices {
			r.Devices = append(r.Devices, remote.Device{ID: d.ID, Name: d.Name})
		}
		id, devName, err := pickDevice(r, words[0])
		if err != nil {
			return err
		}
		device, label = id, fmt.Sprintf("%s (%s)", devName, id)
		if i := slices.IndexFunc(listed.Devices, func(d server.TrustDevice) bool { return d.ID == id }); i >= 0 {
			found = listed.Devices[i]
		}
	case name == "unverify" || (name == "control" && !req.On) || req.Role == string(store.RoleViewer):
		// Taking something away does not wait for the relay; it needs the id.
		fmt.Fprintf(rio.out, "Could not list the devices (%v); taking %q as a device id\n", err, words[0])
	default:
		return err
	}
	req.Device = device

	switch {
	case name == "verify":
		code := found.Code
		if f.desk {
			code = found.DeskCode
		}
		if code == "" {
			return fmt.Errorf("%s has no key to verify yet; open Flockdeck on that device and try again", label)
		}
		if f.code != "" {
			req.Code = f.code
			break
		}
		if rio.typed == nil {
			return errors.New("there is no terminal to ask on; pass -code with the code the device shows")
		}
		fmt.Fprintf(rio.out, "Safety code for %s:\n\n  %s\n\nLook at the code the device itself shows. If the two differ, something between\nthem has swapped a key: do not verify it.\n", label, code)
		if rio.typed("Type yes if the device shows exactly this code: ") != "yes" {
			return errors.New("not verified")
		}
		req.Code = code
	case name == "role" && req.Role == string(store.RoleFull) && !f.yes:
		if rio.confirm == nil {
			return errors.New("there is no terminal to ask on; pass -yes")
		}
		if !rio.confirm(fmt.Sprintf("Make %s a full device? It can then type into this machine's terminals.", label)) {
			return errors.New("nothing was changed")
		}
	case name == "control" && req.On:
		if rio.typed == nil {
			return errors.New("turning Control agents on needs a terminal, where the wording is read and agreed to")
		}
		fmt.Fprintf(rio.out, "Control agents for %s\n\n%s\n\n", label, server.ControlAckText)
		if rio.typed("Type yes to allow it: ") != "yes" {
			return errors.New("nothing was changed")
		}
		req.Confirmed = true
	}
	reply, err := ask(req)
	if err != nil {
		return err
	}
	fmt.Fprintf(rio.out, "%s: %s\n", label, reply.Message)
	return nil
}

// printTrust adds to `remote devices` what only the running instance knows. A
// pane is shown none of it: a safety code is what verify asks to be given.
func printTrust(rio remoteIO) {
	if rio.trust == nil {
		return
	}
	ask, err := rio.trust.ask()
	if err != nil {
		fmt.Fprintf(rio.out, "\nSafety codes, verification and rights are not shown: %v\n", err)
		return
	}
	reply, err := ask(server.TrustRequest{Op: server.TrustList})
	if err != nil {
		fmt.Fprintf(rio.out, "\nCould not ask flockdeck what each device may do: %v\n", err)
		return
	}
	if len(reply.Devices) == 0 {
		return
	}
	state := func(v, code string) string {
		switch {
		case code == "":
			return "no key"
		case v == "verified":
			return "verified, code " + code
		case v == "changed":
			return "KEY CHANGED, code " + code
		}
		return "not verified, code " + code
	}
	fmt.Fprintln(rio.out, "\nTrust:")
	for _, d := range reply.Devices {
		role, control := d.Role, "off"
		if d.WatchPanes {
			role += " (may watch panes)"
		}
		if d.Control {
			control = "on"
		}
		fmt.Fprintf(rio.out, "  %s  %s\n    role %s, control agents %s\n    %s\n", d.ID, d.Name, role, control, state(d.Verify, d.Code))
		if d.DeskCode != "" {
			fmt.Fprintf(rio.out, "    full interface key: %s\n", state(d.DeskVerify, d.DeskCode))
		}
	}
}
