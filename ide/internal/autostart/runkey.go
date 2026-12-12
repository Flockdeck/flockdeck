package autostart

import "strings"

// Values are the string values of a registry key.
type Values interface {
	Get(name string) (value string, found bool, err error)
	Set(name, value string) error
	Delete(name string) error
}

// runPath is the current user's Run key, and runValue the value Flockdeck
// keeps in it. The Windows uninstaller removes the value too.
const (
	runPath  = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValue = "Flockdeck"
)

// RunKey is a login item kept as a value of the current user's Run key
// (HKCU\Software\Microsoft\Windows\CurrentVersion\Run), which Windows starts
// when the user signs in.
type RunKey struct{ Key Values }

// Add sets the value to c's command line.
func (r RunKey) Add(c Command) error {
	line := commandLine(c)
	if v, found, err := r.Key.Get(runValue); err == nil && found && v == line {
		return nil
	}
	return r.Key.Set(runValue, line)
}

// Remove deletes the value.
func (r RunKey) Remove() error { return r.Key.Delete(runValue) }

// Has reports whether the value is there.
func (r RunKey) Has() (bool, error) {
	_, found, err := r.Key.Get(runValue)
	return found, err
}

// commandLine is c as Windows reads a command line. A Windows path cannot hold
// a quote, so quoting the program is enough; the args are plain words.
func commandLine(c Command) string {
	return strings.Join(append([]string{`"` + c.Program + `"`}, c.Args...), " ")
}
