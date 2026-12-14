package proto

// The debugger: a run configuration started under a debug adapter. Every
// method needs an Owner; events carry no values, only where a program is.

const (
	// MaxBreakpoints is how many one project keeps.
	MaxBreakpoints = 500
	// MaxDebugVariables is the most children one debug.variables returns.
	MaxDebugVariables = 100
	// MaxDebugFrames is the most frames one debug.stack returns.
	MaxDebugFrames = 200
	// MaxDebugExpression is the longest watch expression, breakpoint condition
	// or log message, in bytes.
	MaxDebugExpression = 1000
	// MaxDebugThreads is the most threads, or goroutines, debug.threads lists.
	MaxDebugThreads = 1000
)

// DebugEvaluateParams evaluates a watch expression in a stopped frame.
type DebugEvaluateParams struct {
	Session    string `json:"session"`
	Frame      int    `json:"frame"`
	Expression string `json:"expression"`
}

// DebugStartParams debugs a run configuration in a checkout. Command is the
// command as the person was shown it, as for runs.start.
type DebugStartParams struct {
	CheckoutParams
	ID      string `json:"id"`
	Command string `json:"command"`
	Cols    int    `json:"cols"`
	Rows    int    `json:"rows"`
	// Replace names a terminal of the project to close first.
	Replace string `json:"replace,omitempty"`
}

// DebugStartTestParams debugs one test, as the gutter beside it offers: a Go
// test function of the package in Dir, a folder of the checkout, or with ID
// a test of a JavaScript or TypeScript file of the checkout, run by that node
// --test or vitest run configuration. Name is then the test's name, its
// suites' names first.
type DebugStartTestParams struct {
	CheckoutParams
	Dir     string   `json:"dir,omitempty"`
	Test    string   `json:"test,omitempty"`
	ID      string   `json:"id,omitempty"`
	File    string   `json:"file,omitempty"`
	Name    []string `json:"name,omitempty"`
	Cols    int      `json:"cols"`
	Rows    int      `json:"rows"`
	Replace string   `json:"replace,omitempty"`
}

// MaxDebugTestParts and MaxDebugTestName bound a JavaScript test's name: its
// parts, and their bytes together.
const (
	MaxDebugTestParts = 20
	MaxDebugTestName  = 2000
)

// DebugAdapters is what the host found to debug with beyond Go, whose Delve
// is looked for in the session's own shell.
type DebugAdapters struct {
	// JSDebug is the command that starts js-debug, when it is found: under
	// node for the dapDebugServer.js set in Settings, the program set there,
	// or js-debug-adapter on the PATH.
	JSDebug string `json:"jsDebug,omitempty"`
	// NoJSDebug says why js-debug was not found, when it was not.
	NoJSDebug string `json:"noJSDebug,omitempty"`
}

// DebugStarted is a session that has begun, and the terminal its adapter and
// program run in.
type DebugStarted struct {
	Session  string   `json:"session"`
	Terminal Terminal `json:"terminal"`
}

// DebugSessionParams names a session.
type DebugSessionParams struct {
	Session string `json:"session"`
}

// DebugThreadParams names a thread of a session.
type DebugThreadParams struct {
	Session string `json:"session"`
	Thread  int    `json:"thread"`
}

// DebugFrame is one frame of a call stack. Path is relative to the checkout,
// or empty for a file outside it, such as the standard library's; Source then
// names the file.
type DebugFrame struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Path   string `json:"path,omitempty"`
	Source string `json:"source,omitempty"`
	Line   int    `json:"line"`
	Col    int    `json:"col"`
}

// DebugStack is a thread's frames, innermost first.
type DebugStack struct {
	Frames []DebugFrame `json:"frames"`
}

// DebugFrameParams names a frame of a session.
type DebugFrameParams struct {
	Session string `json:"session"`
	Frame   int    `json:"frame"`
}

// DebugScope is a group of a frame's variables: locals, arguments.
type DebugScope struct {
	Name string `json:"name"`
	// Ref is what debug.variables takes to list them.
	Ref int `json:"ref"`
}

// DebugScopes is a frame's scopes.
type DebugScopes struct {
	Scopes []DebugScope `json:"scopes"`
}

// DebugVariablesParams lists the children of a scope or variable: from Start,
// at most Count, which applies only to an array or slice's elements.
type DebugVariablesParams struct {
	Session string `json:"session"`
	Ref     int    `json:"ref"`
	Start   int    `json:"start,omitempty"`
	Count   int    `json:"count,omitempty"`
}

// DebugVariable is a variable and its value as the adapter shows it. Ref is
// set when it has children; Indexed is how many elements an array or slice
// has, which come a page at a time.
type DebugVariable struct {
	Name    string `json:"name"`
	Value   string `json:"value"`
	Type    string `json:"type,omitempty"`
	Ref     int    `json:"ref,omitempty"`
	Indexed int    `json:"indexed,omitempty"`
}

// DebugSetVariableParams sets a child of a scope or variable, by its name, to
// Value, an expression the adapter evaluates as a watch is.
type DebugSetVariableParams struct {
	Session string `json:"session"`
	Ref     int    `json:"ref"`
	Name    string `json:"name"`
	Value   string `json:"value"`
}

// DebugVariables is a page of children.
type DebugVariables struct {
	Variables []DebugVariable `json:"variables"`
}

// DebugBreakpoint is a breakpoint on a line, counted from 1. It stops only
// when Condition, if set, is true, and when the count of hits meets Hits, such
// as "5", ">= 5" or "% 5". With Log set it stops nowhere: it writes the
// message to the debug terminal, each {expression} in it replaced by its
// value. Conditions and log parts follow the rule for watches.
type DebugBreakpoint struct {
	Line      int    `json:"line"`
	Condition string `json:"condition,omitempty"`
	Hits      string `json:"hits,omitempty"`
	Log       string `json:"log,omitempty"`
}

// DebugUnplaced is a breakpoint a running session's debugger did not take,
// such as one on a line with no code or with a condition that does not parse,
// and the debugger's reason.
type DebugUnplaced struct {
	Line    int    `json:"line"`
	Message string `json:"message,omitempty"`
}

// DebugFileBreakpoints is the breakpoints of one file, path relative to the
// checkout, in line order.
type DebugFileBreakpoints struct {
	Path        string            `json:"path"`
	Breakpoints []DebugBreakpoint `json:"breakpoints"`
	Unplaced    []DebugUnplaced   `json:"unplaced,omitempty"`
}

// DebugBreakpoints is a project's breakpoints, which every checkout of it
// shares.
type DebugBreakpoints struct {
	Files []DebugFileBreakpoints `json:"files"`
}

// DebugSetBreakpointsParams sets the breakpoints of one file; none clears it.
type DebugSetBreakpointsParams struct {
	ProjectID   string            `json:"projectId"`
	Path        string            `json:"path"`
	Breakpoints []DebugBreakpoint `json:"breakpoints"`
}

// DebugRunToParams runs a thread until it reaches a line of a file of the
// checkout, or stops sooner at a breakpoint.
type DebugRunToParams struct {
	Session string `json:"session"`
	Thread  int    `json:"thread"`
	Path    string `json:"path"`
	Line    int    `json:"line"`
}

// DebugThread is a thread of the program; in Go, a goroutine.
type DebugThread struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// DebugThreads is a stopped program's threads, at most MaxDebugThreads.
type DebugThreads struct {
	Threads []DebugThread `json:"threads"`
}

// Debug session states.
const (
	DebugStarting = "starting"
	DebugRunning  = "running"
	DebugStopped  = "stopped"
	DebugEnded    = "ended"
)

// OwnersOnly keeps debug.state to Owner connections, as the debug methods
// are.
func (DebugState) OwnersOnly() bool { return true }

// DebugState is where a session is. debug.status gives it in full: a stopped
// one says which thread stopped, why (breakpoint, step, pause, exception) and
// where; an ended one, the program's exit code if it exited, and any error
// that ended the session. The debug.state event, which Watch connections get
// too, carries only the session, project, run and state.
type DebugState struct {
	Session   string `json:"session"`
	ProjectID string `json:"projectId"`
	Checkout  string `json:"checkout,omitempty"`
	Run       string `json:"run"`
	State     string `json:"state"`
	Thread    int    `json:"thread,omitempty"`
	Reason    string `json:"reason,omitempty"`
	Path      string `json:"path,omitempty"`
	Line      int    `json:"line,omitempty"`
	Error     string `json:"error,omitempty"`
	ExitCode  *int   `json:"exitCode,omitempty"`
}
