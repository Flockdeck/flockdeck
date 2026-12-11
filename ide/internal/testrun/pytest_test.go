package testrun

import (
	"context"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// A pytest report in pytest's xunit1 form, as pytest 8 writes it.
const pytestXML = `<?xml version="1.0" encoding="utf-8"?><testsuites><testsuite name="pytest" errors="1" failures="1" skipped="1" tests="5">` +
	`<testcase classname="tests.test_math" name="test_add" file="tests/test_math.py" line="2" time="0.002"/>` +
	`<testcase classname="tests.test_math.TestDiv" name="test_by_zero" file="tests/test_math.py" line="8" time="0.010"><failure message="assert 1 == 2">E   assert 1 == 2</failure></testcase>` +
	`<testcase classname="tests.test_math.TestDiv" name="test_slow[a.*]" file="tests/test_math.py" line="12" time="0"><skipped type="pytest.skip" message="slow">skipped</skipped></testcase>` +
	`<testcase classname="tests.test_io" name="test_open" file="tests/test_io.py" line="1" time="0.001"><error message="fixture">E   fixture 'tmp' not found</error></testcase>` +
	`<testcase classname="tests.test_io" name="test_read" file="tests/test_io.py" line="5" time="0.001"/>` +
	`</testsuite></testsuites>`

// writesPytestReport is a pytest that writes the report where --junitxml says.
func writesPytestReport(args []string) {
	for _, a := range args {
		if p, ok := strings.CutPrefix(a, "--junitxml="); ok {
			os.WriteFile(p, []byte(pytestXML), 0o600)
		}
	}
}

// A class counts as a test, as a suite does for JavaScript.
func TestPytestRunsIntoATreeAndRerunsByNodeID(t *testing.T) {
	f := newFixture(t, &fakeGo{stream: "collected 5 items\n", before: writesPytestReport})
	f.r.d.Runs = fakeRuns{"p": {ID: "p", Name: "py", Command: "python -m pytest -q -k slow tests"}}
	ctx := context.Background()
	if _, err := f.r.Start(ctx, proto.TestStartParams{ID: "p", Command: "python -m pytest -q -k slow tests", Coverage: true}); err == nil {
		t.Error("pytest ran with coverage")
	}
	if _, err := f.r.Start(ctx, proto.TestStartParams{ID: "p", Command: "python -m pytest -q -k slow tests"}); err != nil {
		t.Fatal(err)
	}
	end := f.until(t, proto.TestDone)
	if end.Kind != "pytest" || end.Counts != (proto.TestCounts{Passed: 2, Failed: 3, Skipped: 1}) {
		t.Errorf("ended %+v", end)
	}
	if f.goTest.names[0] != "python" || f.goTest.asked[0][0] != "-m" || f.goTest.asked[0][len(f.goTest.asked[0])-1] != "tests" {
		t.Errorf("ran %s %q", f.goTest.names[0], f.goTest.asked[0])
	}
	report := strings.TrimPrefix(f.goTest.asked[0][5], "--junitxml=")
	if _, err := os.Stat(report); !os.IsNotExist(err) {
		t.Errorf("the report was left at %s", report)
	}
	want := []string{
		"tests/test_math.py |  | fail", "tests/test_math.py | test_add | pass", "tests/test_math.py | TestDiv | fail",
		"tests/test_math.py | TestDiv::test_by_zero | fail", "tests/test_math.py | TestDiv::test_slow[a.*] | skip",
		"tests/test_io.py |  | fail", "tests/test_io.py | test_open | fail", "tests/test_io.py | test_read | pass",
	}
	if got := shape(f.r.Status("")); !reflect.DeepEqual(got, want) {
		t.Errorf("tree %q", got)
	}

	// A rerun names node ids, which replace the command's files and its -k.
	only := []proto.TestPick{{Package: "tests/test_math.py", Test: "TestDiv::test_slow[a.*]"}, {Package: "tests/test_io.py", Test: "test_open"}, {Package: "tests/test_io.py"}}
	if _, err := f.r.Start(ctx, proto.TestStartParams{ID: "p", Command: "python -m pytest -q -k slow tests", Only: only}); err != nil {
		t.Fatal(err)
	}
	f.until(t, proto.TestDone)
	args := f.goTest.asked[1]
	if want := []string{"tests/test_math.py::TestDiv::test_slow[a.*]", "tests/test_io.py"}; !reflect.DeepEqual(args[len(args)-2:], want) || strings.Contains(strings.Join(args, " "), "-k") {
		t.Errorf("reran %q", args)
	}
}

// A test the editor names by its parts runs by its node id. An id that would
// read as an option or an @file, or a part that would change the id, is
// refused before pytest runs.
func TestPytestRefusesIDsThatReadAsOptions(t *testing.T) {
	f := newFixture(t, &fakeGo{before: writesPytestReport})
	f.r.d.Runs = fakeRuns{"p": {ID: "p", Name: "py", Command: "pytest"}}
	ctx := context.Background()
	start := func(pick proto.TestPick) error {
		_, err := f.r.Start(ctx, proto.TestStartParams{ID: "p", Command: "pytest", Only: []proto.TestPick{pick}})
		if err == nil {
			f.until(t, proto.TestDone)
		}
		return err
	}
	if err := start(proto.TestPick{Package: "tests/test_a.py", Test: "TestA::test_b", Name: []string{"TestA", "test_b"}}); err != nil {
		t.Fatal(err)
	}
	if got := f.goTest.asked[0]; got[len(got)-1] != "tests/test_a.py::TestA::test_b" {
		t.Errorf("ran %q", got)
	}
	for _, pick := range []proto.TestPick{
		{Package: "x/../-p=evil.py", Test: "t", Name: []string{"t"}},
		{Package: "@args.txt", Test: "t", Name: []string{"t"}},
		{Package: "-k", Test: "t", Name: []string{"t"}},
		{Package: "a.py", Test: "t", Name: []string{"t::other"}},
		{Package: "a.py", Test: "t", Name: []string{"t\n-p evil"}},
		{Package: "../a.py", Test: "t", Name: []string{"t"}},
	} {
		if err := start(pick); err == nil {
			t.Errorf("%+v ran", pick)
		}
	}
	if len(f.goTest.asked) != 1 {
		t.Errorf("ran %q", f.goTest.asked[1:])
	}
}
