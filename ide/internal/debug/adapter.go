package debug

import (
	"errors"
	"io"
	"time"
)

// Adapter is a debug adapter as a session uses it: how the host reaches it,
// the line that starts it in the project's shell, and what it is asked to
// launch.
type Adapter interface {
	// Open makes the way to the adapter and gives the line typed into the
	// shell to start it.
	Open() (Link, string, error)
	// Launch is the launch request's arguments, for the program run in the
	// folder at of the checkout dir.
	Launch(dir, at string) map[string]any
	// ID is the adapterID the adapter is introduced with.
	ID() string
	// WatchContext is the evaluate context watches are read in, the one in
	// which the adapter reads values and runs nothing of its own.
	WatchContext() string
	// LaunchWithin is how long the launch request may take before the
	// session ends: for Delve a build, for js-debug only a start.
	LaunchWithin() time.Duration
	// Children says whether the program is debugged in child sessions the
	// adapter asks for, the launch's own session only starting them. The
	// breakpoints then go to the children.
	Children() bool
}

// Link is how the host reaches an adapter it started.
type Link interface {
	// Connect is the next connection to the adapter: the session's own,
	// then one for each child session the adapter asks for.
	Connect() (io.ReadWriteCloser, error)
	Close()
}

// errOneConnection refuses a second connection to an adapter that takes one.
var errOneConnection = errors.New("the debugger asked for a second connection")
