package autostart

import "strings"

// Values are the string values of a registry key.
type Values interface {
	Get(name string) (value string, found bool, err error)
	Set(name, value string) error
	Delete(name string) error
}

// runValue is the value Flockdeck keeps in the Run key.
const runValue = "Flockdeck"

// RunKey is a login item kept as a value of the current user's Run key
// (HKCU\Software\Microsoft\Windows\CurrentVersion\Run), which Windows starts
// when the user signs in.
type RunKey struct{ Key Values }

// Add sets the value to c's command line.
func (r RunKey) Add(c Command) error { return r.Key.Set(runValue, commandLine(c)) }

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
