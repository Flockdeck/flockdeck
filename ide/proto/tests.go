package proto

// The test runner: a go test run configuration, or one test from the editor,
// run with -json and read into a tree of packages, tests and subtests. Every
// method needs an Owner; the event, which Watch connections get too, carries
// only the counts.

const (
	// MaxTestOutput is the most of one test's or package's output kept: its end.
	MaxTestOutput = 64 << 10
	// MaxTestRunOutput is the most output one run keeps in all.
	MaxTestRunOutput = 8 << 20
	// MaxTestNodes is the most packages, tests and subtests one run shows.
	MaxTestNodes = 5000
	// MaxTestPicks is the most tests one rerun names.
	MaxTestPicks = 200
)

// TestPick names a test to run again: a package's import path and a test
// name as go test gives it, with subtests after a /. No name is the whole
// package.
type TestPick struct {
	Package string `json:"package"`
	Test    string `json:"test,omitempty"`
}

// TestStartParams runs a go test run configuration as the person was shown
// it, all of it or only the tests picked.
type TestStartParams struct {
	CheckoutParams
	ID      string     `json:"id"`
	Command string     `json:"command"`
	Only    []TestPick `json:"only,omitempty"`
}

// TestStartOneParams runs one test of the package in Dir, a folder of the
// checkout, as the gutter beside its func offers: a test function, or one of
// its subtests after a /.
type TestStartOneParams struct {
	CheckoutParams
	Dir  string `json:"dir"`
	Test string `json:"test"`
}

// TestStarted names a run that has begun.
type TestStarted struct {
	Run string `json:"run"`
}

// TestRunParams names a run of a project.
type TestRunParams struct {
	ProjectID string `json:"projectId"`
	Run       string `json:"run"`
}

// Test states, of a run and of each node.
const (
	TestRunning = "running"
	TestPassed  = "pass"
	TestFailed  = "fail"
	TestSkipped = "skip"
	// A run that ended before its tests did: stopped, or go test could not
	// run them, as when a package does not build.
	TestStopped = "stopped"
	TestDone    = "done"
)

// TestCounts is how many tests, subtests included, are in each state.
type TestCounts struct {
	Passed  int `json:"passed"`
	Failed  int `json:"failed"`
	Skipped int `json:"skipped"`
	Running int `json:"running"`
}

// TestSummary is a run as every window sees it. Title names the
// configuration or the test.
type TestSummary struct {
	ProjectID string     `json:"projectId"`
	Run       string     `json:"run"`
	State     string     `json:"state"`
	Counts    TestCounts `json:"counts"`
	Title     string     `json:"title,omitempty"`
	Checkout  string     `json:"checkout,omitempty"`
	// ExitCode is go test's, once it has ended.
	ExitCode *int `json:"exitCode,omitempty"`
}

// TestNode is a package, a test or a subtest. Parent is 0 for a package.
// Test is the full name as go test gives it, empty for a package. Elapsed is
// in milliseconds, once it has ended.
type TestNode struct {
	ID      int    `json:"id"`
	Parent  int    `json:"parent,omitempty"`
	Package string `json:"package"`
	Test    string `json:"test,omitempty"`
	State   string `json:"state"`
	Elapsed int    `json:"elapsed,omitempty"`
}

// TestTree is a run in full: its nodes in the order they started, and each
// package's folder relative to the checkout, where it is in the checkout, so
// a file named in a test's output can be opened. Config is the run
// configuration it ran, if any; Dir the folder of a run of one test. Folder
// is the folder go test ran in, which the paths of build errors start from.
type TestTree struct {
	Summary TestSummary       `json:"summary"`
	Config  string            `json:"config,omitempty"`
	Dir     string            `json:"dir,omitempty"`
	Folder  string            `json:"folder"`
	Nodes   []TestNode        `json:"nodes"`
	Dirs    map[string]string `json:"dirs,omitempty"`
	// Cut says the run had more tests than MaxTestNodes, past which none are shown.
	Cut bool `json:"cut,omitempty"`
}

// TestOutputParams names a node of a run, or 0 for what go test wrote
// outside any package, such as build errors.
type TestOutputParams struct {
	ProjectID string `json:"projectId"`
	Run       string `json:"run"`
	Node      int    `json:"node"`
}

// TestOutput is the end of a node's output; Cut says the start is gone.
type TestOutput struct {
	Text string `json:"text"`
	Cut  bool   `json:"cut,omitempty"`
}
