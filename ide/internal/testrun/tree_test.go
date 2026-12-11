package testrun

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// A go test -json stream of a package with a passing test, a failing
// subtest under a test, a skip, and a package that does not build.
const stream = `{"Action":"start","Package":"example.com/m/a"}
{"Action":"run","Package":"example.com/m/a","Test":"TestOK"}
{"Action":"output","Package":"example.com/m/a","Test":"TestOK","Output":"=== RUN   TestOK\n"}
{"Action":"pass","Package":"example.com/m/a","Test":"TestOK","Elapsed":0.25}
{"Action":"run","Package":"example.com/m/a","Test":"TestTable"}
{"Action":"run","Package":"example.com/m/a","Test":"TestTable/empty"}
{"Action":"output","Package":"example.com/m/a","Test":"TestTable/empty","Output":"    a_test.go:12: got 1, want 2\n"}
{"Action":"fail","Package":"example.com/m/a","Test":"TestTable/empty","Elapsed":0}
{"Action":"fail","Package":"example.com/m/a","Test":"TestTable","Elapsed":0.01}
{"Action":"run","Package":"example.com/m/a","Test":"TestLater"}
{"Action":"skip","Package":"example.com/m/a","Test":"TestLater","Elapsed":0}
{"Action":"fail","Package":"example.com/m/a","Elapsed":0.4}
{"ImportPath":"example.com/m/b","Action":"build-output","Output":"b/b.go:3:2: undefined: x\n"}
{"ImportPath":"example.com/m/b","Action":"build-fail"}
# example.com/m/b
FAIL`

func TestTheTreeFollowsGoTestJSON(t *testing.T) {
	tr := newTree("/")
	for _, line := range strings.Split(stream, "\n") {
		goReader{}.feed(tr, line)
	}
	want := []proto.TestNode{
		{ID: 1, Package: "example.com/m/a", Name: "example.com/m/a", State: proto.TestFailed, Elapsed: 400},
		{ID: 2, Parent: 1, Package: "example.com/m/a", Test: "TestOK", Name: "TestOK", State: proto.TestPassed, Elapsed: 250},
		{ID: 3, Parent: 1, Package: "example.com/m/a", Test: "TestTable", Name: "TestTable", State: proto.TestFailed, Elapsed: 10},
		{ID: 4, Parent: 3, Package: "example.com/m/a", Test: "TestTable/empty", Name: "empty", State: proto.TestFailed},
		{ID: 5, Parent: 1, Package: "example.com/m/a", Test: "TestLater", Name: "TestLater", State: proto.TestSkipped},
		{ID: 6, Package: "example.com/m/b", Name: "example.com/m/b", State: proto.TestFailed},
	}
	if got := tr.listed(); !reflect.DeepEqual(got, want) {
		t.Fatalf("nodes\n%+v\nwant\n%+v", got, want)
	}
	if got := tr.counts(); got != (proto.TestCounts{Passed: 1, Failed: 2, Skipped: 1}) {
		t.Errorf("counts %+v", got)
	}
	if out, _ := tr.outputOf(4); out.Text != "    a_test.go:12: got 1, want 2\n" {
		t.Errorf("subtest output %q", out.Text)
	}
	if out, _ := tr.outputOf(6); !strings.Contains(out.Text, "undefined: x") {
		t.Errorf("build output %q", out.Text)
	}
	if out, _ := tr.outputOf(0); out.Text != "# example.com/m/b\nFAIL\n" {
		t.Errorf("loose output %q", out.Text)
	}
	if _, ok := tr.outputOf(7); ok {
		t.Error("a node past the end had output")
	}
}

// A test still running when go test ends is stopped.
func TestWhatNeverEndedIsStopped(t *testing.T) {
	tr := newTree("/")
	goReader{}.feed(tr, `{"Action":"run","Package":"p","Test":"TestHang"}`)
	if c := tr.counts(); c.Running != 1 {
		t.Fatalf("counts %+v", c)
	}
	tr.end()
	if n := tr.listed()[1]; n.State != proto.TestStopped {
		t.Errorf("after the end: %+v", n)
	}
}

// One test keeps the end of its output, a run reads only so much in all, and
// past so many nodes no more are made.
func TestOutputAndNodesAreCapped(t *testing.T) {
	tr := newTree("/")
	line := strings.Repeat("x", 1023) + "\n"
	for i := 0; i < 2*proto.MaxTestOutput/len(line); i++ {
		goReader{}.feed(tr, `{"Action":"output","Package":"p","Test":"TestBig","Output":"`+strings.TrimSuffix(line, "\n")+`\n"}`)
	}
	goReader{}.feed(tr, `{"Action":"output","Package":"p","Test":"TestBig","Output":"the end\n"}`)
	out, _ := tr.outputOf(2)
	if !out.Cut || len(out.Text) > proto.MaxTestOutput || !strings.HasSuffix(out.Text, "the end\n") {
		t.Errorf("one test's output: %d bytes, cut %v", len(out.Text), out.Cut)
	}
	tr.read = proto.MaxTestRunOutput - 3
	goReader{}.feed(tr, `{"Action":"output","Package":"p","Test":"TestMore","Output":"over the limit\n"}`)
	if out, _ := tr.outputOf(3); out.Text != "" || !out.Cut {
		t.Errorf("past the run's limit: %+v", out)
	}
	for i := 0; len(tr.nodes) < proto.MaxTestNodes; i++ {
		tr.find("p", []string{fmt.Sprintf("TestN%d", i)})
	}
	goReader{}.feed(tr, `{"Action":"run","Package":"p","Test":"TestOneTooMany"}`)
	if !tr.full || len(tr.nodes) != proto.MaxTestNodes {
		t.Errorf("full %v with %d nodes", tr.full, len(tr.nodes))
	}
}
