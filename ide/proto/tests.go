package proto

// The test runner: a go test, node --test, vitest or pytest run
// configuration, or one Go test from the editor, run with a machine-readable
// reporter and read into a tree of packages, tests and subtests. For
// JavaScript and Python a package is a test file, relative to the checkout.
// A JavaScript test's name is its suites' and its own, joined by " > "; a
// Python test's its classes' and its own, joined by "::". Every method needs
// an Owner; the event, which Watch connections get too, carries only the
// counts.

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

// TestPick names a test to run again: a package, and a test's full name as
// the run listed it. No name is the whole package.
type TestPick struct {
	Package string `json:"package"`
	Test    string `json:"test,omitempty"`
	// Name is a JavaScript or Python test's name in parts, its suites' or
	// classes' and its own, as the editor read them from the file, for a
	// test the latest run did not list: the gutter's run mark beside a test
	// that has not run yet.
	Name []string `json:"name,omitempty"`
}

const (
	// MaxTestNameParts is the most parts a picked test's Name has.
	MaxTestNameParts = 20
)

// TestStartParams runs a test run configuration as the person was shown
// it, all of it or only the tests picked.
type TestStartParams struct {
	CheckoutParams
	ID      string     `json:"id"`
	Command string     `json:"command"`
	Only    []TestPick `json:"only,omitempty"`
	// Coverage measures which lines the tests ran: for go test with a
	// profile, for vitest with the project's own coverage provider.
	Coverage bool `json:"coverage,omitempty"`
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
	// Kind is what ran the tests: go, node or vitest.
	Kind string `json:"kind,omitempty"`
	// ExitCode is the test command's, once it has ended.
	ExitCode *int `json:"exitCode,omitempty"`
}

// TestNode is a package, a test or a subtest. Parent is 0 for a package.
// Test is the full name, empty for a package: for Go as go test gives it,
// with subtests after a /. Elapsed is
// in milliseconds, once it has ended.
type TestNode struct {
	ID      int    `json:"id"`
	Parent  int    `json:"parent,omitempty"`
	Package string `json:"package"`
	Test    string `json:"test,omitempty"`
	// Name is the test's own name, the last part of Test, or the package's.
	Name    string `json:"name"`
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
	// Coverage says the run measures coverage, which tests.coverage gives
	// once it has ended.
	Coverage bool `json:"coverage,omitempty"`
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

const (
	// MaxCoverReport is the most of a coverage report read.
	MaxCoverReport = 32 << 20
	// MaxCoverFiles is the most files a run's coverage lists.
	MaxCoverFiles = 5000
	// MaxCoverSpans is the most spans of lines a run's coverage gives in all.
	MaxCoverSpans = 200_000
)

// How much of a line the tests ran: all of its code, some, or none.
const (
	CoverCovered = "covered"
	CoverPartial = "partial"
	CoverMissed  = "missed"
)

// CoverSpan is lines From to To, counted from 1, in one State.
type CoverSpan struct {
	From  int    `json:"from"`
	To    int    `json:"to"`
	State string `json:"state"`
}

// FileCoverage is one file's coverage. Path is relative to the checkout;
// Package is the Go package's import path, or for JavaScript the file's
// folder. Covered and Total count statements. Spans are the lines with code.
type FileCoverage struct {
	Path    string      `json:"path"`
	Package string      `json:"package"`
	Covered int         `json:"covered"`
	Total   int         `json:"total"`
	Spans   []CoverSpan `json:"spans"`
}

// Coverage is a run's coverage, read when it ended. Unread says why there is
// none, such as a package that did not build. Cut says files or spans past
// MaxCoverFiles or MaxCoverSpans, or a report past MaxCoverReport, are left
// out.
type Coverage struct {
	Files  []FileCoverage `json:"files"`
	Unread string         `json:"unread,omitempty"`
	Cut    bool           `json:"cut,omitempty"`
}

const (
	// MaxTestHistory is how many ended runs a project's history keeps, and
	// MaxHistoryFailed how many failed tests each names.
	MaxTestHistory   = 20
	MaxHistoryFailed = 100
	// MaxHistorySlowest is how many of a run's slowest tests it names.
	MaxHistorySlowest = 5
)

// TestRef names a test of a run, with how long it took in milliseconds.
type TestRef struct {
	Package string `json:"package"`
	Test    string `json:"test"`
	Elapsed int    `json:"elapsed,omitempty"`
}

// TestHistoryEntry is an ended run as the history keeps it: when it started,
// how long it took in milliseconds, how it went, the tests that failed (at
// most MaxHistoryFailed, with MoreFailed past them) and its slowest tests.
// Config is the run configuration it ran, if any.
type TestHistoryEntry struct {
	Summary    TestSummary `json:"summary"`
	Config     string      `json:"config,omitempty"`
	Started    string      `json:"started"`
	Elapsed    int         `json:"elapsed"`
	Failed     []TestRef   `json:"failed"`
	MoreFailed bool        `json:"moreFailed,omitempty"`
	Slowest    []TestRef   `json:"slowest"`
}

// TestHistory is a project's ended runs since the host started, newest
// first, at most MaxTestHistory.
type TestHistory struct {
	Runs []TestHistoryEntry `json:"runs"`
}
