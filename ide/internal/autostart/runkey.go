package autostart

import "strings"

// Values are the string values of a registry key.
type Values interface {
	Get(name string) (value string, found bool, err error)
	Set(name, value string) error
	Delete(name string) error
}

// Approvals are the binary values of the StartupApproved\Run key, where Task
// Manager's Startup apps page keeps whether each Run value starts.
type Approvals interface {
	Get(name string) (value []byte, found bool, err error)
	Delete(name string) error
}

// runPath is the current user's Run key, and runValue the value Flockdeck
// keeps in it. The Windows uninstaller removes the value too. approvedPath is
// where Task Manager turns Run values off and on, by the same name.
const (
	runPath      = `Software\Microsoft\Windows\CurrentVersion\Run`
	approvedPath = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
	runValue     = "Flockdeck"
)

// RunKey is a login item kept as a value of the current user's Run key
// (HKCU\Software\Microsoft\Windows\CurrentVersion\Run), which Windows starts
// when the user signs in unless Task Manager has turned it off in Approved.
type RunKey struct {
	Key      Values
	Approved Approvals
}

// Add sets the value to c's command line, and turns it back on where Task
// Manager turned it off: turning it on here is the user's choice, made at
// this computer.
func (r RunKey) Add(c Command) error {
	line := commandLine(c)
	if v, found, err := r.Key.Get(runValue); err != nil || !found || v != line {
		if err := r.Key.Set(runValue, line); err != nil {
			return err
		}
	}
	off, err := r.turnedOff()
	if err != nil || !off {
		return err
	}
	return r.Approved.Delete(runValue)
}

// Remove deletes the value, and Task Manager's state for it, so that turning
// it on again later starts it.
func (r RunKey) Remove() error {
	if err := r.Key.Delete(runValue); err != nil {
		return err
	}
	return r.Approved.Delete(runValue)
}

// Has reports whether the value is there and Task Manager has not turned it
// off.
func (r RunKey) Has() (bool, error) {
	_, found, err := r.Key.Get(runValue)
	if err != nil || !found {
		return false, err
	}
	off, err := r.turnedOff()
	return !off, err
}

// turnedOff reports whether Task Manager turned the value off. It keeps a
// 12-byte value whose first byte is 2 (or 6) for on and 3 (or 7) for off,
// followed by when it was turned off; with no value there the entry starts.
func (r RunKey) turnedOff() (bool, error) {
	b, found, err := r.Approved.Get(runValue)
	if err != nil || !found || len(b) == 0 {
		return false, err
	}
	return b[0]&1 == 1, nil
}

// commandLine is c as Windows reads a command line. A Windows path cannot hold
// a quote, so quoting the program is enough; the args are plain words.
func commandLine(c Command) string {
	return strings.Join(append([]string{`"` + c.Program + `"`}, c.Args...), " ")
}
