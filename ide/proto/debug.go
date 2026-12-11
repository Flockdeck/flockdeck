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
	// MaxDebugExpression is the longest watch expression, in bytes.
	MaxDebugExpression = 1000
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

// DebugVariables is a page of children.
type DebugVariables struct {
	Variables []DebugVariable `json:"variables"`
}

// DebugFileBreakpoints is the lines of one file that have a breakpoint,
// counted from 1, path relative to the checkout. Unplaced is those of them a
// running session's debugger could not place, such as a line with no code.
type DebugFileBreakpoints struct {
	Path     string `json:"path"`
	Lines    []int  `json:"lines"`
	Unplaced []int  `json:"unplaced,omitempty"`
}

// DebugBreakpoints is a project's breakpoints, which every checkout of it
// shares.
type DebugBreakpoints struct {
	Files []DebugFileBreakpoints `json:"files"`
}

// DebugSetBreakpointsParams sets the breakpoints of one file; no lines clears it.
type DebugSetBreakpointsParams struct {
	ProjectID string `json:"projectId"`
	Path      string `json:"path"`
	Lines     []int  `json:"lines"`
}

// Debug session states.
const (
	DebugStarting = "starting"
	DebugRunning  = "running"
	DebugStopped  = "stopped"
	DebugEnded    = "ended"
)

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
